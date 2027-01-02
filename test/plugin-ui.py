# Drives the Sandboxes plugin in a real Paseo web app. The user API is faked here, on the
# home server's origin; test/plugin-ui.sh sets up the rest.
# Usage: plugin-ui.py first|accounts|disabled|upgrade|projects|phone|signins|states|setup <server IDs of the sandboxes "notes", "shop" and "vault" and of the home server>
import json, os, re, sys, time, traceback
from urllib.parse import unquote
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo
from playwright.sync_api import Error, TimeoutError, expect, sync_playwright

HOME = "http://home:6767"
SHOTS = "/tmp/shots"
DESKTOP, PHONE = {"width": 1300, "height": 850}, {"width": 390, "height": 844}
phase, notes_id, shop_id, vault_id, home_id = sys.argv[1:6]
PATCHED = os.environ.get("PATCHED") == "true"  # our Paseo build, see plugin-ui.sh
REPOSITORY = "https://github.com/someone/online-shop.git"
ABOUT = "A sandbox is an isolated machine. Its projects share its files, access, disk, Git accounts and cost limit."
SIGN_IN_LINK = "https://claude.ai/oauth/authorize?test=1"
ACCOUNTS = re.compile("/settings/hosts/[^/]+/plugins/kube-agent-workspaces/accounts$")
expect.set_options(timeout=20000)
# The browser is far from UTC, so that the day it shows is its own.
ZONE = "Pacific/Auckland"


def deleted_in(days):
    """An instant that many days ahead, late in the UTC day, as the gateway writes it, and the
    text the browser is to show for it."""
    at = (datetime.now(timezone.utc) + timedelta(days=days)).replace(hour=20, minute=0, second=0, microsecond=0)
    there = at.astimezone(ZoneInfo(ZONE))
    assert there.date() != at.date()
    return at.strftime("%Y-%m-%dT%H:%M:%SZ"), f"Deleted for good on {there.day} {there:%B}"


