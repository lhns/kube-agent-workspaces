"""My setup (ADR 0046): the page, the switch and the messages, on a computer and a phone. Part of
test/plugin-ui.py: the helpers are its. The user API is faked as internal/gateway/setup.go answers
(docs/user-api.md), and each sandbox's helper as docs/research/setup-api.md says; the sandboxes
themselves aren't needed."""
import hashlib
import json
import re
import time
from datetime import datetime, timezone
from urllib.parse import parse_qs

import __main__ as ui
from playwright.sync_api import expect

on, shot, resize = ui.on, ui.shot, ui.resize

EXAMPLE = open("/tmp/setup-example.md").read()
PAGE = re.compile("/plugins/kube-agent-workspaces/setup$")
# What a sandbox may say: text, whatever it looks like (the gateway only cuts control characters).
HOSTILE_PATH = '<img src=x onerror="window.pwned=1">'
HOSTILE_OUTPUT = '<script>window.pwned=1</script>\n<a href="https://evil.example/x">press here</a>\nhttps://evil.example/plain'
SCRIPT = "# Programs from ~/.config/mise/config.toml\nmise install\n"


def now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()[:32]


def error(status, message, field=None):
    code = {400: "invalid", 404: "not_found", 409: "conflict", 503: "unavailable"}[status]
    return status, {"error": {"code": code, "message": message, **({"field": field} if field else {})}}


