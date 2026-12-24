# Drives the Sandboxes plugin in a real Paseo web app. The user API is faked here, on the
# home server's origin; test/plugin-ui.sh sets up the rest.
# Usage: plugin-ui.py first|disabled|upgrade <server IDs of the sandboxes "notes", "shop" and "vault" and of the home server>
import json, os, re, sys, time, traceback
from playwright.sync_api import Error, TimeoutError, expect, sync_playwright

HOME = "http://home:6767"
SHOTS = "/tmp/shots"
DESKTOP, PHONE = {"width": 1300, "height": 850}, {"width": 390, "height": 844}
phase, notes_id, shop_id, vault_id, home_id = sys.argv[1:6]
PATCHED = os.environ.get("PATCHED") == "true"  # our Paseo build, see plugin-ui.sh
REPOSITORY = "https://github.com/someone/online-shop.git"
ABOUT = "A sandbox is an isolated machine for one project. Its sign-ins, files and costs are its own."
expect.set_options(timeout=20000)


class Api:
    """docs/user-api.md as far as the plugin uses it. A change takes a few seconds to happen."""

    def __init__(self):
        self.workspaces, self.requests = {}, []
        self.disks, self.refusal = {}, None
        self.no_disks = False  # a gateway from before kept disks
        self.cost, self.signed_out = True, False

    def view(self, w):
        if w["until"] and time.time() > w["until"]:
            w["phase"], w["until"] = ("Running" if w["powerState"] == "On" else "Off"), 0
            w["message"] = ""
        v = {k: w[k] for k in ("name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt")}
        if self.cost:
            v["cost"] = {"spend": "0.42", "budget": "5"}
        if w.get("repositoryMissing"):
            v["repositoryMissing"] = True
        return v

    def change(self, w, power):
        w["powerState"] = power
        w["phase"], w["until"] = ("Starting" if power == "On" else "Stopping"), time.time() + 4
        w["message"] = "waiting for the sandbox to answer" if power == "On" else ""

    def reply(self, method, path, body):
        if path == "me":
            me = {"name": "alice", "csrf": "tok"}
            if self.cost:
                me["cost"] = {"spend": "3.5", "budget": "20"}
            return 200, me
        if path == "options":
            return 200, {"profiles": [{"name": "default", "storage": "10Gi"}, {"name": "large", "storage": "50Gi"}],
                         "grants": [{"name": "deepseek", "hosts": ["api.deepseek.com"]}]}
        if path == "disks" and self.no_disks:
            return 404, {"error": {"code": "not_found", "message": "there is nothing here"}}
        if path == "disks":
            # A disk goes a few seconds after it was asked to.
            self.disks = {n: d for n, d in self.disks.items() if not d["until"] or time.time() < d["until"]}
            return 200, {"disks": [{k: d[k] for k in ("name", "storage", "createdAt", "repository") if d.get(k)} for d in self.disks.values()]}
        if path.startswith("disks/"):
            if self.refusal:
                message, self.refusal = self.refusal, None
                return 409, {"error": {"code": "conflict", "message": message}}
            self.disks[path.split("/")[1]]["until"] = time.time() + 7
            return 202, {}
        if path == "workspaces" and method == "GET":
            return 200, {"workspaces": [self.view(w) for w in self.workspaces.values()]}
        if path == "workspaces":
            if body.get("restore") and self.refusal:
                message, self.refusal = self.refusal, None
                return 403, {"error": {"code": "forbidden", "message": message}}
            if body["name"] in self.workspaces:
                return 409, {"error": {"code": "conflict", "message": "this name is taken"}}
            w = {"name": body["name"], "repository": body.get("repository"), "profile": body.get("profile", "default"),
                 "storage": body.get("storage", "10Gi"), "grants": body.get("grants", []), "serverID": {"shop": shop_id, "vault": vault_id}.get(body["name"], notes_id),
                 "createdAt": "2026-12-23T00:00:00Z", "powerState": "On", "phase": "Starting", "message": "", "until": 0}
            if body.get("restore"):
                disk = self.disks.pop(w["name"])
                w.update(storage=disk["storage"], createdAt=disk["createdAt"], repository=disk.get("repository"))
            self.change(w, "On")
            self.workspaces[w["name"]] = w
            return 201, self.view(w)
        w = self.workspaces[path.split("/")[1]]
        if method == "DELETE":
            del self.workspaces[w["name"]]
            self.disks[w["name"]] = {"name": w["name"], "storage": w["storage"], "createdAt": w["createdAt"], "repository": w["repository"], "until": 0}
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