class Api:
    """docs/user-api.md as far as the plugin uses it. A change takes a few seconds to happen."""

    def __init__(self):
        self.workspaces, self.requests = {}, []
        self.hosts = None  # by name, where the test hands the stand-ins out
        self.disks, self.refusal = {}, None
        self.kept_days = 14  # None: kept disks are never deleted
        self.no_disks = False  # a gateway from before kept disks
        self.cost, self.signed_out = True, False
        self.no_server_id = False  # the answer to a creation without the sandbox's server ID
        self.missing = None  # the sandbox whose repository can't be cloned
        self.accounts = None  # None: accounts are switched off
        self.restart_needed = []
        self.sign_in = False  # whether the installation has the sign-in service
        self.signing = None  # the sign-in under way
        self.starts = 0
        self.revoked = None  # the account whose token the vendor refuses
        self.full = {}  # by name, why there is no room for it
        self.undeletable = None  # why the next deletion is refused
        self.closes = None  # a Git server somebody else closes again the next time it is opened
        self.git = None  # the accounts on Git servers; None: a gateway without them
        self.approved = False  # the code was typed on GitHub's page
        self.setup = None  # plugin_ui_setup.Setup; None: a gateway from before "My setup"

    def server_id(self, name):
        """The stand-in sandbox a new one runs on: its own by name, else the next free one."""
        if self.hosts is None:
            return {"shop": shop_id, "vault": vault_id}.get(name, notes_id)
        if name not in self.hosts:
            self.hosts[name] = [notes_id, shop_id, vault_id][len(self.hosts)]
        return self.hosts[name]

    def view(self, w):
        if w.get("restarting") and not os.path.exists("/tmp/touch"):
            w["restarting"] = False
        if w["until"] and time.time() > w["until"] and not w.get("restarting"):
            w["phase"], w["until"] = ("Running" if w["powerState"] == "On" else "Off"), 0
            w["message"] = ""
        v = {k: w[k] for k in ("name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt")}
        if w["name"] in self.full and w["powerState"] == "On":
            v.update(phase="Starting", message=self.full[w["name"]], waitsForRoom=True)
        if self.cost:
            v["cost"] = {"spend": "0.42", "budget": "5"}
        v["gitServers"] = w.get("gitServers", [])
        v["gitAccounts"] = w.get("gitAccounts", [])
        if w.get("repositoryMissing"):
            v["repositoryMissing"] = True
        if "useSetup" in w:
            v["useSetup"] = w["useSetup"]
        problem = w.get("setup") or (self.setup and self.setup.helpers.get(w["name"], {}).get("problem"))
        if problem and w.get("useSetup") and w["phase"] == "Running":
            v["setup"] = problem
        return v

    def change(self, w, power):
        w["powerState"] = power
        w["phase"], w["until"] = ("Starting" if power == "On" else "Stopping"), time.time() + 4
        w["message"] = "waiting for the sandbox to answer" if power == "On" else ""

    def account_reply(self, method, path, body):
        if path.startswith("accounts/git/repositories"):
            return self.search_reply(path)
        if method == "GET":
            vendor = lambda id, label, billing, harnesses, defaults, models: {
                "id": id, "label": label, "billing": billing, "harnesses": harnesses, "defaultHarnesses": defaults, "models": models}
            return 200, {
                "enabled": self.accounts is not None,
                "providers": [] if self.accounts is None else [
                    vendor("claude", "Claude subscription", "plan", ["claude"], ["claude"], ["claude-opus-5-6", "claude-haiku-5-5"]),
                    vendor("anthropic", "Anthropic", "vendor", ["claude", "codex", "opencode"], ["claude", "opencode"], ["claude-opus-5-6"]),
                    vendor("openai", "OpenAI", "vendor", ["claude", "codex", "opencode"], ["codex", "opencode"], ["gpt-5.1"]),
                    vendor("deepseek", "DeepSeek", "vendor", ["claude", "codex", "opencode"], ["opencode"], ["deepseek-chat", "deepseek-reasoner"])],
                "accounts": self.accounts or [],
                "restartNeeded": self.restart_needed,
                **({"signIn": ["claude"]} if self.sign_in else {}),
                **({} if self.git is None else {"git": {"signIn": self.sign_in, "accounts": self.git}})}
        if path == "accounts" and body["provider"] in ("github", "git"):
            return self.git_added(body)
        if self.git is not None and method != "GET" and (of := [a for a in self.git if path.split("/")[1:2] == [a["id"]]]):
            if method == "DELETE":
                self.git.remove(of[0])
                return 202, {}
            of[0]["signInNeeded"] = False
            return 200, of[0]
        if path == "accounts/sign-in" or path.startswith("accounts/sign-in/"):
            return self.sign_in_reply(path[len("accounts/sign-in/"):], body)
        if path == "accounts/test":
            ok = not (str(body.get("key", "")).startswith("bad") or body.get("id") == self.revoked)
            return 200, {"result": "ok" if ok else "refused", "message": "It works." if ok else "The key was refused."}
        if path == "accounts":
            account = new_account(f"a{len(self.accounts) + 1:012d}", body["provider"], body["label"], "claude-opus-5-6")
            self.accounts.append(account)
            self.restart_needed = ["notes"]
            return 201, account
        account = next(a for a in self.accounts if a["id"] == path.split("/")[1])
        if method == "DELETE":
            self.accounts.remove(account)
            return 202, {}
        if method == "PATCH":
            account.update(body)
        return 200, account

    def git_account(self, kind, server, login, **more):
        account = {"id": f"a{len(self.git) + 101:012d}", "kind": kind, "server": server, "login": login, "pasted": True,
                   "signInNeeded": False, "createdAt": "2026-12-25T00:00:00Z", **more}
        self.git.append(account)
        return account

    def git_added(self, body):
        if body["key"].startswith("bad"):
            return 400, {"error": {"code": "invalid", "message": "git.example.org refused this token", "field": "key"}}
        if body["provider"] == "github":
            return 201, self.git_account("github", "https://github.com", "octo")
        server = "https://" + body["server"].removeprefix("https://").rstrip("/")
        if "plain" not in server:
            return 201, self.git_account("forgejo", server, "ann")
        if not body.get("username"):
            return 400, {"error": {"code": "invalid", "message": "this server also needs your user name", "field": "username"}}
        return 201, self.git_account("git", server, body["username"])

    def search_reply(self, path):
        """What the user's accounts find: each its own, and one that no longer works says so."""
        query = unquote(path.split("?query=", 1)[1]).lower()
        found, problems = [], []
        for account in self.git or []:
            host = account["server"].removeprefix("https://")
            if account["signInNeeded"]:
                problems.append({"account": account["id"], "code": "conflict", "text": f"{host} no longer accepts the token of {account['login']}"})
                continue
            if account["kind"] == "git":
                continue
            names = {"github": [("someone/private-app", "private", True), ("elsewhere/tools", "public", False)],
                     "forgejo": [("ann/notes", "private", True)]}[account["kind"]]
            found += [{"id": f"{account['id']}-{name}", "account": account["id"], "nameWithOwner": name, "description": "",
                       "visibility": visibility, "updatedAt": "2026-12-20T00:00:00Z", "cloneUrl": f"https://{host}/{name}.git",
                       "canPush": push} for name, visibility, push in names if query in name]
        # One row for what two accounts find, the older one's, as the controller has it.
        first = {r["cloneUrl"]: r for r in reversed(found)}
        return 200, {"repositories": list(reversed(first.values())), "problems": problems}

    def use_accounts(self, w, ids):
        """A sandbox that gets the GitHub account can clone the private repository: test/plugin-ui.sh's
        stand-in for git looks for that."""
        for account in self.git or []:
            if account["id"] in ids and account["id"] not in w.get("gitAccounts", []) and account["kind"] != "git":
                touch({notes_id: "notes", shop_id: "shop", vault_id: "vault"}.get(w["serverID"], "notes"), f"signed-{account['kind']}")
        w["gitAccounts"] = sorted(ids)

    def sign_in_reply(self, what, body):
        """The sign-in service's states. A code that starts with "good" is the right one."""
        s = self.signing
        if not what:
            self.starts += 1
            self.signing = s = {"id": f"s{self.starts}", "of": body, "state": "starting", "until": time.time() + 2}
        elif not s or body["id"] != s["id"]:
            return 404, {"error": {"code": "not_found", "message": "there is no such sign-in"}}
        if what == "code":
            s.update(state="checking", code=body["code"], until=time.time() + 2, codeRefused=False)
        if what == "cancel":
            s.update(state="failed", message="Signing in was cancelled.", until=0)
        github = s["of"].get("provider") == "github"
        if github and s["state"] == "waiting" and self.approved:
            s["state"], self.approved = "done", False
            if "account" not in s["of"]:
                s["account"] = self.git_account("github", "https://github.com", "octo", pasted=False)["id"]
            else:
                s["account"] = s["of"]["account"]
        if s["until"] and time.time() > s["until"]:
            s["until"] = 0
            if s["state"] == "starting":
                s["state"] = "waiting"
            elif not s["code"].startswith("good"):
                s.update(state="waiting", codeRefused=True)
            else:
                s["state"] = "done"
                of = s["of"]
                if "account" in of:
                    s["account"], self.revoked = of["account"], None
                else:
                    s["account"] = f"a{len(self.accounts) + 1:012d}"
                    self.accounts.append(new_account(s["account"], "claude", of["label"], "claude-opus-5-6"))
        view = {k: s[k] for k in ("id", "state", "codeRefused", "account", "message") if s.get(k)}
        if s["state"] in ("waiting", "checking"):
            view["link"] = "https://github.com/login/device" if github else SIGN_IN_LINK
        if github and s["state"] == "waiting":
            view["userCode"] = "ABCD-1234"
        return 200, view

    def open_servers(self, w, servers):
        """As the gateway: github.com is reached anyway. test/plugin-ui.sh's stand-in for git lets
        a server through once it is told it is open."""
        kept = [s for s in servers if s != "github.com"]
        if self.closes in kept:
            kept.remove(self.closes)
            self.closes = None
        for server in set(kept) - set(w.get("gitServers", [])):
            touch({notes_id: "notes", shop_id: "shop", vault_id: "vault"}.get(w["serverID"], "notes"), f"opened-{server}")
        w["gitServers"] = sorted(kept)

    def check_reply(self, url):
        host = url.split("/")[2]
        state = {"private.example.org": "private", "moved.example.org": "moved", "down.example.org": "unreachable"}.get(host, "open")
        if "private-app" in url or "/secret.git" in url:
            state = "login"
        return 200, {"host": host, "state": state, **({"to": "codeberg.org"} if state == "moved" else {})}

    def reply(self, method, path, body):
        if path.split("?")[0].split("/")[0] == "setup" or re.fullmatch(r"workspaces/[^/]+/setup(/.*)?", path):
            reply = self.setup and self.setup.reply(self, method, path, body)
            return reply or (404, {"error": {"code": "not_found", "message": "there is nothing here"}})
        if path == "accounts" or path.startswith("accounts/"):
            return self.account_reply(method, path, body)
        if path == "me":
            me = {"name": "alice", "csrf": "tok"}
            if self.cost:
                me["cost"] = {"spend": "3.5", "budget": "20"}
            return 200, me
        if path == "git/check":
            return self.check_reply(body["url"])
        if path == "options":
            return 200, {"profiles": [{"name": "default", "storage": "10Gi"}, {"name": "large", "storage": "50Gi"}],
                         "grants": [{"name": "deepseek", "hosts": ["api.deepseek.com"]}],
                         **({"keptDiskDays": self.kept_days} if self.kept_days else {})}
        if path == "disks" and self.no_disks:
            return 404, {"error": {"code": "not_found", "message": "there is nothing here"}}
        if path == "disks":
            # A disk goes a few seconds after it was asked to.
            self.disks = {n: d for n, d in self.disks.items() if not d["until"] or time.time() < d["until"]}
            return 200, {"disks": [{**{k: d[k] for k in ("name", "storage", "createdAt", "repository", "deletesAt") if d.get(k)},
                                    **({"useSetup": d["useSetup"]} if "useSetup" in d else {})} for d in self.disks.values()]}
        if path.startswith("disks/"):
            if self.refusal:
                message, self.refusal = self.refusal, None
                return 409, {"error": {"code": "conflict", "message": message}}
            self.disks[path.split("/")[1]]["until"] = time.time() + 7
            return 202, {}
        # A deleted workspace goes a few seconds after it was asked to.
        self.workspaces = {n: w for n, w in self.workspaces.items() if not w.get("gone") or time.time() < w["gone"]}
        if path == "workspaces" and method == "GET":
            return 200, {"workspaces": [self.view(w) for w in self.workspaces.values()]}
        if path == "workspaces":
            if body.get("restore") and self.refusal:
                message, self.refusal = self.refusal, None
                return 403, {"error": {"code": "forbidden", "message": message}}
            if body["name"] in self.workspaces:
                return 409, {"error": {"code": "conflict", "message": "this name is taken"}}
            w = {"name": body["name"], "repository": body.get("repository"), "profile": body.get("profile", "default"),
                 "storage": body.get("storage", "10Gi"), "grants": body.get("grants", []), "serverID": self.server_id(body["name"]),
                 "createdAt": "2026-12-23T00:00:00Z", "powerState": "On", "phase": "Starting", "message": "", "until": 0,
                 "repositoryMissing": body["name"] == self.missing}
            self.open_servers(w, body.get("gitServers", []))
            self.use_accounts(w, body.get("gitAccounts", []))
            if self.setup:
                w["useSetup"] = True
            if body.get("restore"):
                disk = self.disks.pop(w["name"])
                w.update(storage=disk["storage"], createdAt=disk["createdAt"], repository=disk.get("repository"))
                if self.setup:
                    w["useSetup"] = disk.get("useSetup", False)
            if "useSetup" in body:
                w["useSetup"] = body["useSetup"]
            self.change(w, "On")
            self.workspaces[w["name"]] = w
            return 201, {**self.view(w), **({"serverID": ""} if self.no_server_id else {})}
        w = self.workspaces[path.split("/")[1]]
        if method == "DELETE" and self.undeletable:
            message, self.undeletable = self.undeletable, None
            return 409, {"error": {"code": "conflict", "message": message}}
        if method == "DELETE":
            w["gone"] = time.time() + 6
            self.disks[w["name"]] = {"name": w["name"], "storage": w["storage"], "createdAt": w["createdAt"], "repository": w["repository"], "until": 0,
                                     "deletesAt": deleted_in(self.kept_days)[0] if self.kept_days else None}
            return 202, {"volume": w["name"] + "-home"}
        if body.get("storage") == "1Gi":
            return 400, {"error": {"code": "invalid", "message": "storage can only grow"}}
        if "powerState" in body:
            self.change(w, body["powerState"])
            if body["powerState"] == "On" and w["name"] in self.restart_needed:
                self.restart_needed = []
                # test/plugin-ui.sh gives the sandbox the new account. The sandbox isn't Running
                # until that is through; waiting for it here would hold up the answer.
                touch("notes", "restart", wait=False)
                w["restarting"] = True
        w.update({k: body[k] for k in ("storage", "grants", "useSetup") if k in body})
        if "gitServers" in body:
            self.open_servers(w, body["gitServers"])
        if "gitAccounts" in body:
            self.use_accounts(w, body["gitAccounts"])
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
        """The writes: looking at a typed address is none."""
        return [(p, b) for m, p, b in self.requests if m == method and p != "git/check"]