class Setup:
    """The stored setup and what each sandbox says about it."""

    def __init__(self):
        self.files, self.script, self.changed = {}, None, 0
        # Per sandbox: what its helper says besides the version.
        self.helpers = {}
        self.refuse_replace = None  # a sandbox whose next "replace" is a 409

    def helper(self, name):
        return self.helpers.setdefault(name, {"kept": [], "script": None, "full": False, "silent": False, "problem": None, "late": False, "version": ""})

    def put(self, path, **entry):
        self.files[path] = {**entry, "changedAt": now()}
        self.changed = time.time()

    def file_view(self, path):
        f = self.files[path]
        view = {"path": path, "version": digest([f.get("link"), f.get("executable", False), f.get("content")]), "changedAt": f["changedAt"]}
        if f.get("link"):
            view["link"] = f["link"]
        else:
            view["content"] = f.get("content", "")
            if f.get("executable"):
                view["executable"] = True
        return view

    def script_view(self):
        return None if self.script is None else {"content": self.script[0], "version": digest(self.script[0]), "changedAt": self.script[1]}

    def version(self):
        return digest([{p: self.file_view(p) for p in self.files}, self.script and self.script[0]])

    def size(self):
        return len(json.dumps({p: {k: v for k, v in f.items() if k != "changedAt"} for p, f in self.files.items()})) + len(self.script[0] if self.script else "")

    def view(self):
        script = self.script_view()
        return {"version": self.version(), "size": self.size(), "limit": 900000, "example": EXAMPLE,
                "files": [self.file_view(p) for p in sorted(self.files)], **({"script": script} if script else {})}

    def saved(self, **more):
        return 200, {"version": self.version(), "size": self.size(), **more}

    def put_file(self, body):
        path = body["path"].removeprefix("~/")
        first = path.split("/")[0].lower()
        if first in (".paseo", ".t3", ".kaw"):
            return error(400, f"~/{first} belongs to the platform, so it can't be part of your setup.", "path")
        if "\0" in body.get("content", ""):
            return error(400, "This file isn't text. Let the script download it instead.", "content")
        old = body.get("from", path)
        version = body.get("version")
        if not version and path in self.files:
            return error(409, f"Your setup already has ~/{path}.", "path")
        if version and (old not in self.files or self.file_view(old)["version"] != version):
            return error(409, "This file was changed in another window. Copy your text, then reload the page.")
        if old != path and path in self.files:
            return error(409, f"Your setup already has ~/{path}.", "path")
        if old != path:
            self.files.pop(old, None)
        self.put(path, **({"link": body["link"].removeprefix("~/")} if "link" in body else {"content": body["content"], "executable": body.get("executable", False)}))
        view = self.file_view(path)
        return self.saved(file={k: view[k] for k in ("path", "version", "changedAt")})

    def put_script(self, body):
        if (digest(self.script[0]) if self.script else None) != body.get("version"):
            return error(409, "The script was changed in another window. Copy your text, then reload the page.")
        self.script = (body["content"], now()) if body["content"] else None
        self.changed = time.time()
        view = self.script_view()
        return self.saved(**({"script": {k: view[k] for k in ("version", "changedAt")}} if view else {}))

    def answer(self, api, w):
        h = self.helper(w["name"])
        empty = {"answered": False, "version": "", "full": False, "kept": []}
        if h["problem"] and w.get("useSetup"):
            return {**empty, "problem": h["problem"]}
        # Off, and nothing left in it: nothing listens.
        if w["powerState"] != "On" or w["phase"] != "Running" or h["silent"] or not (w.get("useSetup") or h["kept"]):
            return empty
        # A change is there after a moment, as the kubelet brings it.
        if not h["late"] and time.time() - self.changed > 1.5:
            h["version"] = self.version()
        return {"answered": True, "version": h["version"], "full": h["full"], "kept": h["kept"],
                **({"script": h["script"]} if h["script"] else {})}

    def reply(self, api, method, path, body):
        if path == "setup":
            return 200, self.view()
        if path == "setup/file":
            return self.put_file(body)
        if path.startswith("setup/file?"):
            query = {k: v[0] for k, v in parse_qs(path.split("?", 1)[1], keep_blank_values=True).items()}
            if query["path"] in self.files:
                if self.file_view(query["path"])["version"] != query["version"]:
                    return error(409, "This file was changed in another window. Copy your text, then reload the page.")
                del self.files[query["path"]]
                self.changed = time.time()
            return self.saved()
        if path == "setup/script":
            return self.put_script(body)
        below = re.fullmatch(r"workspaces/([^/]+)/setup(/run|/replace)?", path)
        if not below:
            return None
        name, what = below.groups()
        api.view(api.workspaces[name])  # lets a start or stop finish
        w, h = api.workspaces[name], self.helper(name)
        if what == "/run":
            if w["powerState"] != "On":
                return error(409, f"{name} is stopped. It gets your setup when it starts.")
            if h["silent"]:
                return error(503, f"{name} doesn't answer right now, so nothing was changed. Try again in a moment.")
            if body["version"] != self.version():
                return error(409, "Your setup was changed in another window. Reload the page.")
            h["script"] = {"state": "running", "since": now(), "seconds": 1, "output": "mise installing\n"}
        if what == "/replace":
            kept = next((k for k in h["kept"] if k["path"] == body["path"]), None)
            if self.refuse_replace == name:
                self.refuse_replace = None
                kept["seen"] = "feed"
                return error(409, f"It changed again in {name}, so nothing was done. Look again.")
            if not kept or kept["seen"] != body["seen"]:
                return error(409, f"It changed again in {name}, so nothing was done. Look again.")
            h["kept"].remove(kept)
        return 200, self.answer(api, w)


def sandbox(api, name, **more):
    server = {"notes": ui.notes_id, "shop": ui.shop_id, "vault": ui.vault_id}[name]
    api.workspaces[name] = {"name": name, "repository": None, "profile": "default", "storage": "10Gi", "grants": [],
                            "powerState": "On", "phase": "Running", "message": "", "serverID": server,
                            "createdAt": "2026-12-23T00:00:00Z", "until": 0, "useSetup": True, **more}


def menu(pg):
    """The page from Paseo's settings menu."""
    pg.goto(ui.HOME + "/settings")
    row = on(pg, "settings-section-setup")
    expect(row).to_have_text("My setup", timeout=60000)
    row.click()
    pg.wait_for_url(PAGE)
    expect(on(pg, "kaw-setup-screen")).to_be_visible()