def resize(pg, size):
    pg.set_viewport_size(size)
    pg.wait_for_timeout(1000)  # an open dialog is built anew as a sheet, and back


def reveal(pg, element):
    """Scrolls to it, again if the sheet it is in was still being built."""
    for attempt in range(5):
        try:
            return element.scroll_into_view_if_needed()
        except Error as e:
            if attempt == 4 or "not attached" not in str(e):
                raise
            pg.wait_for_timeout(1000)


def shot(pg, name):
    pg.wait_for_timeout(700)  # sheets and dialogs slide in
    pg.screenshot(path=f"{SHOTS}/{name}.png")


def act(pg, what, name):
    """Stop, Access, Add disk space and Delete are behind the card's "More"."""
    button = on(pg, f"kaw-{what}-{name}")
    if not button.is_visible():
        on(pg, f"kaw-more-{name}").click()
    button.click()


def wanted(*names):
    """The sandboxes whose hosts the home server is to have. test/plugin-ui.sh passes it on to
    the host sync (internal/render/hostsync.js)."""
    at = {"notes": (notes_id, "notes"), "shop": (shop_id, "shop"), "vault": (vault_id, "vault"), "plain": (notes_id, "notes")}
    workspaces = [{"name": n, "serverID": at[n][0], "address": f"{at[n][1]}:6767"} for n in names]
    with open("/tmp/wanted.tmp", "w") as f:
        json.dump({"workspaces": workspaces}, f)
    os.replace("/tmp/wanted.tmp", "/tmp/wanted.json")


welcomed = []


def approve(pg, asked, seconds):
    end = time.time() + seconds
    allow = pg.get_by_test_id("plugin-execution-approval-allow").first
    # Paseo's welcome dialog comes before, after or on top of the approval. Whichever is covered
    # can't be clicked and gets its turn later.
    skip = pg.get_by_test_id("onboarding-modal").get_by_text("Skip setup").first
    # The plugin's button shows that the app has settled. A few quiet seconds more, so that
    # "nothing was asked" can still fail.
    plugin_button = pg.get_by_role("button", name="Sandboxes", exact=True).first
    quiet = None
    while time.time() < end:
        if skip.is_visible() or allow.is_visible() or not plugin_button.is_visible():
            quiet = None
        else:
            quiet = quiet or time.time()
            if time.time() - quiet >= 5:
                return
        for button in (skip, allow):
            if not button.is_visible():
                continue
            if button is skip:
                welcomed.append(True)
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


def on(pg, testid):
    """The one on screen: Paseo keeps screens it has shown before."""
    return pg.get_by_test_id(testid).locator("visible=true")


def open_screen(pg):
    pg.get_by_role("button", name="Sandboxes", exact=True).first.click()
    expect(on(pg, "kaw-new")).to_be_visible()


def open_sandbox(pg, name, server_id):
    open_screen(pg)
    expect(on(pg, f"kaw-open-{name}")).to_be_enabled(timeout=60000)
    on(pg, f"kaw-open-{name}").click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(server_id)}/workspace/"), timeout=30000)


def project(pg, key):
    return pg.get_by_test_id(f"sidebar-project-row-{key}")