def new_account(id, vendor, label, *models, **more):
    return {"id": id, "provider": vendor, "label": label, "models": list(models), "harnesses": ["claude"],
            "billing": "plan" if vendor == "claude" else "vendor", "phase": "Ready", "message": "",
            "createdAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), **more}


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


def button_shape(pg, testid):
    """Paseo's own button: round ends, and its default height at this width."""
    button = on(pg, testid)
    expect(button).to_have_css("border-top-left-radius", "9999px")
    height = 44 if pg.viewport_size["width"] < 768 else 32
    assert round(button.bounding_box()["height"]) == height, (testid, button.bounding_box())


def background(element):
    return element.evaluate("e => getComputedStyle(e).backgroundColor")


def act(pg, what, name):
    """Stop, Access, Add disk space and Delete are behind the card's "More"."""
    button = on(pg, f"kaw-{what}-{name}")
    if not button.is_visible():
        on(pg, f"kaw-more-{name}").click()
    if what == "delete":  # it only asks: red text, and the fill is on the dialog's button
        expect(button).to_have_css("background-color", "rgba(0, 0, 0, 0)")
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


def touch(sandbox, what, wait=True):
    """Has test/plugin-ui.sh make /tmp/<what> in the sandbox, or do what it knows by that name,
    and returns once that is done."""
    while os.path.exists("/tmp/touch"):
        time.sleep(0.2)
    with open("/tmp/touch.tmp", "w") as f:
        f.write(f"{sandbox} {what}")
    os.replace("/tmp/touch.tmp", "/tmp/touch")
    while wait and os.path.exists("/tmp/touch"):
        time.sleep(0.2)


def opened_project(pg, server_id, folder=None):
    """The new sandbox's project has opened by itself, on the page for its first task."""
    pg.wait_for_url(re.compile(rf"/new\?(.*&)?serverId={re.escape(server_id)}(&|$)"), timeout=60000)


def stays(pg, seconds=8):
    at = pg.url
    pg.wait_for_timeout(seconds * 1000)
    assert pg.url == at, f"went from {at} to {pg.url}"


def on(pg, testid):
    """The one on screen: Paseo keeps screens it has shown before."""
    return pg.get_by_test_id(testid).locator("visible=true")


def pick(pg, label):
    """Clicks the row of a list by its text. The page and the sheets behind the list can say the
    same: the row is the one that takes a click, and the last of them as a rule."""
    found = pg.get_by_text(label, exact=True).locator("visible=true")
    end = time.time() + 30
    while time.time() < end:
        for i in reversed(range(found.count())):
            try:
                # Long enough for a slow run: a click given up on can still land.
                return found.nth(i).click(timeout=5000)
            except TimeoutError:
                continue
        pg.wait_for_timeout(200)
    raise AssertionError(f"no {label} to choose")


def leave_settings(pg):
    """Paseo's settings have a sidebar of their own."""
    # After a reload neither is there at first.
    expect(on(pg, "settings-sidebar").or_(sidebar(pg, "new-project" if PATCHED else "workspaces")).first).to_be_visible(timeout=60000)
    if on(pg, "settings-sidebar").count():
        on(pg, "settings-back-to-workspace").click()
        expect(on(pg, "settings-sidebar")).to_have_count(0)


def open_accounts(pg):
    """The accounts, a page of Paseo's settings, from the Sandboxes screen."""
    open_screen(pg)
    on(pg, "kaw-to-accounts").click()
    pg.wait_for_url(ACCOUNTS)
    expect(on(pg, "kaw-accounts-screen")).to_be_visible()


def open_menu(pg):
    """Paseo's Hosts menu, which lists the sandboxes here. A narrow window has it behind "More"."""
    trigger = on(pg, "sidebar-hosts-trigger")
    expect(trigger.or_(on(pg, "sidebar-more")).first).to_be_visible(timeout=60000)
    if not trigger.count():
        on(pg, "sidebar-more").click()
    trigger.click()


def open_screen(pg):
    leave_settings(pg)
    if PATCHED:
        open_menu(pg)
        on(pg, "sidebar-sandbox-manage").click()
    else:
        pg.get_by_role("button", name="Sandboxes", exact=True).first.click()
    expect(on(pg, "kaw-new")).to_be_visible()


def settings_menu(pg):
    """The accounts from Paseo's settings menu, whichever host is chosen there."""
    tid = lambda t: on(pg, t)
    row = tid("settings-section-accounts")

    def own_page():
        """A page like Paseo's own: nothing of a plugin around it."""
        expect(tid("kaw-accounts-screen")).to_be_visible()
        expect(tid("plugin-page-name")).to_have_count(0)
        expect(pg.get_by_text("Back to plugins").locator("visible=true")).to_have_count(0)

    leave_settings(pg)
    tid("sidebar-settings").click()
    expect(row).to_have_text("Accounts")
    tops = [tid(f"settings-section-{s}").bounding_box()["y"] for s in ("general", "accounts", "hosts")]
    assert tops == sorted(tops), tops
    for server_id in (notes_id, home_id):
        tid("settings-host-picker").click()
        tid(f"settings-host-picker-item-{server_id}").click()
        host = tid("settings-host-picker").inner_text()
        # The one entry of that name: our Paseo's own accounts, kept on a host, are not offered.
        expect(pg.get_by_test_id("settings-host-section-providers")).not_to_have_count(0)
        expect(pg.get_by_test_id("settings-host-section-accounts")).to_have_count(0)
        row.click()
        pg.wait_for_url(ACCOUNTS)
        own_page()
        look = "e => getComputedStyle(e).backgroundColor"
        assert row.evaluate(look) != tid("settings-section-general").evaluate(look), "the row doesn't look chosen"
        expect(tid("settings-detail-header-title")).to_have_text("Accounts")
        expect(tid("settings-host-picker")).to_have_text(host)
        shot(pg, "settings-accounts")
        tid("settings-section-general").click()
    # The plugin's own page is about the plugin only.
    tid("settings-host-section-plugins").click()
    tid("plugin-row-kube-agent-workspaces").click()
    expect(tid("plugin-page-name")).to_have_text("Sandboxes")
    pg.wait_for_timeout(2000)
    expect(tid("kaw-accounts-screen")).to_have_count(0)
    shot(pg, "settings-plugin")

    # On a phone the menu is a page of its own, and Back returns to it.
    resize(pg, PHONE)
    pg.goto(HOME + "/settings")
    expect(row).to_be_visible(timeout=60000)
    shot(pg, "phone-settings-menu")
    row.click()
    own_page()
    shot(pg, "phone-settings-accounts")
    pg.get_by_role("button", name="Back", exact=True).locator("visible=true").first.click()
    pg.wait_for_url(re.compile("/settings$"))
    expect(row).to_be_visible()

    # On a phone Paseo puts the bottom of the sidebar behind "More".
    pg.goto(HOME + "/")
    tid("menu-button").first.click(timeout=60000)
    expect(sidebar(pg, "new-project")).to_be_visible()
    shot(pg, "phone-sidebar")
    if PATCHED:
        # A phone has Paseo's menu as an icon in the sidebar's top line.
        expect(tid("sidebar-hosts-trigger")).to_have_attribute("aria-label", "Sandboxes")
        tid("sidebar-hosts-trigger").click()
        expect(tid("sidebar-sandbox-manage")).to_be_visible()
        shot(pg, "phone-sandboxes-menu")
        tid("sidebar-sandbox-manage").click()
    else:
        tid("sidebar-more").click()
        expect(sidebar(pg, "workspaces")).to_have_text("Sandboxes")
        shot(pg, "phone-sidebar-more")
        sidebar(pg, "workspaces").click()
    expect(tid("kaw-new")).to_be_visible()
    expect(tid("sidebar-more")).to_have_count(0)
    resize(pg, DESKTOP)


def open_sandbox(pg, name, server_id):
    """The workspace used last of the sandbox's first project, from its card."""
    open_screen(pg)
    row = on(pg, f"kaw-projects-{name}").locator('[data-testid^="kaw-row-"]').first
    expect(row).to_be_enabled(timeout=60000)
    row.click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(server_id)}/workspace/"), timeout=30000)


def project(pg, key):
    return pg.get_by_test_id(f"sidebar-project-row-{key}")


def group(pg, by):
    """How the sidebar's list is grouped."""
    on(pg, "sidebar-display-preferences-menu").click()
    pg.get_by_test_id("sidebar-display-grouping").click()
    pg.get_by_test_id(f"sidebar-grouping-{by}").click()
    pg.keyboard.press("Escape")


def sidebar_and_tabs(pg):
    """What Paseo itself shows of the two sandboxes."""
    open_sandbox(pg, "shop", shop_id)
    if PATCHED:
        # The hint about worktree scripts comes once the Git project's settings are read.
        expect(on(pg, "workspace-new-tab-button")).to_be_visible()
        pg.wait_for_timeout(5000)
        expect(pg.locator('[data-testid^="worktree-setup-callout-"]')).to_have_count(0)
    open_sandbox(pg, "notes", notes_id)
    # One project each, named after the repository or the sandbox; none called "workspace".
    expect(project(pg, "remote:github.com/someone/online-shop")).to_be_visible()
    expect(project(pg, f"host:{notes_id}:/workspace/notes")).to_be_visible()
    expect(project(pg, f"host:{notes_id}:/workspace")).to_have_count(0)
    expect(on(pg, "workspace-new-tab-button")).to_be_visible()
    if PATCHED:
        # Each sandbox holds one project, so no row names it.
        expect(pg.locator(f'[data-testid^="sidebar-workspace-row-{notes_id}:"]').first).to_be_visible()
        expect(pg.locator(f'[data-testid^="sidebar-workspace-row-{shop_id}:"]').first).to_be_visible()
        expect(pg.locator('[data-testid^="host-badge-"]').locator("visible=true")).to_have_count(0)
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

    # Grouped by project our build has no '+' at the top; grouped otherwise it is Paseo's.
    if PATCHED:
        group(pg, "status")
    on(pg, "sidebar-global-new-workspace").click()
    if PATCHED:
        # A project says its sandbox, so there is none to choose, and every project is offered.
        trigger = on(pg, "new-workspace-project-picker-trigger")
        expect(trigger).to_be_visible()
        expect(on(pg, "host-picker-trigger")).to_have_count(0)
        for name in ("online-shop", "notes"):
            trigger.click()
            pick(pg, name)
            expect(trigger).to_contain_text(name)
            expect(on(pg, "host-picker-trigger")).to_have_count(0)
        shot(pg, "new-workspace-one-sandbox")
        group(pg, "project")
    else:
        on(pg, "host-picker-trigger").click()
        for server_id in (notes_id, shop_id, home_id):
            expect(pg.get_by_test_id(f"new-workspace-host-picker-option-{server_id}")).to_be_visible()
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