def sandboxes(pg):
    """The Sandboxes page by its address, which a phone keeps behind two menus."""
    pg.goto(f"{ui.HOME}/h/{ui.home_id}/plugin/kube-agent-workspaces/surface/workspaces")
    expect(on(pg, "kaw-new")).to_be_visible(timeout=60000)


def text_of(pg):
    return on(pg, "kaw-setup-content")


def narrow(pg):
    """Nothing wider than the screen."""
    assert pg.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), "the page scrolls sideways"
    wide = pg.evaluate("""() => [...document.querySelectorAll('[data-testid^="kaw-setup"] *, [data-testid^="kaw-workspace-"] *')]
        .filter((e) => e.offsetParent && e.getBoundingClientRect().right > window.innerWidth + 1).slice(0, 3).map((e) => e.outerHTML.slice(0, 150))""")
    assert not wide, wide


def no_markup(pg):
    assert pg.evaluate("window.pwned") is None
    assert pg.evaluate("""() => [...document.querySelectorAll('a[href*="evil.example"], img[onerror], [data-testid^="kaw-"] script')].length""") == 0


def old_server(pg, api):
    """A gateway from before the setup: no page and no switch, and the rest as it was."""
    ui.start(pg)
    sandbox(api, "notes")
    del api.workspaces["notes"]["useSetup"]
    sandboxes(pg)
    expect(on(pg, "kaw-workspace-notes")).to_be_visible()
    pg.wait_for_timeout(3000)
    expect(pg.get_by_test_id("kaw-use-setup-notes")).to_have_count(0)
    on(pg, "kaw-new").click()
    expect(on(pg, "kaw-name")).to_be_visible()
    expect(pg.get_by_test_id("kaw-use-setup")).to_have_count(0)
    on(pg, "kaw-cancel").click()
    pg.goto(ui.HOME + "/settings")
    expect(on(pg, "settings-section-accounts")).to_be_visible(timeout=60000)
    pg.wait_for_timeout(3000)
    expect(pg.get_by_test_id("settings-section-setup")).to_have_count(0)