def sidebar_and_tabs(pg):
    """What Paseo itself shows of the two sandboxes."""
    open_sandbox(pg, "shop", shop_id)
    open_sandbox(pg, "notes", notes_id)
    # One project each, named after the repository or the sandbox; none called "workspace".
    expect(project(pg, "remote:github.com/someone/online-shop")).to_be_visible()
    expect(project(pg, f"host:{notes_id}:/workspace/notes")).to_be_visible()
    expect(project(pg, f"host:{notes_id}:/workspace")).to_have_count(0)
    expect(on(pg, "workspace-new-tab-button")).to_be_visible()
    shot(pg, "sidebar")

    on(pg, "workspace-new-tab-button").click()
    menu = pg.get_by_test_id("workspace-new-tab-menu")
    expect(menu).to_contain_text("Terminal")
    # No second way to the harnesses.
    for name in ("Terminal profiles", "Claude Code", "Codex", "OpenCode"):
        expect(menu).not_to_contain_text(name)
    shot(pg, "new-tab-menu")
    pg.get_by_test_id("workspace-new-tab-menu-terminal").click()
    pg.wait_for_function("() => window.kawShown()")
    on_screen(pg, "$")  # what is typed before the shell is there gets lost
    pg.keyboard.type("echo term-$((40+2)); pwd\n")
    on_screen(pg, "term-42", "/workspace/notes")
    shot(pg, "terminal")

    pg.get_by_test_id("sidebar-global-new-workspace").click()
    on(pg, "host-picker-trigger").click()
    for server_id in (notes_id, shop_id):
        expect(pg.get_by_test_id(f"new-workspace-host-picker-option-{server_id}")).to_be_visible()
    # Our build doesn't offer the home server.
    expect(pg.get_by_test_id(f"new-workspace-host-picker-option-{home_id}")).to_have_count(0 if PATCHED else 1)
    shot(pg, "new-workspace-hosts")
    pg.keyboard.press("Escape")


# Every terminal the app makes, so that the one on screen can be found.
TERMINALS = """
window.kawTerminals = [];
let last;
Object.defineProperty(window, '__paseoTerminal', {
  configurable: true, get: () => last, set: (t) => { last = t; if (t) window.kawTerminals.push(t); },
});
window.kawShown = () => window.kawTerminals.find((t) => t.element?.isConnected && t.element.checkVisibility({ visibilityProperty: true }));
"""

READ = """() => {
  const b = window.kawShown()?.buffer.active;
  if (!b) return '';
  let text = '';
  for (let i = 0; i < b.length; i++) text += (b.getLine(i).isWrapped ? '' : '\\n') + b.getLine(i).translateToString(true);
  return text;
}"""


def on_screen(pg, *texts):
    """Waits until the terminal on screen says all of texts, and returns what it says."""
    end = time.time() + 30
    while True:
        said = pg.evaluate(READ)
        if all(t in said.replace("\n", "") or t in said for t in texts):
            return said
        assert time.time() < end, f"the terminal on screen says {said!r}, not {texts}"
        pg.wait_for_timeout(300)


def click_link(pg, url):
    at = pg.evaluate("""(url) => {
      const t = window.kawShown(), b = t.buffer.active, box = t.element.querySelector('.xterm-screen').getBoundingClientRect();
      for (let i = b.viewportY; i < b.viewportY + t.rows; i++) {
        const col = b.getLine(i)?.translateToString(true).indexOf(url.slice(0, 12));
        if (col >= 0) return { x: box.left + (col + 3.5) * box.width / t.cols, y: box.top + (i - b.viewportY + 0.5) * box.height / t.rows };
      }
    }""", url)
    assert at, "no link to click"
    pg.evaluate("window.kawOpened = []; window.open = (u) => { window.kawOpened.push(u); return null; }")
    pg.mouse.move(at["x"], at["y"])
    pg.wait_for_timeout(500)
    pg.mouse.click(at["x"], at["y"])
    pg.wait_for_function("(url) => window.kawOpened.includes(url)", arg=url)


def sign_in(pg, account, size=DESKTOP, name="notes", server=None):
    tid = lambda t: on(pg, t)
    if "/plugin/" not in pg.url:
        open_screen(pg)
    resize(pg, size)  # the sidebar is out of the way on a phone
    tid(f"kaw-signin-{account}-{name}").click()
    # The page is loaded anew to show the terminal (client/open.ts).
    with pg.expect_event("load", timeout=30000):
        tid("kaw-confirm").dblclick()
    pg.wait_for_url(re.compile(f"/h/{re.escape(server or notes_id)}/workspace/"), timeout=30000)


def add_project(pg):
    pg.locator('[data-testid="sidebar-add-project"]:visible, [data-testid="sidebar-empty-add-project"]:visible').first.click()