def sign_in(pg, button):
    """Up to the link: the dialog, and nothing else."""
    tid = lambda t: on(pg, t)
    at = pg.url
    button.click()
    expect(tid("kaw-confirm")).to_have_count(0)
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    assert pg.url == at, f"went to {pg.url}"


def opens(pg, url):
    """What the dialog's button opens."""
    pg.evaluate("window.kawOpened = []; window.open = (u) => { window.kawOpened.push(u); return null; }; 0")
    on(pg, "kaw-signin-open").click()
    pg.wait_for_function("() => window.kawOpened.length")
    opened = pg.evaluate("window.kawOpened")
    assert opened == [url], opened


def sign_in_tabs(pg):
    return pg.locator('[data-testid^="workspace-tab-terminal_"]').locator("visible=true").filter(has_text=re.compile("sign.in", re.I))


def add_project(pg):
    pg.locator('[data-testid="sidebar-add-project"]:visible, [data-testid="sidebar-empty-add-project"]:visible').first.click()


def rows(pg):
    return pg.locator('[data-testid^="sidebar-project-row-"]')


def sidebar_id(item):
    return f"plugin-sidebar-{'footer-' if item == 'workspaces' else ''}kube-agent-workspaces-{item}"


def sidebar(pg, item):
    """A row of ours in Paseo's sidebar."""
    return on(pg, sidebar_id(item))


def setting_up(pg):
    """The sidebar's rows of projects being set up."""
    return pg.locator('[data-testid^="plugin-sidebar-kube-agent-workspaces-setting-up"]').locator("visible=true")


def project_page(pg, status):
    """The new project's own page."""
    pg.wait_for_url(re.compile(r"/plugin/kube-agent-workspaces/surface/project\?param\.id="))
    expect(on(pg, "add-project-flow")).to_have_count(0)
    expect(on(pg, "kaw-project-status")).to_have_text(status)


def sheet(pg):
    """Paseo's Add project sheet, ours where the plugin runs."""
    flow = on(pg, "add-project-flow")
    expect(flow).to_be_visible()
    expect(on(pg, "add-project-flow-title")).to_have_text("New project")
    return flow


def close_sheet(pg):
    pg.keyboard.press("Escape")
    expect(on(pg, "add-project-flow")).to_have_count(0)


def sidebar_new_project(pg):
    """The sidebar's first row opens the sheet, and Paseo's Hosts menu at the bottom is the
    sandboxes': there is no second icon."""
    item = sidebar(pg, "new-project")
    expect(item).to_have_attribute("aria-label", "New project")
    assert item.bounding_box()["y"] < 200
    expect(sidebar(pg, "workspaces")).to_have_count(0)
    menu = on(pg, "sidebar-hosts-trigger")
    expect(menu).to_have_attribute("aria-label", "Sandboxes")
    pg.mouse.move(600, 400)  # it may rest on the icon
    menu.hover()
    expect(pg.get_by_test_id("sidebar-hosts-trigger-tooltip")).to_have_text("Sandboxes")
    shot(pg, "sidebar-icon")
    pg.mouse.move(600, 400)
    expect(setting_up(pg)).to_have_count(0)
    item.click()
    sheet(pg)
    close_sheet(pg)


def new_project(pg):
    """Paseo's ways to add a project open our sheet; without a sandbox its ways to start work
    lead to the Sandboxes screen."""
    tid = lambda t: on(pg, t)
    # Where a new browser lands.
    expect(tid("kaw-new")).to_be_visible()
    shot(pg, "landed")
    # Twice: the sheet is opened anew each time.
    for _ in range(2):
        add_project(pg)
        sheet(pg)
        close_sheet(pg)
    # Without a project there is no '+' that could be taken for one that adds a project.
    if PATCHED:
        expect(pg.get_by_test_id("sidebar-global-new-workspace")).to_have_count(0)
    else:
        on(pg, "sidebar-global-new-workspace").click()
        pg.wait_for_url(re.compile("/plugin/"))
    expect(tid("kaw-new")).to_be_visible()
    expect(on(pg, "host-picker-trigger")).to_have_count(0)


def browser_confirmation(pg, choose, accept=False):
    """The browser's own box, which Paseo without our plugin asks with. choose() brings it up;
    what it says is returned."""
    asked = []

    def answer(dialog):
        asked.append(dialog.message)
        dialog.accept() if accept else dialog.dismiss()

    pg.once("dialog", answer)
    choose()
    end = time.time() + 20
    while not asked and time.time() < end:
        pg.wait_for_timeout(200)
    assert asked, "nothing asked"
    return asked[0]


def ask_to_remove(pg, key):
    """Brings up the app's own dialog for removing a project, and returns what it says."""
    project(pg, key).click(button="right")
    pg.get_by_test_id(f"sidebar-project-menu-remove-{key}").click()
    message = on(pg, "confirm-dialog-message")
    expect(message).to_be_visible()
    return message.inner_text()


def remove_project(pg):
    """Removal stays Paseo's; in a sandbox it says that the chats don't come back."""
    key = "remote:github.com/someone/online-shop"
    native = []
    pg.on("dialog", lambda d: native.append(d.message))
    assert "Adding the project again doesn't bring its chats back." in ask_to_remove(pg, key)
    for button in ("confirm-dialog-cancel", "confirm-dialog-confirm"):
        button_shape(pg, button)
    on(pg, "confirm-dialog-cancel").click()
    expect(on(pg, "confirm-dialog-message")).to_have_count(0)
    expect(project(pg, key)).to_be_visible()
    assert not native, f"the browser's own box: {native}"


def accounts(pg, api):
    """The card signs in to nothing: Claude and Codex do at the model selector, Git accounts in the settings."""
    tid = lambda t: on(pg, t)
    open_screen(pg)
    expect(pg.locator('[data-testid^="kaw-signin-claude"], [data-testid^="kaw-signin-codex"]')).to_have_count(0)
    # The rare actions don't show until asked for.
    expect(tid("kaw-delete-notes").locator("visible=true")).to_have_count(0)
    shot(pg, "cards")
    resize(pg, PHONE)
    shot(pg, "phone-cards")
    tid("kaw-more-notes").click()
    expect(tid("kaw-delete-notes")).to_be_visible()
    expect(tid("kaw-signin-github-notes")).to_have_count(0)
    shot(pg, "phone-cards-more")
    tid("kaw-more-notes").click()
    resize(pg, DESKTOP)


def new_chat(pg):
    """A new agent in the sandbox in front, before its first message."""
    on(pg, "workspace-new-tab-button").click()
    pg.get_by_test_id("workspace-new-tab-menu-agent").click()


def choose_model(pg, provider):
    """Picks the first model of the provider in the model selector."""
    on(pg, "combined-model-selector").click()
    pg.get_by_test_id(f"model-selector-provider-{provider}").or_(pg.get_by_text(PROVIDERS[provider], exact=True)).first.click()
    pg.locator(f'[data-testid^="model-row-{provider}-"], [data-testid^="model-selector-row-{provider}"]').first.click()


PROVIDERS = {"claude": "Claude", "codex": "Codex"}

# How the selector opens, and which of Paseo's labels are cut or missing.
FORMS = {"dropdown": "model-picker", "sheet": "agent-controls-model-sheet", "models": "model-selector-sheet"}
LABELS = """() => {
  const visible = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && e.getBoundingClientRect().width > 0;
  const shown = (id) => [...document.querySelectorAll(`[data-testid="${id}"]`)].find(visible);
  const texts = (id) => [...shown(id).querySelectorAll('*')].filter((e) => !e.children.length && e.textContent.trim() && visible(e));
  const name = texts('combined-model-selector').find((e) => e.dataset.testid !== 'combined-model-selector-account');
  return { thinking: texts('agent-controls-toolbar').some((e) => e.textContent === 'High'), name: name.scrollWidth <= name.clientWidth };
}"""


def as_original(pg, choose, accounts=False):
    """At every width the selector opens as in the original, the sandbox's own web app, and shows
    at least the labels that one shows. choose(page) picks the model chosen in pg."""
    original = pg.context.new_page()
    original.goto("http://notes:6767/")
    skip = original.get_by_text("Skip setup").first
    row = original.locator('[data-testid^="sidebar-workspace-row-"]').first
    expect(skip.or_(row).first).to_be_visible(timeout=60000)
    original.wait_for_timeout(5000)
    if skip.is_visible():
        skip.click()
    row.click()
    new_chat(original)
    choose(original)

    def look(page, width):
        page.set_viewport_size({"width": width, "height": 850})
        page.wait_for_timeout(1000)
        labels = page.evaluate(LABELS)
        on(page, "combined-model-selector").click()
        expect(page.locator(", ".join(f'[data-testid="{i}"]' for i in FORMS.values())).first).to_be_visible()
        if accounts and page is pg and page.get_by_test_id(FORMS["models"]).count():
            # Our names in the list by account that Paseo has there.
            expect(page.get_by_test_id("model-accounts").get_by_text("Work", exact=True)).to_be_visible()
            expect(page.get_by_test_id("model-accounts").get_by_text("Default", exact=True)).to_have_count(0)
            expect(page.get_by_test_id("model-account-add")).to_have_count(0)
            shot(page, "narrow-models")
        form = next(f for f, i in FORMS.items() if page.get_by_test_id(i).count())
        while page.get_by_test_id(FORMS[form]).count():
            page.keyboard.press("Escape")
            page.wait_for_timeout(600)
        return form, labels

    seen = {}
    for width in (1300, 980, 900, 860, 840, 820, 810, 800, 700, 600, 560, 490, 390, 320):
        (theirs, had), (ours, has) = look(original, width), look(pg, width)
        seen[width] = theirs
        assert ours == theirs, f"{width} px: {ours}, the original has {theirs}"
        for label in had:
            assert has[label] or not had[label], f"{width} px: the original shows {label}, ours doesn't"
    assert {"dropdown", "sheet"} <= set(seen.values()), seen
    print("the selector's form:", seen)
    original.close()
    resize(pg, DESKTOP)