def files(pg, api, device):
    setup = api.setup
    menu(pg)
    expect(on(pg, "kaw-setup-empty")).to_have_text("Nothing here yet. Your sandboxes stay as they are.")
    shot(pg, f"setup-{device}-empty")
    narrow(pg)
    on(pg, "kaw-setup-start").click()
    expect(on(pg, "kaw-setup-files")).to_contain_text("The same as ~/.claude/CLAUDE.md")
    assert sorted(setup.files) == [".agents/skills", ".claude/CLAUDE.md", ".codex/AGENTS.md", ".omp/agent/AGENTS.md"]
    assert setup.files[".claude/CLAUDE.md"]["content"] == EXAMPLE

    # Saving says where it arrived, and only where the sandbox says so.
    on(pg, "kaw-setup-row-file:.claude/CLAUDE.md").click()
    expect(on(pg, "kaw-setup-links")).to_contain_text("~/.codex/AGENTS.md")
    for attribute, value in (("spellcheck", "false"), ("autocapitalize", "none"), ("autocorrect", "off")):
        expect(text_of(pg)).to_have_attribute(attribute, value)
    assert "monospace" in text_of(pg).evaluate("e => getComputedStyle(e).fontFamily")
    expect(on(pg, "kaw-setup-save")).to_be_disabled()
    text_of(pg).fill("- Use metric units in examples.\n- Name new files in lower case.\n")
    shot(pg, f"setup-{device}-editing")
    setup.helper("shop")["late"] = True
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-saved")).to_have_text("Saved, and in notes and vault")
    expect(pg.get_by_text("It hasn't arrived in shop yet.").locator("visible=true")).to_be_visible(timeout=30000)
    setup.helper("shop")["late"] = False
    expect(on(pg, "kaw-setup-saved")).to_have_text("Saved, and in notes, shop and vault", timeout=30000)
    expect(pg.get_by_test_id("kaw-setup-ask")).to_have_count(0)  # no script yet
    narrow(pg)

    # Refused, with the gateway's sentence, before anything is sent. What was typed stays.
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-add-file").click()
    on(pg, "kaw-setup-path").fill("~/.paseo/config.json")
    text_of(pg).fill("{\n}\n")
    before = len(api.sent("PUT"))
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-refused")).to_have_text("~/.paseo belongs to the platform, so it can't be part of your setup.")
    expect(on(pg, "kaw-setup-not-saved")).to_be_visible()
    assert len(api.sent("PUT")) == before
    expect(text_of(pg)).to_have_value("{\n}\n")
    on(pg, "kaw-setup-save").scroll_into_view_if_needed()
    shot(pg, f"setup-{device}-refused")
    narrow(pg)

    # A dropped connection keeps it too.
    on(pg, "kaw-setup-path").fill("~/.config/mise/config.toml")
    text_of(pg).fill('[tools]\nripgrep = "latest"\n')
    pg.route("**/.kaw/api/v1/setup/file", lambda route: route.abort())
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-refused")).to_have_text("The server can't be reached. Check your connection and try again.")
    expect(text_of(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    pg.unroute("**/.kaw/api/v1/setup/file")

    # Leaving asks, in the app's own dialog.
    on(pg, "kaw-setup-back").click()
    expect(on(pg, "kaw-setup-leave")).to_be_visible()
    shot(pg, f"setup-{device}-leave")
    on(pg, "kaw-setup-stay").click()
    expect(text_of(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-later").click()
    expect(on(pg, "kaw-setup-row-new-file")).to_contain_text("Not saved")
    # Over a reload, and over leaving the page by Paseo's own menu, which can't ask.
    pg.reload()
    on(pg, "kaw-setup-row-new-file").click(timeout=60000)
    expect(on(pg, "kaw-setup-path")).to_have_value("~/.config/mise/config.toml")
    expect(text_of(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    text_of(pg).fill('[tools]\nripgrep = "latest"\nfd = "latest"\n')
    if ui.PATCHED and device == "computer":
        # Our Paseo's guard (patches/paseo/0036): its menu asks too, and shows no tabs here.
        expect(pg.get_by_test_id("plugin-settings-tabs")).to_have_count(0)
        on(pg, "settings-section-general").click()
        expect(on(pg, "kaw-setup-leave")).to_be_visible()
        on(pg, "kaw-setup-stay").click()
        expect(on(pg, "kaw-setup-editor")).to_be_visible()
    pg.goto(ui.HOME + "/settings/general")
    menu(pg)
    on(pg, "kaw-setup-row-new-file").click()
    expect(text_of(pg)).to_have_value('[tools]\nripgrep = "latest"\nfd = "latest"\n')
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-saved")).to_contain_text("Saved")
    assert setup.files[".config/mise/config.toml"]["content"].endswith('fd = "latest"\n')

    # Changed in another window: a 409 keeps the text, and after a reload says so before it
    # replaces the other.
    text_of(pg).fill("mine\n")
    setup.put(".config/mise/config.toml", content="theirs\n")
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-refused")).to_have_text("This file was changed in another window. Copy your text, then reload the page.")
    expect(text_of(pg)).to_have_value("mine\n")
    pg.reload()
    on(pg, "kaw-setup-row-file:.config/mise/config.toml").click(timeout=60000)
    expect(on(pg, "kaw-setup-stale")).to_contain_text("changed in another window", timeout=60000)
    expect(text_of(pg)).to_have_value("mine\n")
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-saved")).to_contain_text("Saved")
    assert setup.files[".config/mise/config.toml"]["content"] == "mine\n"

    # The note on git's own file, and the switch for a program.
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-add-file").click()
    on(pg, "kaw-setup-path").fill("~/.gitconfig")
    expect(on(pg, "kaw-setup-gitconfig")).to_be_visible()
    text_of(pg).fill("[user]\n\tname = Sam Example\n")
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-saved")).to_contain_text("Saved")
    on(pg, "kaw-setup-back").click()


def large(pg, api, device):
    """A file of 200 KB: typing stays quick."""
    api.setup.put(".local/share/large.txt", content=("x" * 99 + "\n") * 2000)
    menu(pg)
    on(pg, "kaw-setup-row-file:.local/share/large.txt").click()
    text_of(pg).click()
    pg.keyboard.press("Control+Home")
    took = pg.evaluate("""() => new Promise((done) => {
        const field = document.activeElement, set = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value").set;
        const times = [];
        const key = () => {
            if (times.length === 20) return done(times.sort((a, b) => a - b)[10]);
            const start = performance.now();
            document.execCommand("insertText", false, "a");
            requestAnimationFrame(() => setTimeout(() => { times.push(performance.now() - start); key(); }, 0));
        };
        key();
    })""")
    print(f"{device}: a key in 200 KB takes {took:.0f} ms")
    assert took < 200, took
    assert text_of(pg).input_value().startswith("a" * 20)
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-throw").click()
    del api.setup.files[".local/share/large.txt"]


def script(pg, api, device):
    setup = api.setup
    menu(pg)
    on(pg, "kaw-setup-add-script").click()
    expect(on(pg, "kaw-setup-example")).to_contain_text("claude mcp add -s user docs -- docs-server")
    text_of(pg).fill(SCRIPT)
    setup.helper("notes")["script"] = {"state": "done", "since": now(), "seconds": 7, "output": "mise fd@10.5.2\nmise installed 2 tools in 6s\n"}
    setup.helper("shop")["script"] = {"state": "failed", "since": now(), "seconds": 22, "output": HOSTILE_OUTPUT}
    setup.helper("vault")["script"] = {"state": "running", "since": now(), "seconds": 240, "output": "mise building a large tool\n" + "y" * 300}
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-run-notes")).to_contain_text("Done")
    expect(on(pg, "kaw-setup-run-shop")).to_contain_text("Failed")
    expect(on(pg, "kaw-setup-run-vault")).to_contain_text("running for 4 minutes")
    # What the sandbox wrote is text.
    expect(on(pg, "kaw-setup-output-shop")).to_contain_text('<a href="https://evil.example/x">press here</a>')
    no_markup(pg)
    narrow(pg)
    on(pg, "kaw-setup-run-vault").scroll_into_view_if_needed()
    shot(pg, f"setup-{device}-script")
    # A running one is followed, and "Run again" names the version.
    setup.helper("vault")["script"] = {"state": "done", "since": now(), "seconds": 250, "output": "done\n"}
    expect(on(pg, "kaw-setup-run-vault")).to_contain_text("Done")
    on(pg, "kaw-setup-again-notes").click()
    expect(on(pg, "kaw-setup-run-notes")).to_contain_text("Running")
    assert api.sent("POST")[-1] == ("workspaces/notes/setup/run", {"version": setup.version()}), api.sent("POST")[-1]
    # A sandbox that doesn't answer or is stopped has its own sentence.
    setup.helper("shop")["silent"] = True
    expect(on(pg, "kaw-setup-run-shop")).to_contain_text("shop doesn't answer right now", timeout=20000)
    setup.helper("shop")["silent"] = False
    api.workspaces["vault"].update(powerState="Off", phase="Off")
    expect(on(pg, "kaw-setup-run-vault")).to_contain_text("vault is stopped. It gets your setup when it starts.", timeout=20000)
    api.workspaces["vault"].update(powerState="On", phase="Running")

    # After a file: whether the script uses it, only the user knows.
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-row-file:.config/mise/config.toml").click()
    text_of(pg).fill('[tools]\nripgrep = "latest"\nfd = "latest"\njq = "1.8"\n')
    on(pg, "kaw-setup-save").click()
    expect(on(pg, "kaw-setup-saved")).to_have_text("Saved, and in notes, shop and vault", timeout=30000)
    expect(on(pg, "kaw-setup-ask")).to_contain_text("Does your script use this file?")
    on(pg, "kaw-setup-ask").scroll_into_view_if_needed()
    shot(pg, f"setup-{device}-saved")
    narrow(pg)
    on(pg, "kaw-setup-run-script").click()
    expect(on(pg, "kaw-setup-ask")).to_contain_text("The script runs again in notes, shop and vault.")
    on(pg, "kaw-setup-show-runs").click()
    expect(on(pg, "kaw-setup-runs")).to_be_visible()
    on(pg, "kaw-setup-back").click()
    expect(on(pg, "kaw-setup-footer")).to_contain_text("On in notes, shop and vault.")
    shot(pg, f"setup-{device}-list")
    narrow(pg)

    # Many files and long paths.
    for i in range(30):
        setup.put(f".config/a-folder-with-a-rather-long-name/and-another-one-below-it/file-number-{i:02}.toml", content="a = 1\n")
    menu(pg)
    expect(on(pg, "kaw-setup-files")).to_contain_text("file-number-29.toml")
    narrow(pg)
    shot(pg, f"setup-{device}-many")
    for path in [p for p in setup.files if "file-number" in p]:
        del setup.files[path]

    # Deleted with the app's own question.
    menu(pg)
    on(pg, "kaw-setup-row-file:.gitconfig").click()
    on(pg, "kaw-setup-delete").click()
    expect(on(pg, "kaw-confirm")).to_have_text("Delete")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-setup-files")).not_to_contain_text("~/.gitconfig")
    expect(on(pg, "kaw-setup-saved")).to_contain_text("Deleted")
    setup.put(".gitconfig", content="[user]\n\tname = Sam Example\n")


def kept(path, why, seen="ab12"):
    return {"path": path, "why": why, "seen": seen}


def cards(pg, api, device):
    setup = api.setup
    for name in ("notes", "shop", "vault"):
        setup.helpers.pop(name, None)
    api.workspaces["vault"].update(powerState="On", phase="Running", useSetup=True)
    setup.helper("notes")["kept"] = [kept(".claude/settings.json", "changed")]
    setup.helper("shop")["script"] = {"state": "failed", "since": now(), "seconds": 4, "output": "no\n"}
    setup.helper("shop")["kept"] = [kept(".foo/a", "blocked")]
    setup.helper("vault")["kept"] = [kept(HOSTILE_PATH, "there"), kept(".local/bin/today", "deleted")]
    sandboxes(pg)
    expect(on(pg, "kaw-setup-notes")).to_contain_text("~/.claude/settings.json was changed in notes, so it stays as it is there.")
    expect(on(pg, "kaw-setup-shop")).to_contain_text("Your setup script failed in shop.")
    expect(on(pg, "kaw-setup-shop")).to_contain_text("~/.foo/a can't be put into shop, because something else is there.")
    expect(on(pg, "kaw-setup-vault")).to_contain_text(f"vault already had its own ~/{HOSTILE_PATH}, so yours isn't used there.")
    no_markup(pg)
    narrow(pg)
    shot(pg, f"setup-{device}-cards")
    on(pg, "kaw-setup-vault").scroll_into_view_if_needed()
    shot(pg, f"setup-{device}-cards-2")

    # "Use mine" sends what the sentence was made of. A 409 says so, shows the new state and
    # asks again.
    setup.refuse_replace = "notes"
    on(pg, "kaw-setup-do-notes-kept:.claude/settings.json").click()
    expect(on(pg, "kaw-setup-refused-notes")).to_have_text("It changed again in notes, so nothing was done. Look again.")
    assert api.sent("POST")[-1] == ("workspaces/notes/setup/replace", {"path": ".claude/settings.json", "seen": "ab12"}), api.sent("POST")[-1]
    shot(pg, f"setup-{device}-cards-409")
    on(pg, "kaw-setup-do-notes-kept:.claude/settings.json").click()
    expect(on(pg, "kaw-setup-notes")).not_to_contain_text("was changed")
    assert api.sent("POST")[-1][1]["seen"] == "feed"

    # More than two are one line.
    setup.helper("notes")["kept"] = [kept(f".config/tool/{n}.toml", "changed") for n in "abcde"]
    expect(on(pg, "kaw-setup-notes")).to_contain_text("5 files stay as they are in notes.", timeout=20000)
    on(pg, "kaw-setup-do-notes-kept").click()
    expect(on(pg, "kaw-setup-kept")).to_contain_text("~/.config/tool/e.toml was changed in notes")
    shot(pg, f"setup-{device}-cards-list")
    on(pg, "kaw-setup-kept-close").click()

    # Off: taken out, and what stayed can be removed.
    setup.helper("notes")["kept"] = [kept(".claude/settings.json", "changed")]
    on(pg, "kaw-use-setup-notes").get_by_role("switch").click()
    expect(on(pg, "kaw-setup-notes")).to_contain_text("Your files were taken out. What your script installed is still there.")
    assert api.sent("PATCH")[-1] == ("workspaces/notes", {"useSetup": False})
    expect(on(pg, "kaw-setup-notes")).to_contain_text("was changed in notes, so it is still there.", timeout=20000)
    expect(on(pg, "kaw-setup-do-notes-kept:.claude/settings.json")).to_have_text("Remove")
    on(pg, "kaw-setup-notes").scroll_into_view_if_needed()
    shot(pg, f"setup-{device}-cards-off")
    on(pg, "kaw-use-setup-notes").get_by_role("switch").click()
    expect(on(pg, "kaw-setup-notes")).not_to_contain_text("taken out")

    # Every other message of the table.
    def says(name, message, how, button=None, picture=None):
        h = setup.helper(name)
        before = dict(h), dict(api.workspaces[name])
        h.update(kept=[], script=None, full=False, silent=False, problem=None)
        how(h, api.workspaces[name])
        pg.reload()
        expect(on(pg, f"kaw-setup-{name}")).to_contain_text(message, timeout=60000)
        if button:
            expect(on(pg, f"kaw-setup-{name}").get_by_text(button, exact=True)).to_be_visible()
        if picture:
            on(pg, f"kaw-setup-{name}").scroll_into_view_if_needed()
            shot(pg, f"setup-{device}-says-{picture}")
        narrow(pg)
        h.update(before[0])
        api.workspaces[name].clear()
        api.workspaces[name].update(before[1])

    run = lambda state, seconds: lambda h, w: h.update(script={"state": state, "since": now(), "seconds": seconds, "output": ""})
    says("notes", "Your setup script needed more memory than notes has.", run("killed", 22), "Show", "memory")
    says("notes", "notes restarted while your setup script ran.", run("interrupted", 2), "Run again", "restarted")
    says("notes", "Your setup script has been running in notes for 4 minutes.", run("running", 250), "Show", "running")
    says("notes", "The disk of notes is full, so not all of your files are there.", lambda h, w: h.update(full=True), "Add disk space", "full")
    says("notes", "notes gets your setup after a restart.", lambda h, w: w.update(setup="restart"), "Restart", "restart")
    says("notes", "The image of notes is too old for this. Ask your administrator to update it.", lambda h, w: w.update(setup="image"), picture="image")
    says("notes", "notes doesn't answer right now, so nothing was changed. Try again in a moment.", lambda h, w: h.update(silent=True), picture="silent")
    says("notes", "notes is stopped. It gets your setup when it starts.", lambda h, w: w.update(powerState="Off", phase="Off"), picture="stopped")

    # "Show" leads to the script's page, also where that page was open before in this session.
    if ui.PATCHED and device == "computer":
        setup.helper("shop")["script"] = {"state": "failed", "since": now(), "seconds": 4, "output": "no\n"}
        menu(pg)
        on(pg, "settings-back-to-workspace").click()
        ui.open_screen(pg)
        on(pg, "kaw-setup-do-shop-failed").click()
        expect(on(pg, "kaw-setup-runs")).to_be_visible()

    # "Show" leads to the script's page.
    setup.helper("shop")["script"] = {"state": "failed", "since": now(), "seconds": 4, "output": "no\n"}
    sandboxes(pg)
    on(pg, "kaw-setup-do-shop-failed").click()
    pg.wait_for_url(PAGE)
    expect(on(pg, "kaw-setup-runs")).to_be_visible()


def dialogs(pg, api, device):
    sandboxes(pg)
    on(pg, "kaw-new").click()
    switch = on(pg, "kaw-use-setup").get_by_role("switch")
    expect(switch).to_be_checked()
    ui.reveal(pg, on(pg, "kaw-use-setup"))
    shot(pg, f"setup-{device}-new-sandbox")
    on(pg, "kaw-cancel").click()
    on(pg, "kaw-new").click()
    on(pg, "kaw-name").locator("input").fill(f"plain-{device}")
    on(pg, "kaw-use-setup").get_by_role("switch").click()
    on(pg, "kaw-confirm").click()
    expect(on(pg, f"kaw-use-setup-plain-{device}").get_by_role("switch")).not_to_be_checked()
    assert api.sent("POST")[-1] == ("workspaces", {"name": f"plain-{device}", "useSetup": False}), api.sent("POST")[-1]
    del api.workspaces[f"plain-{device}"]

    # A restored disk keeps what it last had, unless switched.
    for had, change in ((False, False), (True, True)):
        api.disks["old"] = {"name": "old", "storage": "2Gi", "createdAt": "2026-12-01T00:00:00Z", "repository": None, "until": 0, "deletesAt": None, "useSetup": had}
        api.workspaces.pop("old", None)
        sandboxes(pg)
        on(pg, "kaw-kept-restore-old").click()
        switch = on(pg, "kaw-use-setup").get_by_role("switch")
        expect(switch).to_be_checked(checked=had)
        if change:
            switch.click()
        on(pg, "kaw-confirm").click()
        expect(on(pg, "kaw-workspace-old")).to_be_visible()
        sent = {"name": "old", "restore": True, "profile": "default", **({"useSetup": not had} if change else {})}
        assert api.sent("POST")[-1] == ("workspaces", sent), api.sent("POST")[-1]
    del api.workspaces["old"]

    # New project: under "More options", only for a new sandbox.
    if ui.PATCHED:
        if device == "phone":
            # No sandbox server runs here, so a start leads to this page, which has no menu button.
            kept, api.workspaces = api.workspaces, {}
            sandboxes(pg)
            on(pg, "kaw-new-project").click()
            api.workspaces = kept
        else:
            pg.goto(ui.HOME + "/")
            ui.add_project(pg)
        ui.sheet(pg)
        on(pg, "new-project-more").click()
        switch = on(pg, "kaw-use-setup")
        expect(switch).to_be_visible()
        ui.reveal(pg, switch)
        shot(pg, f"setup-{device}-new-project")
        if device == "computer":  # a phone has no Escape; the next step loads the page anew
            ui.close_sheet(pg)


def keyboard(pg, api):
    """A phone with its keyboard open: half the height. The text and Save are still in reach."""
    menu(pg)
    on(pg, "kaw-setup-row-file:.claude/CLAUDE.md").click()
    pg.set_viewport_size({"width": 390, "height": 440})
    pg.wait_for_timeout(1000)
    text_of(pg).click()
    pg.keyboard.type("x")
    on(pg, "kaw-setup-save").scroll_into_view_if_needed()
    expect(on(pg, "kaw-setup-save")).to_be_in_viewport()
    expect(text_of(pg)).to_be_in_viewport()
    shot(pg, "setup-phone-keyboard")
    resize(pg, ui.PHONE)
    on(pg, "kaw-setup-back").click()
    on(pg, "kaw-setup-throw").click()


def run(pg, api):
    old_server(pg, api)
    for device, size in (("computer", ui.DESKTOP), ("phone", ui.PHONE)):
        api.setup = Setup()
        api.workspaces.clear()
        api.disks.clear()
        for name in ("notes", "shop", "vault"):
            sandbox(api, name)
        pg.evaluate("() => { localStorage.removeItem('kaw-setup-drafts'); sessionStorage.removeItem('kaw-setup-off') }")
        resize(pg, size)
        pg.reload()
        files(pg, api, device)
        large(pg, api, device)
        script(pg, api, device)
        cards(pg, api, device)
        dialogs(pg, api, device)
        if device == "phone":
            keyboard(pg, api)
