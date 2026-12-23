# Drives the Workspaces plugin in a real Paseo web app. The user API is faked here, on the
# home server's origin; test/plugin-ui.sh sets up the rest.
# Usage: plugin-ui.py first|upgrade <server ID of the sandbox>
import json, re, sys, time, traceback
from playwright.sync_api import TimeoutError, expect, sync_playwright

HOME = "http://home:6767"
SHOTS = "/tmp/shots"
DESKTOP, PHONE = {"width": 1300, "height": 850}, {"width": 390, "height": 844}
phase, sandbox_id = sys.argv[1], sys.argv[2]
expect.set_options(timeout=20000)


class Api:
    """docs/user-api.md as far as the plugin uses it. A change takes a few seconds to happen."""

    def __init__(self):
        self.workspaces, self.requests = {}, []
        self.cost, self.signed_out = True, False

    def view(self, w):
        if w["until"] and time.time() > w["until"]:
            w["phase"], w["until"] = ("Running" if w["powerState"] == "On" else "Off"), 0
            w["message"] = ""
        v = {k: w[k] for k in ("name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt")}
        if self.cost:
            v["cost"] = {"spend": "0.42", "budget": "5"}
        return v

    def change(self, w, power):
        w["powerState"] = power
        w["phase"], w["until"] = ("Starting" if power == "On" else "Stopping"), time.time() + 4
        w["message"] = "waiting for the workspace to answer" if power == "On" else ""

    def reply(self, method, path, body):
        if path == "me":
            me = {"name": "alice", "csrf": "tok"}
            if self.cost:
                me["cost"] = {"spend": "3.5", "budget": "20"}
            return 200, me
        if path == "options":
            return 200, {"profiles": [{"name": "default", "storage": "10Gi"}, {"name": "large", "storage": "50Gi"}],
                         "grants": [{"name": "deepseek", "hosts": ["api.deepseek.com"]}]}
        if path == "workspaces" and method == "GET":
            return 200, {"workspaces": [self.view(w) for w in self.workspaces.values()]}
        if path == "workspaces":
            if body["name"] in self.workspaces:
                return 409, {"error": {"code": "conflict", "message": "this name is taken"}}
            w = {"name": body["name"], "repository": body.get("repository"), "profile": body.get("profile", "default"),
                 "storage": body.get("storage", "10Gi"), "grants": body.get("grants", []), "serverID": sandbox_id,
                 "createdAt": "2026-12-23T00:00:00Z", "powerState": "On", "phase": "Starting", "message": "", "until": 0}
            self.change(w, "On")
            self.workspaces[w["name"]] = w
            return 201, self.view(w)
        w = self.workspaces[path.split("/")[1]]
        if method == "DELETE":
            del self.workspaces[w["name"]]
            return 202, {"volume": w["name"] + "-home"}
        if body.get("storage") == "1Gi":
            return 400, {"error": {"code": "invalid", "message": "storage can only grow"}}
        if "powerState" in body:
            self.change(w, body["powerState"])
        w.update({k: body[k] for k in ("storage", "grants") if k in body})
        return 200, self.view(w)

    def handle(self, route, request):
        path = request.url.split("/.kaw/api/v1/", 1)[1]
        body = request.post_data_json if request.post_data else None
        self.requests.append((request.method, path, body))
        if self.signed_out:
            status, data = 401, {"error": {"code": "forbidden", "message": "no user was identified"}}
        elif request.method != "GET" and request.headers.get("x-kaw-csrf") != "tok":
            status, data = 403, {"error": {"code": "forbidden", "message": "the request could not be verified: reload the page"}}
        else:
            status, data = self.reply(request.method, path, body)
        route.fulfill(status=status, content_type="application/json", body=json.dumps(data),
                      headers={"Set-Cookie": "kaw_csrf=tok; Path=/.kaw/; SameSite=Strict"} if path == "me" else {})

    def sent(self, method):
        return [(p, b) for m, p, b in self.requests if m == method]


def shot(pg, name):
    pg.wait_for_timeout(700)  # sheets and dialogs slide in
    pg.screenshot(path=f"{SHOTS}/{name}.png")