def composer(pg, api):
    """Signing in to a model provider, next to the model selector of a sandbox's new chat."""
    tid = lambda t: on(pg, t)
    button = tid("kaw-composer-signin-claude")
    chatgpt = tid("kaw-composer-signin-codex")
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    chat = pg.url
    # No model chosen yet: both accounts are offered.
    expect(button).to_have_text("Claude account", timeout=60000)
    expect(chatgpt).to_have_text("ChatGPT account")
    # As quiet as Paseo's own controls beside it.
    pg.mouse.move(0, 0)
    look = button.evaluate("e => { const s = getComputedStyle(e); return [e.getBoundingClientRect().height, s.borderTopWidth, s.backgroundColor] }")
    assert look == [28, "0px", "rgba(0, 0, 0, 0)"], look
    shot(pg, "composer-no-model")
    # Codex, while no model is chosen: a code to enter on OpenAI's page. (The stand-in has no
    # app-server, so its models can't be picked.)
    sign_in(pg, chatgpt)
    expect(tid("kaw-device-code")).to_have_text("ABCD-12345")
    opens(pg, "https://auth.openai.com/codex/device")
    shot(pg, "signin-codex")
    touch("notes", "approve")
    expect(tid("kaw-signin-status")).to_have_text("You are signed in to Codex in notes.", timeout=30000)
    shot(pg, "signin-codex-done")
    tid("kaw-signin-done").click()

    # Output that says nothing: the terminal is there to look at.
    touch("notes", "broken")
    pg.wait_for_timeout(3000)
    chatgpt.click()
    expect(tid("kaw-signin-terminal")).to_be_visible(timeout=45000)
    shot(pg, "signin-unreadable")
    with pg.expect_event("load", timeout=30000):
        tid("kaw-signin-terminal").click()
    pg.wait_for_url(re.compile(f"/h/{re.escape(notes_id)}/workspace/"), timeout=30000)
    on_screen(pg, "Something else entirely.")
    shot(pg, "signin-terminal-fallback")

    # Loading the terminal's page left the chat.
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    chat = pg.url
    choose_model(pg, "claude")
    expect(chatgpt).to_have_count(0)
    expect(button).to_have_attribute("aria-label", "Sign in to Claude")
    shot(pg, "composer")
    if PATCHED:
        as_original(pg, lambda page: choose_model(page, "claude"))

    # Cancel ends the sign-in: the next one starts over.
    sign_in(pg, button)
    expect(tid("kaw-signin-open")).to_be_visible()
    opens(pg, "https://claude.ai/oauth/authorize?test=1")
    tid("kaw-cancel").click()
    expect(tid("kaw-signin-open")).to_have_count(0)
    pg.wait_for_timeout(2000)
    # It starts at once, and says below where the login goes.
    button.click()
    expect(tid("kaw-confirm")).to_have_count(0)
    expect(pg.get_by_text("Your Claude login is stored in notes, and agents in it could read it.")).to_be_visible()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    shot(pg, "signin-intro")
    tid("kaw-cancel").click()

    # Closing it leaves the sign-in running: it is taken up again, also after a reload.
    sign_in(pg, button)
    code = tid("kaw-signin-code")
    expect(code).to_be_focused()
    shot(pg, "signin-claude")
    pg.keyboard.press("Escape")
    expect(code).to_have_count(0)
    button.click()
    expect(code).to_be_visible(timeout=30000)
    pg.reload()
    button.click(timeout=60000)
    expect(code).to_be_visible(timeout=30000)
    # Enter sends it.
    code.fill("not a code")
    code.press("Enter")
    expect(tid("kaw-signin-status")).to_contain_text("doesn't look like the whole code")
    code.fill("half")
    tid("kaw-signin-send").click()
    expect(tid("kaw-signin-status")).to_contain_text("doesn't look like the whole code", timeout=10000)
    shot(pg, "signin-claude-incomplete")
    code.fill("wrong#code")
    tid("kaw-signin-send").click()
    expect(tid("kaw-signin-status")).to_contain_text("That didn't work", timeout=30000)
    shot(pg, "signin-claude-wrong")
    # The ended sign-in still says how it ended when opened again.
    pg.keyboard.press("Escape")
    button.click()
    expect(tid("kaw-signin-status")).to_contain_text("That didn't work", timeout=30000)
    tid("kaw-signin-retry").click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    code.fill("good#code")
    code.press("Enter")
    expect(tid("kaw-signin-status")).to_have_text("You are signed in to Claude in notes.", timeout=30000)
    shot(pg, "signin-claude-done")
    tid("kaw-signin-done").click()
    expect(tid("kaw-signin-done")).to_have_count(0)
    # Still in the chat.
    assert pg.url == chat, f"went from {chat} to {pg.url}"
    # The one tab there is was asked for above, with "Show the terminal instead".
    expect(sign_in_tabs(pg).filter(has_text="Claude")).to_have_count(0)
    expect(button).to_be_visible()

    # Signed in from before, a wrong code is still a failure.
    sign_in(pg, button)
    code.fill("wrong#code")
    tid("kaw-signin-send").click()
    expect(tid("kaw-signin-status")).to_contain_text("That didn't work", timeout=30000)
    tid("kaw-cancel").click()

    # On a phone the button is in the model selector's sheet.
    resize(pg, PHONE)
    on(pg, "combined-model-selector").click()
    expect(button).to_be_visible()
    # A row as wide as the sheet, like the others.
    box = button.bounding_box()
    assert box["height"] >= 40 and box["width"] > 300, box
    reveal(pg, button)
    shot(pg, "phone-composer")
    button.click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    shot(pg, "phone-signin-intro")
    reveal(pg, tid("kaw-cancel"))
    tid("kaw-cancel").click()
    expect(tid("kaw-signin-open")).to_have_count(0)
    done = pg.get_by_test_id("agent-settings-done")
    expect(done).to_have_text("Done")
    card = on(pg, "mode-control").bounding_box()
    assert abs(done.bounding_box()["width"] - card["width"]) <= 2, (done.bounding_box(), card)
    shot(pg, "phone-agent-settings")
    done.click()
    expect(button).to_have_count(0)
    resize(pg, DESKTOP)



def github(pg, api):
    """A sandbox from before with a private repository: not cloned at its start. The page says
    what to do, and Access has the account for it."""
    tid = lambda t: on(pg, t)
    repository = "https://github.com/someone/private-app.git"
    api.missing = "vault"
    api.reply("POST", "workspaces", {"name": "vault", "repository": {"url": repository}})
    wanted("notes", "shop", "vault")
    api.accounts, api.git = [], []
    octo = api.git_account("github", "https://github.com", "octo")
    open_screen(pg)
    expect(tid("kaw-missing-vault")).to_contain_text("choose an account under Access and restart the sandbox", timeout=60000)
    shot(pg, "not-cloned")
    resize(pg, PHONE)
    shot(pg, "phone-not-cloned")
    resize(pg, DESKTOP)

    act(pg, "access", "vault")
    tid("kaw-git-account-on-github.com").get_by_text("None").click()
    pg.get_by_text("octo", exact=True).click()
    shot(pg, "access-git-account")
    tid("kaw-confirm").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    assert api.sent("PATCH")[-1] == ("workspaces/vault", {"gitAccounts": [octo["id"]]}), api.sent("PATCH")

    del api.workspaces["vault"]
    wanted("notes", "shop")
    api.missing, api.accounts, api.git = None, None, None
    # What the rest of the test deletes and restores had a repository.
    api.workspaces["notes"]["repository"] = {"url": repository}


def restore(pg, api):
    tid = lambda t: on(pg, t)
    field = lambda name: tid(name).locator("input")
    # A kept disk's name can't be used for a new sandbox.
    tid("kaw-new").click()
    field("kaw-name").fill("notes")
    expect(tid("kaw-kept-name")).to_have_text(
        'The disk of a deleted sandbox "notes" is kept. Choose another name, or restore it on the Sandboxes page.')
    expect(tid("kaw-confirm")).to_be_disabled()
    shot(pg, "kept-name")
    resize(pg, PHONE)
    shot(pg, "phone-kept-name")
    resize(pg, DESKTOP)
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)

    tid("kaw-kept-restore-notes").click()
    expect(tid("kaw-restore-until")).to_have_text(deleted_in(14)[1] + " unless restored before.")
    expect(pg.get_by_text("The sandbox comes back with its files, projects, chats and sign-ins.")).to_be_visible()
    expect(pg.get_by_text("Repository: github.com/someone/private-app").first).to_be_visible()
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
    wanted("notes")
    expect(tid("kaw-projects-notes").locator('[data-testid^="kaw-row-"]').first).to_be_visible(timeout=60000)
    # Where disks are kept for ever, the dialog says nothing of days.
    for days, text in (
            (None, 'are kept, and you can restore it under "Deleted sandboxes". Until you delete them there,'),
            (14, 'are kept for 14 days, and you can restore it under "Deleted sandboxes". Then they are deleted for good.')):
        api.kept_days = days
        pg.reload()
        open_screen(pg)
        act(pg, "delete", "notes")
        expect(tid("kaw-delete-kept")).to_contain_text(text)
        if days:
            shot(pg, "delete-sandbox")
            resize(pg, PHONE)
            shot(pg, "phone-delete-sandbox")
            resize(pg, DESKTOP)
        else:
            tid("kaw-cancel").click()
            expect(tid("kaw-confirm")).to_have_count(0)
    tid("kaw-confirm").click()
    # Still listed for a while, but not as a sandbox to work with.
    expect(tid("kaw-state-notes")).to_have_text("Deleting…")
    expect(tid("kaw-add-notes")).to_have_count(0)
    shot(pg, "deleting")
    expect(tid("kaw-workspace-notes")).to_have_count(0, timeout=30000)
    expect(tid("kaw-kept-notes")).to_be_visible()