def rows(pg):
    return pg.locator('[data-testid^="sidebar-project-row-"]')


def new_project(pg):
    """Without a sandbox, Paseo's ways to start work lead to the Sandboxes screen."""
    tid = lambda t: on(pg, t)
    # Where a new browser lands.
    expect(tid("kaw-new")).to_be_visible()
    shot(pg, "landed")
    # Twice: the screen stays mounted.
    for _ in range(2):
        add_project(pg)
        expect(tid("kaw-name")).to_be_visible()
        shot(pg, "add-project")
        tid("kaw-cancel").click()
        expect(tid("kaw-confirm")).to_have_count(0)
    on(pg, "sidebar-global-new-workspace").click()
    pg.wait_for_url(re.compile("/plugin/"))
    expect(tid("kaw-new")).to_be_visible()
    expect(on(pg, "host-picker-trigger")).to_have_count(0)


def accounts(pg, api):
    tid = lambda t: on(pg, t)
    claude, codex = "https://example.com/claude-login", "https://example.com/codex-device"
    open_screen(pg)
    expect(tid("kaw-signin-claude-notes")).to_have_text("Sign in to Claude")
    expect(tid("kaw-signin-codex-notes")).to_have_text("Sign in to Codex (ChatGPT)")
    # The rare actions don't show until asked for.
    expect(tid("kaw-delete-notes").locator("visible=true")).to_have_count(0)
    expect(tid("kaw-next-notes")).to_be_visible()
    shot(pg, "cards")
    tid("kaw-signin-codex-notes").click()
    expect(pg.get_by_text("an agent working in it could read the login").first).to_be_visible()
    shot(pg, "signin-dialog")
    resize(pg, PHONE)
    shot(pg, "phone-signin-dialog")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    expect(tid("kaw-next-notes")).to_have_count(0)
    expect(tid("kaw-next-shop")).to_be_visible()
    shot(pg, "phone-cards")
    tid("kaw-more-notes").click()
    expect(tid("kaw-delete-notes")).to_be_visible()
    shot(pg, "phone-cards-more")
    tid("kaw-more-notes").click()
    resize(pg, DESKTOP)
    pg.reload()
    open_screen(pg)
    expect(tid("kaw-next-shop")).to_be_visible()
    expect(tid("kaw-next-notes")).to_have_count(0)

    sign_in(pg, "claude")
    on_screen(pg, f"Open {claude} to sign in")
    shot(pg, "signin-claude")
    click_link(pg, claude)
    pg.mouse.click(700, 500)
    pg.keyboard.type("ok\n")
    on_screen(pg, "You are signed in to Claude. You can close this tab.")
    shot(pg, "signin-claude-done")

    # A second terminal comes to the front although another is open there. Ctrl+C ends the
    # command, and what happened stays readable.
    sign_in(pg, "codex")
    on_screen(pg, f"Open {codex} to sign in")
    pg.mouse.click(700, 500)
    pg.keyboard.press("Control+c")
    on_screen(pg, "Signing in to Codex did not work.", codex)
    shot(pg, "signin-codex-failed")

    # While it is open, "Sign in" goes to it instead of starting another.
    sign_in(pg, "claude")
    on_screen(pg, "You are signed in to Claude.", claude)
    tabs = pg.locator('[data-testid^="workspace-tab-terminal_"]')
    expect(tabs.filter(has_text="Sign in to Claude")).to_have_count(1)
    sign_in(pg, "codex", PHONE)
    on_screen(pg, "Signing in to Codex did not work.")
    shot(pg, "phone-signin")
    resize(pg, DESKTOP)