def approve(pg, asked, seconds):
    end = time.time() + seconds
    allow = pg.get_by_test_id("plugin-execution-approval-allow").first
    # Paseo's welcome dialog comes before, after or on top of the approval. Whichever is covered
    # can't be clicked and gets its turn later.
    skip = pg.get_by_test_id("onboarding-modal").get_by_text("Skip setup").first
    while time.time() < end:
        for button in (skip, allow):
            if not button.is_visible():
                continue
            if button is allow:
                plugin = pg.get_by_test_id("plugin-execution-approval-plugin").first.inner_text().replace("\n", " ")
                shot(pg, f"{phase}-approval")
            try:
                button.click(timeout=2000)
            except TimeoutError:
                continue
            if button is allow:
                asked.append(plugin)
        pg.wait_for_timeout(500)


def start(pg):
    pg.goto(HOME + "/", wait_until="domcontentloaded")
    asked = []
    approve(pg, asked, 25)
    return asked


def open_screen(pg):
    pg.get_by_role("button", name="Manage workspaces", exact=True).first.click()
    expect(pg.get_by_test_id("kaw-new")).to_be_visible()


def first(pg, api):
    tid = pg.get_by_test_id
    field = lambda name: tid(name).locator("input")
    asked = start(pg)
    assert len(asked) == 1 and "kube-agent-workspaces" in asked[0], f"approval asked: {asked}"
    shot(pg, "home")
    open_screen(pg)
    expect(tid("kaw-empty")).to_be_visible()
    expect(tid("kaw-month")).to_have_text("Model costs this month: $3.50 of $20.00")
    shot(pg, "empty")

    tid("kaw-new").click()
    field("kaw-name").fill("demo")
    tid("kaw-more").click()
    tid("kaw-profile").get_by_text("default").click()
    pg.get_by_text("large", exact=True).click()
    field("kaw-storage").fill("20")
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    shot(pg, "create")
    tid("kaw-confirm").dblclick()
    expect(tid("kaw-state-demo")).to_have_text("Starting…")
    assert api.sent("POST") == [("workspaces", {"name": "demo", "profile": "large", "storage": "20Gi", "grants": ["deepseek"]})], api.sent("POST")
    expect(tid("kaw-message-demo")).to_be_visible()
    shot(pg, "starting")
    expect(tid("kaw-state-demo")).to_have_text("Running", timeout=30000)
    expect(tid("kaw-details-demo")).to_have_text("Model costs: $0.42 of $5.00 · Disk: 20 GB")
    expect(tid("kaw-message-demo")).to_have_count(0)
    shot(pg, "running")

    tid("kaw-new").click()
    field("kaw-name").fill("demo")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("This name is taken.")
    shot(pg, "name-taken")
    tid("kaw-cancel").click()

    tid("kaw-disk-demo").click()
    field("kaw-new-storage").fill("1")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("Storage can only grow.")
    field("kaw-new-storage").fill("30")
    tid("kaw-confirm").click()
    expect(tid("kaw-details-demo")).to_contain_text("Disk: 30 GB")

    tid("kaw-access-demo").click()
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    shot(pg, "access")
    tid("kaw-confirm").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    assert api.sent("PATCH")[-1] == ("workspaces/demo", {"grants": []}), api.sent("PATCH")

    tid("kaw-stop-demo").click()
    expect(pg.get_by_text("Agents that are running in it end. Your files stay")).to_be_visible()
    shot(pg, "stop")
    tid("kaw-confirm").click()
    expect(tid("kaw-state-demo")).to_have_text("Stopping…")
    expect(tid("kaw-state-demo")).to_have_text("Stopped", timeout=30000)
    tid("kaw-start-demo").click()
    expect(tid("kaw-state-demo")).to_have_text("Running", timeout=30000)

    # Phone width: the same screen, and its dialogs as sheets.
    pg.set_viewport_size(PHONE)
    shot(pg, "phone-list")
    tid("kaw-new").click()
    field("kaw-name").fill("second")
    tid("kaw-more").click()
    shot(pg, "phone-create")
    # The rest of the sheet, down to the button, can be reached.
    tid("kaw-confirm").scroll_into_view_if_needed()
    expect(tid("kaw-confirm")).to_be_in_viewport()
    shot(pg, "phone-create-more")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    tid("kaw-delete-demo").click()
    expect(pg.get_by_text('the name "demo" can\'t be used again')).to_be_visible()
    shot(pg, "phone-delete")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    pg.set_viewport_size(DESKTOP)

    # Open goes to the sandbox's host, which the home server connects to.
    api.workspaces["demo"]["repository"] = {"url": "https://github.com/someone/project.git", "ref": "main"}
    expect(pg.get_by_text("github.com/someone/project (main)")).to_be_visible(timeout=40000)
    expect(tid("kaw-open-demo")).to_be_enabled(timeout=60000)
    tid("kaw-open-demo").click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(sandbox_id)}/workspace/"), timeout=30000)
    # The repository's folder, under the workspace's name.
    expect(pg.get_by_text("project", exact=True).first).to_be_visible()
    expect(pg.get_by_text("demo", exact=True).first).to_be_visible()
    shot(pg, "opened")

    # Away from the screen, and with the tab hidden, nothing is asked.
    open_screen(pg)
    pg.go_back()
    expect(tid("kaw-new")).not_to_be_visible()
    pg.wait_for_timeout(2000)
    before = len(api.requests)
    pg.wait_for_timeout(35000)
    assert len(api.requests) == before, f"asked while away: {api.requests[before:]}"
    open_screen(pg)
    visibility = "Object.defineProperty(document, 'visibilityState', {configurable: true, get: () => '%s'}); window.dispatchEvent(new Event('visibilitychange'))"
    pg.evaluate(visibility % "hidden")
    pg.wait_for_timeout(2000)
    before = len(api.requests)
    pg.wait_for_timeout(35000)
    assert len(api.requests) == before, f"asked while hidden: {api.requests[before:]}"
    pg.evaluate(visibility % "visible")

    tid("kaw-delete-demo").click()
    shot(pg, "delete")
    tid("kaw-confirm").click()
    expect(tid("kaw-empty")).to_be_visible()
    assert api.sent("DELETE") == [("workspaces/demo", None)], api.sent("DELETE")

    # Without cost tracking no cost shows anywhere.
    api.cost = False
    api.workspaces = {}
    api.reply("POST", "workspaces", {"name": "plain"})
    start(pg)
    open_screen(pg)
    expect(tid("kaw-workspace-plain")).to_be_visible()
    expect(pg.get_by_text("Model costs")).to_have_count(0)
    shot(pg, "no-cost")

    api.signed_out = True
    tid("kaw-stop-plain").click()
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.")
    shot(pg, "signed-out")
    tid("kaw-cancel").click()
    expect(tid("kaw-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.", timeout=40000)


def upgrade(pg, api):
    # A new image: the new code runs, and nothing is asked again.
    asked = start(pg)
    assert asked == [], f"asked again after an update: {asked}"
    open_screen(pg)
    expect(pg.get_by_test_id("kaw-new")).to_have_text("New workspace v2")
    shot(pg, "upgraded")


with sync_playwright() as p:
    context = p.chromium.launch_persistent_context(
        "/tmp/profile", headless=True, viewport=DESKTOP, service_workers="block",
        args=["--unsafely-treat-insecure-origin-as-secure=" + HOME])
    api = Api()
    context.route("**/.kaw/api/v1/**", api.handle)
    pg = context.pages[0] if context.pages else context.new_page()
    log = []
    pg.on("console", lambda m: log.append(f"{m.type}: {m.text}"))
    pg.on("pageerror", lambda e: log.append(f"pageerror: {e}"))
    try:
        {"first": first, "upgrade": upgrade}[phase](pg, api)
    except Exception:
        traceback.print_exc()
        pg.screenshot(path=f"{SHOTS}/{phase}-failure.png")
        print("URL:", pg.url)
        print("API:", api.requests[-10:])
        print("\n".join(log[-60:]))
        sys.exit(1)
    finally:
        context.close()
    print("ok:", phase)