def kept_disks(pg, api):
    tid = lambda t: on(pg, t)
    expect(tid("kaw-kept-notes")).to_be_visible()
    expect(tid("kaw-kept-notes")).to_contain_text("github.com/someone/private-app · 30 GB")
    # The day it goes, in the browser's own zone; from three days before in the warning colour.
    until = tid("kaw-kept-until-notes")
    color = lambda: until.evaluate("e => getComputedStyle(e).color")
    at, text = deleted_in(14)
    expect(until).to_have_text(text)
    calm = color()
    shot(pg, "kept")
    api.disks["notes"]["deletesAt"], text = deleted_in(1)
    expect(until).to_have_text(text, timeout=40000)
    assert color() != calm, color()
    shot(pg, "kept-soon")
    resize(pg, PHONE)
    shot(pg, "phone-kept-soon")
    resize(pg, DESKTOP)
    # Kept for ever: no day.
    del api.disks["notes"]["deletesAt"]
    expect(until).to_have_count(0, timeout=40000)
    api.disks["notes"]["deletesAt"] = at
    expect(until).to_be_visible(timeout=40000)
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
    # Before there is a project: only what to do first.
    expect(tid("kaw-empty")).to_contain_text("Start your first project")
    expect(tid("kaw-empty")).to_contain_text("Agents work on it in their own safe machine.")
    expect(tid("kaw-about")).to_have_count(0)
    expect(tid("kaw-month")).to_have_count(0)
    shot(pg, "empty")
    if PATCHED:
        button_shape(pg, "kaw-new")
        sidebar_new_project(pg)

    tid("kaw-new").click()
    # Named already, and a click beside the dialog loses nothing.
    expect(field("kaw-name")).to_have_value("sandbox")
    field("kaw-name").fill("notes")
    pg.mouse.click(10, 400)
    expect(tid("kaw-confirm")).to_have_count(0)
    tid("kaw-new").click()
    expect(field("kaw-name")).to_have_value("notes")
    tid("kaw-profile").get_by_text("default").click()
    pg.get_by_text("large", exact=True).click()
    field("kaw-storage").fill("20")
    tid("kaw-grant-deepseek").get_by_role("switch").click()
    # The buttons show without scrolling.
    expect(tid("kaw-confirm")).to_be_in_viewport(ratio=1)
    expect(tid("kaw-cancel")).to_be_in_viewport(ratio=1)
    shot(pg, "new-sandbox")
    # Enter creates; a sandbox is no project.
    field("kaw-name").press("Enter")
    expect(tid("kaw-confirm")).to_have_count(0)
    expect(tid("kaw-state-notes")).to_have_text("Starting…")
    expect(tid("kaw-message-notes")).to_be_visible()
    expect(setting_up(pg)).to_have_count(0)
    assert api.sent("POST") == [("workspaces", {"name": "notes", "profile": "large", "storage": "20Gi", "grants": ["deepseek"]})], api.sent("POST")
    shot(pg, "starting")
    wanted("notes")
    expect(tid("kaw-state-notes")).to_have_text("Running", timeout=30000)
    expect(tid("kaw-details-notes")).to_have_text("Model costs: $0.42 of $5.00 · Disk: 20 GB")
    expect(tid("kaw-message-notes")).to_have_count(0)
    expect(tid("kaw-projects-notes").locator('[data-testid^="kaw-row-"]')).to_have_count(1, timeout=60000)
    shot(pg, "running")
    expect(tid("kaw-about")).to_have_text(ABOUT)
    expect(tid("kaw-month")).to_have_text("Model costs this month: $3.50 of $20.00")
    # What the sandbox says shows while it runs too.
    oom = "The sandbox ran out of memory and restarted on 24 Dec at 21:14 UTC."
    api.workspaces["notes"]["message"] = oom
    expect(tid("kaw-message-notes")).to_have_text(oom, timeout=40000)
    api.workspaces["notes"]["message"] = ""

    tid("kaw-new").click()
    field("kaw-name").fill("notes")
    expect(tid("kaw-kept-name")).to_have_text("You already have a sandbox named notes.")
    expect(tid("kaw-confirm")).to_be_disabled()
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
    shot(pg, "phone-new-sandbox-opened")
    field("kaw-name").fill("second")
    # The button shows without scrolling, and the rest of the sheet can be reached.
    expect(tid("kaw-confirm")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-new-sandbox")
    reveal(pg, tid("kaw-storage"))
    expect(tid("kaw-confirm")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-new-sandbox-bottom")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    act(pg, "delete", "notes")
    expect(pg.get_by_text('no new sandbox can be named "notes"')).to_be_visible()
    shot(pg, "phone-delete")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    resize(pg, DESKTOP)

    # A sandbox from before, with a repository that was cloned.
    api.reply("POST", "workspaces", {"name": "shop", "repository": {"url": REPOSITORY}})
    wanted("notes", "shop")
    open_screen(pg)
    expect(tid("kaw-state-shop")).to_have_text("Running", timeout=40000)
    expect(tid("kaw-projects-shop").locator('[data-testid^="kaw-row-"]')).to_have_count(1, timeout=60000)
    expect(tid("kaw-missing-shop")).to_have_count(0)
    shot(pg, "page")
    # Open goes to the sandbox's host, which the home server connects to.
    sidebar_and_tabs(pg)
    if PATCHED:
        remove_project(pg)
    accounts(pg, api)
    if PATCHED:  # stock Paseo shows no item of ours in a sandbox's composer
        composer(pg, api)
    github(pg, api)

    # Back leads to the page of a sandbox deleted just now: it says so and has a way out.
    open_sandbox(pg, "shop", shop_id)
    open_screen(pg)
    if PATCHED:
        del api.workspaces["shop"]
        wanted("notes")
        pg.go_back()
        expect(tid("gone-host")).to_be_visible(timeout=90000)
        shot(pg, "gone")
        tid("gone-host-leave").click()
        expect(tid("kaw-new")).to_be_visible()
        expect(tid("gone-host")).to_have_count(0)

    # Away from the screen, and with the tab hidden, nothing is asked.
    open_sandbox(pg, "notes", notes_id)
    open_screen(pg)
    pg.go_back()
    # A sandbox that is there keeps its page.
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

    api.workspaces.pop("shop", None)
    act(pg, "delete", "notes")
    expect(tid("kaw-delete-projects")).to_contain_text("These projects go with it:")
    shot(pg, "delete")
    tid("kaw-confirm").click()
    expect(tid("kaw-empty")).to_be_visible()
    assert api.sent("DELETE") == [("workspaces/notes", None)], api.sent("DELETE")
    if PATCHED:  # its project goes at once, while the home server still lists the sandbox
        expect(project(pg, f"host:{notes_id}:/workspace/notes")).to_have_count(0, timeout=15000)
        # And the user stays where they are.
        pg.wait_for_timeout(2000)
        expect(tid("kaw-empty")).to_be_visible()
    # The host sync takes their hosts away. Our build drops them and their projects with them;
    # stock Paseo keeps them in the browser.
    wanted()
    if PATCHED:
        expect(rows(pg)).to_have_count(0, timeout=90000)
        shot(pg, "deleted")
        pg.reload()
        open_screen(pg)
        pg.wait_for_timeout(5000)
        expect(rows(pg)).to_have_count(0)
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
    # It runs on the host of "notes", which stays hidden since its deletion; a real one gets its own.
    pg.evaluate("localStorage.removeItem('kaw-hidden-hosts')")
    start(pg)
    open_screen(pg)
    expect(tid("kaw-workspace-plain")).to_be_visible()
    expect(pg.get_by_text("Model costs")).to_have_count(0)
    # During an update the gateway may not know kept disks yet: the sandboxes still show.
    assert any(r[1] == "disks" for r in api.requests[-6:])
    expect(tid("kaw-error")).to_have_count(0)
    expect(tid("kaw-kept")).to_have_count(0)
    shot(pg, "no-cost")

    api.signed_out = True
    act(pg, "stop", "plain")
    tid("kaw-confirm").click()
    expect(tid("kaw-dialog-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.")
    shot(pg, "signed-out")
    tid("kaw-cancel").click()
    expect(tid("kaw-error")).to_have_text("Your sign-in has ended. Reload the page to sign in again.", timeout=40000)


def account_comes_and_goes(pg, api, label, row, look):
    """An account that a running sandbox gets, and loses again: the selector shows it without a
    reload of the page. look() opens the selector where row() is."""
    pg.evaluate("window.kawSamePage = true")
    pg.keyboard.press("Escape")
    api.accounts.append(new_account("a000000000004", "claude", label, "claude-opus-5-6"))
    touch("notes", f"live={label}")
    look()
    expect(row().first).to_be_visible(timeout=10000)
    shot(pg, f"picker-live-{label.lower()}")
    pg.keyboard.press("Escape")
    pg.keyboard.press("Escape")
    api.accounts.pop()
    touch("notes", "live=")
    look()
    expect(row()).to_have_count(0, timeout=10000)
    pg.keyboard.press("Escape")
    pg.keyboard.press("Escape")
    assert pg.evaluate("window.kawSamePage"), "the page was loaded again"


def by_account(pg, api):
    """With accounts: one selector for agent, account and model, a dialog to add an account and
    the Accounts page. test/plugin-ui.sh gives "notes" a shared model and the account "Work"."""
    tid = lambda t: on(pg, t)
    field = lambda name: tid(name).locator("input")
    api.accounts = [new_account("a000000000001", "claude", "Work", "claude-opus-5-6", "claude-haiku-5-5", cost={"spend": "9.21"}),
                    new_account("a000000000002", "deepseek", "DeepSeek", "deepseek-chat", cost={"spend": "1.1"}, harnesses=["opencode"])]
    api.reply("POST", "workspaces", {"name": "notes"})
    wanted("notes")
    start(pg)
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    selector = tid("combined-model-selector")
    selector.click()
    # The rail has agents only.
    expect(pg.get_by_test_id("model-provider-claude")).to_be_visible(timeout=60000)
    expect(pg.locator('[data-testid^="model-provider-kaw-"]')).to_have_count(0)
    pg.get_by_test_id("model-provider-claude").click()
    for chip in ("a000000000001", "shared", "own", "add"):
        expect(tid(f"model-account-{chip}")).to_be_visible()
    # The accounts, the administrator's models, and the sign-in made inside the sandbox.
    expect(tid("model-account-shared")).to_have_text("Provided: DeepSeek")
    expect(tid("model-account-own")).to_have_text("This sandbox")
    shot(pg, "picker-this-sandbox")
    # The separate account control is gone.
    expect(pg.locator('[data-testid^="kaw-composer-signin-"]')).to_have_count(0)
    # "Manage accounts", from a sandbox's chat.
    tid("model-accounts-manage").click()
    pg.wait_for_url(ACCOUNTS)
    expect(tid("kaw-accounts-screen")).to_be_visible()
    expect(tid("kaw-account-a000000000001")).to_be_visible()
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    selector.click()
    pg.get_by_test_id("model-provider-claude").click()
    tid("model-account-shared").click()
    expect(pg.get_by_test_id("model-row-kaw-claude-deepseek-chat-deepseek-chat")).to_be_visible()
    shot(pg, "picker-shared")
    tid("model-account-a000000000001").click()
    pg.get_by_test_id("model-row-kaw-claude-a000000000001-claude-opus-5-6").click()
    expect(selector).to_contain_text("Work")
    shot(pg, "pill")
    def work(page):
        page.locator('[data-testid="combined-model-selector"]:visible').click()
        page.get_by_test_id("model-provider-kaw-claude-a000000000001").click(timeout=60000)
        page.get_by_test_id("model-row-kaw-claude-a000000000001-claude-opus-5-6").click()
    as_original(pg, work, accounts=True)
    # The keyboard reaches the accounts above the first model.
    selector.click()
    expect(tid("model-account-a000000000001")).to_be_visible()
    pg.keyboard.press("ArrowUp")
    pg.keyboard.press("ArrowUp")
    pg.keyboard.press("ArrowRight")
    expect(pg.get_by_test_id("model-row-kaw-claude-deepseek-chat-deepseek-chat")).to_be_visible()
    shot(pg, "picker-keyboard")
    pg.get_by_test_id("model-search-input").fill("opus")
    expect(pg.get_by_text("Claude · Work").first).to_be_visible()
    shot(pg, "picker-search")
    pg.get_by_test_id("model-search-input").fill("")

    tid("model-account-add").click()
    expect(tid("kaw-key")).to_contain_text("claude setup-token")
    expect(field("kaw-account-name")).to_have_value("Claude")
    token = tid("kaw-key").locator("input")
    assert token.get_attribute("type") == "password"
    expect(tid("kaw-confirm")).to_be_disabled()
    token.fill("bad-made-up-token")
    tid("kaw-test").click()
    expect(tid("kaw-tested")).to_have_text("The key was refused.")
    shot(pg, "add-account-refused")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)
    selector.click()
    tid("model-account-add").click()
    # Nothing is left of what was pasted.
    expect(token).to_have_value("")
    shot(pg, "add-account")
    resize(pg, PHONE)
    shot(pg, "phone-add-account")
    resize(pg, DESKTOP)
    token.fill("sk-ant-oat-made-up-token")
    tid("kaw-confirm").click()
    expect(tid("kaw-added")).to_have_text("Claude was added.")
    expect(tid("kaw-restart")).to_be_visible(timeout=30000)
    expect(tid("kaw-restart-status")).to_have_text("notes gets it after a restart. Agents running in it are interrupted.")
    shot(pg, "add-account-restart")
    tid("kaw-restart").click()
    expect(tid("kaw-restart-status")).to_contain_text("notes…")
    shot(pg, "restarting")
    expect(tid("kaw-restart-status")).to_have_text("notes is back and has the account.", timeout=180000)
    assert api.sent("PATCH") == [("workspaces/notes", {"powerState": "Off"}), ("workspaces/notes", {"powerState": "On"})], api.sent("PATCH")
    tid("kaw-added-done").click()
    # The new one can be chosen, without a reload.
    selector.click()
    expect(tid("model-account-a000000000003")).to_be_visible(timeout=60000)
    shot(pg, "picker-after-restart")
    account_comes_and_goes(pg, api, "Travel", lambda: tid("model-account-a000000000004"), selector.click)

    # A chat with messages: switching says what it costs.
    pg.keyboard.press("Escape")
    message = pg.get_by_role("textbox", name=re.compile("message", re.I)).locator("visible=true").first
    message.fill("hello")
    message.press("Enter")
    pg.wait_for_timeout(5000)
    selector.click()
    tid("model-account-a000000000003").click()
    pg.keyboard.press("Escape")
    expect(pg.get_by_test_id("staged-provider-switch-banner")).to_contain_text("It gets only part of this chat's history.")
    shot(pg, "switch-warning")
    resize(pg, PHONE)
    shot(pg, "phone-switch-warning")

    # A phone: rows of "Agent settings".
    selector.click()
    for row in ("agent", "account", "model"):
        expect(tid(f"agent-controls-{row}")).to_be_visible()
    shot(pg, "phone-agent-settings-accounts")
    tid("agent-controls-account").click()
    expect(pg.get_by_text("+ Add account")).to_be_visible()
    shot(pg, "phone-account-page")
    pg.keyboard.press("Escape")
    pg.keyboard.press("Escape")

    def account_page():
        selector.click()
        tid("agent-controls-account").click()

    account_comes_and_goes(pg, api, "Holiday", lambda: pg.get_by_text("Holiday", exact=True).locator("visible=true"), account_page)
    account_page()
    pick(pg, "Provided: DeepSeek")
    expect(tid("agent-controls-account")).to_contain_text("Provided: DeepSeek")
    tid("agent-controls-model").click()
    shot(pg, "phone-model-page")
    pg.keyboard.press("Escape")
    pg.keyboard.press("Escape")
    expect(tid("agent-controls-account")).to_have_count(0)
    resize(pg, DESKTOP)

    api.accounts[2].update(phase="Failed", message="The vendor refused the key.")
    api.restart_needed = ["notes"]
    open_accounts(pg)
    expect(tid("kaw-account-a000000000001")).to_be_visible()
    expect(tid("kaw-cost-a000000000001")).to_have_text("Used so far: worth about $9.21.")
    expect(tid("kaw-cost-a000000000002")).to_have_text("Used so far: $1.10, billed by DeepSeek")
    expect(tid("kaw-restart-needed")).to_contain_text("notes gets your latest account changes after a restart.")
    shot(pg, "accounts-page")
    tid("kaw-more-a000000000001").click()
    shot(pg, "accounts-page-more")
    resize(pg, PHONE)
    shot(pg, "phone-accounts-page")
    resize(pg, DESKTOP)
    tid("kaw-rename-a000000000001").click()
    field("kaw-account-name").fill("Team")
    tid("kaw-confirm").click()
    expect(tid("kaw-account-a000000000001")).to_contain_text("Team")
    expect(tid("kaw-state-a000000000003")).to_have_text("Problem")
    tid("kaw-edit-models-a000000000002").click()
    field("kaw-another-model").fill("deepseek-next")
    shot(pg, "account-models")
    tid("kaw-confirm").click()
    expect(tid("kaw-models-a000000000002")).to_contain_text("deepseek-next")
    tid("kaw-edit-agents-a000000000002").click()
    shot(pg, "account-agents")
    pg.get_by_test_id("kaw-agent-claude").locator("visible=true").get_by_role("switch").click()
    tid("kaw-confirm").click()
    expect(tid("kaw-agents-a000000000002")).to_have_text(re.compile(r"\bClaude(,|$)"))
    expect(tid("kaw-key-a000000000001")).to_have_text(re.compile("^Replace (key|token)$"))
    tid("kaw-key-a000000000001").click()
    shot(pg, "account-key")
    tid("kaw-cancel").click()
    # A failed account says why in place of its models, and choosing it switches nothing.
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    selector.click()
    pg.get_by_test_id("model-provider-claude").click()
    before = selector.inner_text()
    tid("model-account-a000000000003").click()
    expect(pg.get_by_text("The vendor refused the key.")).to_be_visible()
    shot(pg, "picker-failed-account")
    pg.keyboard.press("Escape")
    assert selector.inner_text() == before, (before, selector.inner_text())
    open_accounts(pg)
    tid("kaw-more-a000000000001").click()
    expect(tid("kaw-delete-a000000000001")).to_have_text("Remove")
    tid("kaw-delete-a000000000001").click()
    expect(pg.get_by_text("Remove Team?")).to_be_visible()
    shot(pg, "account-delete")
    tid("kaw-confirm").click()
    expect(tid("kaw-account-a000000000001")).to_have_count(0)
    api.accounts.clear()
    pg.reload()
    open_accounts(pg)
    expect(tid("kaw-no-accounts")).to_be_visible()
    shot(pg, "accounts-empty")
    settings_menu(pg)
    account_sign_in(pg, api)
    wanted()


def account_sign_in(pg, api):
    """Signing in to a subscription with a dialog, where the installation has the service."""
    tid = lambda t: on(pg, t)
    status = tid("kaw-signin-status")
    code = tid("kaw-signin-code")
    cancelled = lambda: [b["id"] for p, b in api.sent("POST") if p == "accounts/sign-in/cancel"]
    started = lambda: [b for p, b in api.sent("POST") if p == "accounts/sign-in"]

    def send(text):
        code.fill(text)
        tid("kaw-signin-send").click()

    api.sign_in = True
    pg.reload()
    open_accounts(pg)
    tid("kaw-add-account").click()
    expect(tid("kaw-sign-in")).to_be_visible()
    expect(tid("kaw-key")).to_have_count(0)
    expect(tid("kaw-account-name").locator("input")).to_have_value("Claude")
    shot(pg, "sign-in-add")
    tid("kaw-paste").click()
    expect(tid("kaw-key")).to_contain_text("claude setup-token")
    shot(pg, "sign-in-paste-instead")
    tid("kaw-cancel").click()
    expect(tid("kaw-confirm")).to_have_count(0)

    # Cancel ends the sign-in.
    tid("kaw-add-account").click()
    tid("kaw-sign-in").click()
    expect(status).to_have_text("Getting the sign-in link…")
    shot(pg, "sign-in-starting")
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    tid("kaw-cancel").click()
    expect(tid("kaw-signin-open")).to_have_count(0)
    pg.wait_for_timeout(2000)
    assert cancelled() == ["s1"], cancelled()

    tid("kaw-add-account").click()
    tid("kaw-account-name").locator("input").fill("Home")
    tid("kaw-sign-in").click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    assert started()[-1] == {"provider": "claude", "label": "Home"}, started()
    expect(tid("kaw-signin-open")).to_have_text("Open claude.ai")
    shot(pg, "sign-in-link")
    opens(pg, SIGN_IN_LINK)
    send("wrong-code")
    expect(status).to_have_text("Checking the code…")
    shot(pg, "sign-in-checking")
    expect(status).to_have_text("That code didn't work. Open the page again and copy the new code.", timeout=30000)
    shot(pg, "sign-in-refused")
    # A page that was dropped while its user was away: the dialog comes back, to the same one.
    pg.reload()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=60000)
    shot(pg, "sign-in-after-reload")
    assert len(started()) == 2 and cancelled() == ["s1"], (started(), cancelled())
    send("good#code")
    expect(tid("kaw-added")).to_have_text("Home was added.", timeout=30000)
    shot(pg, "sign-in-done")
    tid("kaw-added-done").click()
    expect(tid("kaw-account-a000000000001")).to_contain_text("Home")
    # Nothing is left to come back.
    pg.reload()
    expect(tid("kaw-account-a000000000001")).to_be_visible(timeout=60000)
    pg.wait_for_timeout(3000)
    expect(pg.get_by_text("Sign in with Claude")).to_have_count(0)

    # A new token for an account there is.
    shot(pg, "sign-in-accounts-page")
    tid("kaw-sign-in-a000000000001").click()
    expect(pg.get_by_text("Sign in to Home")).to_be_visible()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    assert started()[-1] == {"provider": "claude", "account": "a000000000001"}, started()
    # The service forgot it, as after a restart of its own.
    api.signing = None
    expect(status).to_have_text("The sign-in was interrupted.", timeout=30000)
    shot(pg, "sign-in-interrupted")
    tid("kaw-signin-retry").click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    tid("kaw-cancel").click()
    expect(tid("kaw-signin-open")).to_have_count(0)

    # Beside a test the vendor refused.
    api.revoked = "a000000000001"
    tid("kaw-more-a000000000001").click()
    expect(tid("kaw-sign-in-refused-a000000000001")).to_have_count(0)
    tid("kaw-test-a000000000001").click()
    expect(tid("kaw-tested-a000000000001")).to_have_text("The key was refused.")
    expect(tid("kaw-sign-in-a000000000001")).to_have_count(0)  # one button for it, not two
    shot(pg, "sign-in-after-refused-test")
    tid("kaw-sign-in-refused-a000000000001").click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    send("good#code")
    expect(status).to_have_text("Home is signed in. Running sandboxes use it at once.", timeout=30000)
    shot(pg, "sign-in-again-done")
    tid("kaw-added-done").click()
    expect(status).to_have_count(0)
    # What the old token was told is gone with it.
    expect(tid("kaw-tested-a000000000001")).to_have_count(0)

    # On a phone, from a sandbox's chat: the dialog comes back there too.
    resize(pg, PHONE)
    shot(pg, "phone-sign-in-accounts-page")
    tid("kaw-add-account").click()
    expect(tid("kaw-sign-in")).to_be_visible()
    shot(pg, "phone-sign-in-add")
    reveal(pg, tid("kaw-cancel"))
    tid("kaw-cancel").click()
    resize(pg, DESKTOP)
    open_sandbox(pg, "notes", notes_id)
    new_chat(pg)
    resize(pg, PHONE)
    tid("combined-model-selector").click()
    tid("agent-controls-account").click()
    pg.get_by_text("+ Add account").click()
    reveal(pg, tid("kaw-sign-in"))
    tid("kaw-sign-in").click()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=30000)
    shot(pg, "phone-sign-in-link")
    reveal(pg, tid("kaw-signin-send"))
    shot(pg, "phone-sign-in-link-end")
    pg.reload()
    expect(tid("kaw-signin-open")).to_be_visible(timeout=60000)
    shot(pg, "phone-sign-in-after-reload")
    reveal(pg, code)
    send("wrong-code")
    expect(status).to_have_text("That code didn't work. Open the page again and copy the new code.", timeout=30000)
    shot(pg, "phone-sign-in-refused")
    send("good#code")
    expect(tid("kaw-added")).to_have_text("Claude was added.", timeout=30000)
    shot(pg, "phone-sign-in-done")
    expect(tid("kaw-restart")).to_be_visible(timeout=30000)
    reveal(pg, tid("kaw-added-done"))
    tid("kaw-added-done").click()
    api.restart_needed = []
    resize(pg, DESKTOP)
    api.accounts.clear()
    api.sign_in = False