def github(pg, api):
    """A private repository: not cloned at the start, copied in by signing in to GitHub. Before
    and after it is one folder, one project and one row in the sidebar."""
    tid = lambda t: on(pg, t)
    repository = "https://github.com/someone/private-app.git"
    api.reply("POST", "workspaces", {"name": "vault", "repository": {"url": repository}})
    api.workspaces["vault"]["repositoryMissing"] = True
    wanted("notes", "shop", "vault")
    before = project(pg, f"host:{vault_id}:/workspace/private-app")
    after = project(pg, "remote:github.com/someone/private-app")
    rows_of = pg.locator(f'[data-testid^="sidebar-workspace-row-{vault_id}:"]')

    def one(there, gone):
        expect(there).to_have_count(1)
        expect(gone).to_have_count(0)
        expect(rows_of).to_have_count(1)
        expect(project(pg, f"host:{vault_id}:/workspace")).to_have_count(0)

    open_screen(pg)
    expect(tid("kaw-missing-vault")).to_be_visible(timeout=60000)
    expect(tid("kaw-open-vault")).to_be_enabled(timeout=60000)
    expect(tid("kaw-signin-github-vault")).to_have_text("Sign in to GitHub")
    # Looking adds nothing to the sidebar.
    pg.wait_for_timeout(5000)
    expect(rows_of).to_have_count(0)
    shot(pg, "not-cloned")
    resize(pg, PHONE)
    shot(pg, "phone-not-cloned")
    resize(pg, DESKTOP)

    # Open doesn't land in an empty folder without saying so.
    warning = "An agent in vault can then read and change every repository this sign-in covers."
    tid("kaw-open-vault").click()
    expect(pg.get_by_text(warning)).to_be_visible()
    shot(pg, "open-missing")
    resize(pg, PHONE)
    shot(pg, "phone-open-missing")
    resize(pg, DESKTOP)
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)

    sign_in(pg, "claude", name="vault", server=vault_id)
    on_screen(pg, "Open https://example.com/claude-login to sign in")
    one(before, after)
    # A terminal of the user's, open in the folder before the clone.
    on(pg, "workspace-new-tab-button").click()
    pg.get_by_test_id("workspace-new-tab-menu-terminal").click()
    on_screen(pg, "$")
    pg.keyboard.type("pwd; ls -A | wc -l\n")
    on_screen(pg, "/workspace/private-app\n0")

    open_screen(pg)
    tid("kaw-signin-github-vault").click()
    expect(pg.get_by_text(warning)).to_be_visible()
    expect(tid("kaw-other")).to_have_count(0)
    shot(pg, "github-dialog")
    tid("kaw-cancel").click()
    sign_in(pg, "github", name="vault", server=vault_id)
    on_screen(pg, "Open https://example.com/github-device to sign in")
    shot(pg, "signin-github")
    pg.mouse.click(700, 500)
    pg.keyboard.type("ok\n")
    on_screen(pg, "You are signed in to GitHub. You can close this tab.")

    # The folder holds the repository now, although the start's answer still says it doesn't.
    open_screen(pg)
    expect(tid("kaw-missing-vault")).to_have_count(0, timeout=60000)
    shot(pg, "cloned")
    resize(pg, PHONE)
    shot(pg, "phone-cloned")
    resize(pg, DESKTOP)
    open_sandbox(pg, "vault", vault_id)
    one(after, before)
    pg.locator('[data-testid^="workspace-tab-terminal_"]').filter(has_text="Terminal").click()
    on_screen(pg, "/workspace/private-app")
    pg.keyboard.type("ls\n")
    on_screen(pg, "README.md")
    shot(pg, "opened-clone")

    del api.workspaces["vault"]
    wanted("notes", "shop")
    # What the rest of the test deletes and restores had a repository.
    api.workspaces["notes"]["repository"] = {"url": repository}


def restore(pg, api):
    tid = lambda t: on(pg, t)
    field = lambda name: tid(name).locator("input")
    # A kept disk's name can't be used for a new sandbox: restoring is offered instead.
    tid("kaw-new").click()
    # A name taken from the repository meets the kept disk the same way.
    field("kaw-url").fill("https://github.com/someone/Notes.git")
    expect(tid("kaw-kept-name")).to_be_visible()
    expect(tid("kaw-confirm")).to_be_disabled()
    field("kaw-url").fill("")
    expect(tid("kaw-kept-name")).to_have_count(0)
    field("kaw-name").fill("notes")
    expect(tid("kaw-kept-name")).to_be_visible()
    expect(tid("kaw-confirm")).to_be_disabled()
    shot(pg, "kept-name")
    resize(pg, PHONE)
    reveal(pg, tid("kaw-restore-instead"))
    expect(tid("kaw-restore-instead")).to_be_in_viewport()
    shot(pg, "phone-kept-name")
    resize(pg, DESKTOP)
    tid("kaw-restore-instead").click()
    expect(pg.get_by_text("The sandbox comes back with its files, chats and sign-ins.")).to_be_visible()
    expect(pg.get_by_text("Repository: github.com/someone/private-app").first).to_be_visible()
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)

    tid("kaw-kept-restore-notes").click()
    tid("kaw-profile").get_by_text("default").click()
    pg.get_by_text("large", exact=True).click()
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    shot(pg, "restore")
    resize(pg, PHONE)
    shot(pg, "phone-restore")
    reveal(pg, tid("kaw-confirm"))
    expect(tid("kaw-confirm")).to_be_in_viewport()
    resize(pg, DESKTOP)
    api.refusal = "you may have at most 1 sandboxes"
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("You may have at most 1 sandboxes.")
    shot(pg, "restore-refused")
    tid("kaw-confirm").dblclick()
    expect(tid("kaw-state-notes")).to_have_text("Starting…")
    expect(tid("kaw-kept")).to_have_count(0)
    assert api.sent("POST")[-1] == ("workspaces", {"name": "notes", "restore": True, "profile": "large", "grants": ["deepseek"]}), api.sent("POST")
    shot(pg, "restored")
    act(pg, "delete", "notes")
    tid("kaw-confirm").click()
    expect(tid("kaw-kept-notes")).to_be_visible()


def kept_disks(pg, api):
    tid = lambda t: on(pg, t)
    expect(tid("kaw-kept-notes")).to_be_visible()
    expect(tid("kaw-kept-notes")).to_contain_text("github.com/someone/private-app · 30 GB")
    shot(pg, "kept")
    restore(pg, api)

    tid("kaw-kept-delete-notes").click()
    typed = tid("kaw-confirm-name").locator("input")
    expect(pg.get_by_text("Its files are gone for good. Nobody can bring them back.")).to_be_visible()
    expect(tid("kaw-confirm")).to_be_disabled()
    typed.fill("note")
    expect(tid("kaw-confirm")).to_be_disabled()
    shot(pg, "kept-confirm")
    typed.fill("notes")
    api.refusal = "the disk is in use by its sandbox"
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("The disk is in use by its sandbox.")
    shot(pg, "kept-refused")
    tid("kaw-cancel").click()

    resize(pg, PHONE)
    shot(pg, "phone-kept")
    tid("kaw-kept-delete-notes").click()
    shot(pg, "phone-kept-confirm")
    typed.fill("notes")
    tid("kaw-confirm").click()
    expect(tid("kaw-kept-deleting-notes")).to_have_text("Deleting…")
    expect(tid("kaw-kept-delete-notes")).to_have_count(0)
    shot(pg, "phone-kept-deleting")
    resize(pg, DESKTOP)
    expect(tid("kaw-kept")).to_have_count(0, timeout=30000)
    assert api.sent("DELETE")[-1] == ("disks/notes", None), api.sent("DELETE")