def disabled(pg, api):
    # Without the plugin the app is Paseo's own again.
    start(pg)
    add_project(pg)
    expect(pg.get_by_test_id("add-project-flow")).to_be_visible()
    expect(pg.get_by_test_id("add-project-flow-title")).to_have_text("Add project")
    shot(pg, "plugin-disabled")
    pg.goto(HOME + "/settings/general")
    expect(on(pg, "settings-section-general")).to_be_visible(timeout=60000)
    pg.wait_for_timeout(3000)
    expect(pg.get_by_test_id("settings-section-accounts")).to_have_count(0)


def projects(pg, api):
    import plugin_ui_projects  # it uses the helpers above
    plugin_ui_projects.run(pg, api, phase == "phone")


def signins(pg, api):
    import plugin_ui_signins  # it uses the helpers above
    plugin_ui_signins.run(pg, api)


def states(pg, api):
    import plugin_ui_states  # it uses the helpers above
    plugin_ui_states.run(pg, api)


def my_setup(pg, api):
    import plugin_ui_setup  # it uses the helpers above
    plugin_ui_setup.run(pg, api)


def upgrade(pg, api):
    # A new image: the new code runs, and nothing is asked again.
    asked = start(pg)
    assert asked == [], f"asked again after an update: {asked}"
    open_screen(pg)
    expect(on(pg, "kaw-new")).to_have_text("New sandbox v2")
    shot(pg, "upgraded")


ARGS = [f"--unsafely-treat-insecure-origin-as-secure={HOME},http://notes:6767"]
with sync_playwright() as playwright:
    context = playwright.chromium.launch_persistent_context(
        "/tmp/profile", headless=True, viewport=DESKTOP, service_workers="block",
        locale="en-GB", timezone_id=ZONE, args=ARGS)
    api = Api()
    context.route("**/.kaw/api/v1/**", api.handle)
    context.add_init_script(TERMINALS)
    pg = context.pages[0] if context.pages else context.new_page()
    log = []
    pg.on("console", lambda m: log.append(f"{m.type}: {m.text}"))
    pg.on("pageerror", lambda e: log.append(f"pageerror: {e}"))
    try:
        {"first": first, "accounts": by_account, "disabled": disabled, "upgrade": upgrade, "projects": projects, "phone": projects, "signins": signins, "states": states, "setup": my_setup}[phase](pg, api)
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