def first(pg, api):
    tid = lambda t: on(pg, t)
    field = lambda name: tid(name).locator("input")
    wanted()
    asked = start(pg)
    if PATCHED:
        assert asked == [], f"asked about our own plugin: {asked}"
        assert not welcomed, "Paseo's welcome dialog opened"
        new_project(pg)
    else:
        assert len(asked) == 1 and "kube-agent-workspaces" in asked[0], f"approval asked: {asked}"
    shot(pg, "home")
    open_screen(pg)
    expect(tid("kaw-empty")).to_be_visible()
    expect(tid("kaw-about")).to_have_text(ABOUT)
    expect(tid("kaw-month")).to_have_text("Model costs this month: $3.50 of $20.00")
    shot(pg, "empty")

    tid("kaw-new").click()
    field("kaw-name").fill("notes")
    # Access is offered without opening anything.
    expect(tid("kaw-grant-deepseek")).to_be_visible()
    tid("kaw-more").click()
    tid("kaw-profile").get_by_text("default").click()
    pg.get_by_text("large", exact=True).click()
    field("kaw-storage").fill("20")
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    shot(pg, "create")
    tid("kaw-confirm").dblclick()
    expect(tid("kaw-state-notes")).to_have_text("Starting…")
    assert api.sent("POST") == [("workspaces", {"name": "notes", "profile": "large", "storage": "20Gi", "grants": ["deepseek"]})], api.sent("POST")
    wanted("notes")
    expect(tid("kaw-message-notes")).to_be_visible()
    models = " OpenCode also works without signing in."
    expect(tid("kaw-next-notes")).to_have_text("Next: sign in, once it is running." + models)
    shot(pg, "starting")
    expect(tid("kaw-state-notes")).to_have_text("Running", timeout=30000)
    expect(tid("kaw-details-notes")).to_have_text("Model costs: $0.42 of $5.00 · Disk: 20 GB")
    expect(tid("kaw-message-notes")).to_have_count(0)
    expect(tid("kaw-next-notes")).to_have_text("Next: sign in." + models)
    shot(pg, "running")

    tid("kaw-new").click()
    field("kaw-name").fill("notes")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("This name is taken.")
    shot(pg, "name-taken")
    tid("kaw-cancel").click()

    act(pg, "disk", "notes")
    field("kaw-new-storage").fill("1")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("Storage can only grow.")
    field("kaw-new-storage").fill("30")
    tid("kaw-confirm").click()
    expect(tid("kaw-details-notes")).to_contain_text("Disk: 30 GB")

    act(pg, "access", "notes")
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    shot(pg, "access")
    tid("kaw-confirm").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    assert api.sent("PATCH")[-1] == ("workspaces/notes", {"grants": []}), api.sent("PATCH")

    act(pg, "stop", "notes")
    expect(pg.get_by_text("Agents that are running in it end. Your files stay")).to_be_visible()
    shot(pg, "stop")
    tid("kaw-confirm").click()
    expect(tid("kaw-state-notes")).to_have_text("Stopping…")
    expect(tid("kaw-state-notes")).to_have_text("Stopped", timeout=30000)
    tid("kaw-start-notes").click()
    expect(tid("kaw-state-notes")).to_have_text("Running", timeout=30000)

    # Phone width: the same screen, and its dialogs as sheets.
    resize(pg, PHONE)
    shot(pg, "phone-list")
    tid("kaw-new").click()
    field("kaw-name").fill("second")
    tid("kaw-more").click()
    shot(pg, "phone-create")
    # The rest of the sheet, down to the button, can be reached.
    reveal(pg, tid("kaw-confirm"))
    expect(tid("kaw-confirm")).to_be_in_viewport()
    shot(pg, "phone-create-more")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    act(pg, "delete", "notes")
    expect(pg.get_by_text('no new sandbox can be named "notes"')).to_be_visible()
    shot(pg, "phone-delete")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    resize(pg, DESKTOP)

    # A sandbox with a repository, the normal case.
    tid("kaw-new").click()
    field("kaw-url").fill(REPOSITORY)
    # Without a name it is named after the repository, which shows before creating.
    expect(field("kaw-name")).to_have_attribute("placeholder", "online-shop")
    expect(tid("kaw-confirm")).to_be_enabled()
    shot(pg, "create-derived-name")
    field("kaw-name").fill("shop")
    shot(pg, "create-repository")
    tid("kaw-confirm").click()
    wanted("notes", "shop")
    expect(tid("kaw-state-shop")).to_have_text("Running", timeout=30000)
    assert api.sent("POST")[-1] == ("workspaces", {"name": "shop", "repository": {"url": REPOSITORY}, "profile": "default"}), api.sent("POST")
    # Our build keeps one screen for each time it was asked for a new sandbox: only one shows.
    expect(pg.get_by_text("github.com/someone/online-shop").locator("visible=true")).to_be_visible()
    shot(pg, "page")
    # Open goes to the sandbox's host, which the home server connects to.
    sidebar_and_tabs(pg)
    accounts(pg, api)
    github(pg, api)

    # Away from the screen, and with the tab hidden, nothing is asked. Back goes to a sandbox that
    # is still there: the page of a deleted one gives way to the screen.
    pg.locator(f'[data-testid^="sidebar-workspace-row-{notes_id}:"]').first.click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(notes_id)}/workspace/"))
    open_screen(pg)
    pg.go_back()
    pg.wait_for_url(re.compile(f"/h/{re.escape(notes_id)}/workspace/"))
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

    del api.workspaces["shop"]
    act(pg, "delete", "notes")
    shot(pg, "delete")
    tid("kaw-confirm").click()
    expect(tid("kaw-empty")).to_be_visible()
    assert api.sent("DELETE") == [("workspaces/notes", None)], api.sent("DELETE")
    # The host sync takes their hosts away. Our build drops them and their projects with them;
    # stock Paseo keeps them in the browser.
    # With the workspace of a deleted sandbox in front, as when it is deleted elsewhere.
    pg.locator(f'[data-testid^="sidebar-workspace-row-{notes_id}:"]').first.click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(notes_id)}/workspace/"))
    gone = pg.url
    wanted()
    if PATCHED:
        # The hosts go, their projects with them, and the app leaves for the Sandboxes screen.
        expect(rows(pg)).to_have_count(0, timeout=90000)
        expect(tid("kaw-new")).to_be_visible()
        assert notes_id not in pg.url, pg.url
        shot(pg, "deleted")
        # Nor does the old address bring anything back.
        pg.goto(gone, wait_until="domcontentloaded")
        expect(tid("kaw-new")).to_be_visible()
        expect(rows(pg)).to_have_count(0)
        assert notes_id not in pg.url, pg.url
    else:
        pg.wait_for_timeout(30000)
        expect(project(pg, "remote:github.com/someone/online-shop")).to_be_visible()
        shot(pg, "deleted")
        pg.reload()
        expect(project(pg, "remote:github.com/someone/online-shop")).to_be_visible()
    open_screen(pg)
    kept_disks(pg, api)

    # Without cost tracking no cost shows anywhere.
    api.cost = False
    api.workspaces = {}
    api.disks, api.no_disks = {}, True
    api.reply("POST", "workspaces", {"name": "plain"})
    wanted("plain")
    start(pg)
    open_screen(pg)
    expect(tid("kaw-workspace-plain")).to_be_visible()
    expect(pg.get_by_text("Model costs")).to_have_count(0)
    # During an update the gateway may not know kept disks yet: the sandboxes still show.
    assert any(r[1] == "disks" for r in api.requests[-6:])
    expect(tid("kaw-error")).to_have_count(0)
    expect(tid("kaw-kept")).to_have_count(0)
    shot(pg, "no-cost")

    # A sandbox from before has no folder of its name: its files are in /workspace, which opens.
    open_sandbox(pg, "plain", notes_id)
    expect(project(pg, f"host:{notes_id}:/workspace")).to_be_visible()
    shot(pg, "opened-without-folder")
    open_screen(pg)

    api.signed_out = True
    act(pg, "stop", "plain")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.")
    shot(pg, "signed-out")
    tid("kaw-cancel").click()
    expect(tid("kaw-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.", timeout=40000)


def disabled(pg, api):
    # Without the plugin the app is Paseo's own again.
    start(pg)
    add_project(pg)
    expect(pg.get_by_test_id("add-project-flow")).to_be_visible()
    shot(pg, "plugin-disabled")


def upgrade(pg, api):
    # A new image: the new code runs, and nothing is asked again.
    asked = start(pg)
    assert asked == [], f"asked again after an update: {asked}"
    open_screen(pg)
    expect(on(pg, "kaw-new")).to_have_text("New sandbox v2")
    shot(pg, "upgraded")


with sync_playwright() as p:
    context = p.chromium.launch_persistent_context(
        "/tmp/profile", headless=True, viewport=DESKTOP, service_workers="block",
        args=["--unsafely-treat-insecure-origin-as-secure=" + HOME])
    api = Api()
    context.route("**/.kaw/api/v1/**", api.handle)
    context.add_init_script(TERMINALS)
    pg = context.pages[0] if context.pages else context.new_page()
    log = []
    pg.on("console", lambda m: log.append(f"{m.type}: {m.text}"))
    pg.on("pageerror", lambda e: log.append(f"pageerror: {e}"))
    try:
        {"first": first, "disabled": disabled, "upgrade": upgrade}[phase](pg, api)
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
