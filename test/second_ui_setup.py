"""My setup in the second interface, on a computer and a phone. Part of test/second-ui-pages.sh:
the helpers are test/second-ui-pages.py's. The gateway is the real one; what a sandbox's helper
says is set at /_setup (test/safety/second/front/setup.go)."""
import json

import __main__ as ui
from playwright.sync_api import expect

press, closed, dialog = ui.press, ui.closed, ui.dialog

NAMES = ("notes", "shop", "vault")
HOSTILE_PATH = '<img src=x onerror="window.pwned=1">'
HOSTILE_OUTPUT = '<script>window.pwned=1</script>\n<a href="https://evil.example/x">press here</a>\nhttps://evil.example/plain'
SCRIPT = "# Programs from ~/.config/mise/config.toml\nmise install\n"
EXAMPLE_LINE = "claude mcp add -s user docs -- docs-server"


def shot(pg, name):
    ui.shot(pg, name)


def look(pg, name):
    ui.tidy(pg) if "script" not in name and "cards" not in name else narrow(pg)  # a script's words are its own
    shot(pg, name)


def narrow(pg):
    assert pg.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), "the page scrolls sideways"


def call(pg, method, path, body=None):
    """The user API as the app calls it."""
    status, data = pg.evaluate("""async ([method, path, body]) => {
        const me = await (await fetch('/.kaw/api/v1/me')).json();
        const r = await fetch('/.kaw/api/v1/' + path, { method, headers: { 'X-Kaw-CSRF': me.csrf, 'Content-Type': 'application/json' },
            ...(body === null ? {} : { body: JSON.stringify(body) }) });
        return [r.status, await r.json()];
    }""", [method, path, body])
    assert status < 300, (method, path, status, data)
    return data


def says(pg, name, **what):
    assert pg.context.request.post(f"{ui.APP}/_setup?name={name}", data=json.dumps(what)).ok


def stored(pg):
    return {f["path"]: f for f in call(pg, "GET", "setup")["files"]}


def seed_sandboxes(pg):
    ui.goto(pg, "/settings/sandboxes")
    for name in NAMES:
        call(pg, "PATCH", f"workspaces/{name}", {"useSetup": True, "powerState": "On"})
    ui.until(pg, "the sandboxes to run", lambda: all(w["phase"] == "Running" for w in call(pg, "GET", "workspaces")["workspaces"]))


def page(pg):
    ui.goto(pg, "/settings/setup")
    expect(pg.get_by_test_id("kaw-setup-screen")).to_be_visible(timeout=90000)


def back(pg):
    pg.get_by_role("button", name="Back to My setup").click()


def row(pg, id):
    return pg.locator(f'[data-row="{id}"]')


def text(pg):
    return pg.get_by_test_id("kaw-setup-content")


def save(pg):
    press(pg, "Save")


def saved(pg):
    return pg.get_by_test_id("kaw-setup-saved")


def refused(pg):
    return pg.get_by_test_id("kaw-setup-refused")


def old_server(pg):
    """A gateway from before the setup: no page, no menu entry and no switch."""
    def no_setup(route):
        route.fulfill(status=404, content_type="application/json", body=json.dumps({"error": {"code": "not_found", "message": "there is nothing here"}}))

    def no_field(route):
        if route.request.method != "GET":
            return route.continue_()
        answer = route.fetch().json()
        for w in answer["workspaces"]:
            w.pop("useSetup", None)
        route.fulfill(content_type="application/json", body=json.dumps(answer))

    pg.route("**/.kaw/api/v1/setup", no_setup)
    pg.route("**/.kaw/api/v1/workspaces", no_field)
    ui.goto(pg, "/settings/sandboxes")
    expect(ui.card(pg, "notes")).to_be_visible(timeout=90000)
    pg.wait_for_timeout(2000)
    expect(pg.get_by_test_id("kaw-setup")).to_have_count(0)
    expect(pg.get_by_text("My setup", exact=True)).to_have_count(0)
    press(pg, "New sandbox")
    expect(dialog(pg).get_by_label("Name")).to_be_visible()
    expect(pg.get_by_role("switch", name="Use my setup")).to_have_count(0)
    press(dialog(pg), "Cancel")
    ui.goto(pg, "/settings/setup")
    expect(pg).to_have_url(ui.APP + "/settings/general")
    pg.unroute_all(behavior="ignoreErrors")


def files(pg):
    seed_sandboxes(pg)
    old_server(pg)
    page(pg)
    expect(pg.get_by_test_id("kaw-setup-empty")).to_have_text("Nothing here yet. Your sandboxes stay as they are.")
    look(pg, "empty")
    press(pg, "Start with instructions for all agents")
    expect(pg.get_by_test_id("kaw-setup-files")).to_contain_text("The same as ~/.claude/CLAUDE.md")
    assert sorted(stored(pg)) == [".agents/skills", ".claude/CLAUDE.md", ".codex/AGENTS.md", ".omp/agent/AGENTS.md"]

    row(pg, "file:.claude/CLAUDE.md").click()
    expect(pg.get_by_test_id("kaw-setup-links")).to_contain_text("~/.codex/AGENTS.md")
    for attribute, value in (("spellcheck", "false"), ("autocapitalize", "none"), ("autocorrect", "off")):
        expect(text(pg)).to_have_attribute(attribute, value)
    assert "mono" in text(pg).evaluate("e => getComputedStyle(e).fontFamily").lower()
    expect(pg.get_by_role("button", name="Save", exact=True)).to_be_disabled()
    text(pg).fill("- Use metric units in examples.\n- Name new files in lower case.\n")
    look(pg, "editing")
    says(pg, "shop", late=True)
    save(pg)
    expect(saved(pg)).to_contain_text("Saved, and in notes")
    expect(pg.get_by_text("It hasn't arrived in shop yet.")).to_be_visible(timeout=30000)
    says(pg, "shop", late=False)
    expect(saved(pg)).to_have_text("Saved, and in notes, shop and vault", timeout=30000)

    # Refused before anything is sent, and what was typed stays.
    back(pg)
    press(pg, "Add file")
    pg.get_by_test_id("kaw-setup-path").fill("~/.paseo/config.json")
    text(pg).fill("{\n}\n")
    save(pg)
    expect(refused(pg)).to_have_text("~/.paseo belongs to the platform, so it can't be part of your setup.")
    expect(text(pg)).to_have_value("{\n}\n")
    look(pg, "refused")

    # A dropped connection keeps it too.
    pg.get_by_test_id("kaw-setup-path").fill("~/.config/mise/config.toml")
    text(pg).fill('[tools]\nripgrep = "latest"\n')
    pg.route("**/.kaw/api/v1/setup/file", lambda route: route.abort())
    save(pg)
    expect(refused(pg)).to_have_text("The server can't be reached. Check your connection and try again.")
    expect(text(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    pg.unroute("**/.kaw/api/v1/setup/file")

    # Leaving asks, in the app's own dialog, by our button and by the settings' menu.
    back(pg)
    expect(pg.get_by_test_id("kaw-setup-leave")).to_be_visible()
    shot(pg, "leave")
    press(dialog(pg), "Keep editing")
    closed(pg)
    pg.get_by_role("button", name="Sandboxes", exact=True).first.click()
    expect(pg.get_by_test_id("kaw-setup-leave")).to_be_visible()
    press(dialog(pg), "Keep editing")
    closed(pg)
    expect(text(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    back(pg)
    press(dialog(pg), "Keep for later")
    expect(row(pg, "new-file")).to_contain_text("Not saved")
    pg.reload()
    row(pg, "new-file").click(timeout=90000)
    expect(pg.get_by_test_id("kaw-setup-path")).to_have_value("~/.config/mise/config.toml")
    expect(text(pg)).to_have_value('[tools]\nripgrep = "latest"\n')
    save(pg)
    expect(saved(pg)).to_contain_text("Saved")

    # Changed in another window: a 409 keeps the text, and after a reload says so before it
    # replaces the other.
    text(pg).fill("mine\n")
    old = stored(pg)[".config/mise/config.toml"]
    call(pg, "PUT", "setup/file", {"path": old["path"], "version": old["version"], "content": "theirs\n"})
    save(pg)
    expect(refused(pg)).to_have_text("This file was changed in another window. Copy your text, then reload the page.")
    expect(text(pg)).to_have_value("mine\n")
    pg.reload()
    row(pg, "file:.config/mise/config.toml").click(timeout=90000)
    expect(pg.get_by_test_id("kaw-setup-stale")).to_contain_text("changed in another window", timeout=90000)
    expect(text(pg)).to_have_value("mine\n")
    save(pg)
    expect(saved(pg)).to_contain_text("Saved")
    assert stored(pg)[".config/mise/config.toml"]["content"] == "mine\n"

    back(pg)
    press(pg, "Add file")
    pg.get_by_test_id("kaw-setup-path").fill("~/.gitconfig")
    expect(pg.get_by_test_id("kaw-setup-gitconfig")).to_be_visible()
    text(pg).fill("[user]\n\tname = Sam Example\n")
    save(pg)
    expect(saved(pg)).to_contain_text("Saved")
    back(pg)


def key_time(pg):
    """The median time from a key until it is on screen."""
    text(pg).click()
    pg.keyboard.press("Control+Home")
    return pg.evaluate("""() => new Promise((done) => {
        const times = [];
        const key = () => {
            if (times.length === 12) return done(times.sort((a, b) => a - b)[6]);
            const start = performance.now();
            document.execCommand("insertText", false, "a");
            requestAnimationFrame(() => setTimeout(() => { times.push(performance.now() - start); key(); }, 0));
        };
        key();
    })""")


def large(pg):
    """A file of 200 KB types as a short one does. Measured against one: what a frame of the
    settings' dialog costs without a graphics card is not ours."""
    took = {}
    for name, content in (("short", "x\n"), ("large", ("x" * 99 + "\n") * 2000)):
        path = f".local/share/{name}.txt"
        call(pg, "PUT", "setup/file", {"path": path, "content": content})
        page(pg)
        row(pg, f"file:{path}").click()
        took[name] = key_time(pg)
        assert text(pg).input_value().startswith("a" * 12)
        back(pg)
        press(dialog(pg), "Discard")
        closed(pg)
        call(pg, "DELETE", f"setup/file?path={path}&version={stored(pg)[path]['version']}")
    print(f"{ui.device}: a key takes {took['short']:.0f} ms in a short file, {took['large']:.0f} ms in one of 200 KB")
    assert took["large"] < took["short"] * 1.5 + 50, took


def script(pg):
    says(pg, "notes", script={"state": "done", "since": "2027-01-01T10:42:00Z", "seconds": 7, "output": "mise fd@10.5.2\nmise installed 2 tools in 6s\n"})
    says(pg, "shop", script={"state": "failed", "since": "2027-01-01T10:42:00Z", "seconds": 22, "output": HOSTILE_OUTPUT})
    says(pg, "vault", script={"state": "running", "since": "2027-01-01T10:42:00Z", "seconds": 240, "output": "mise building a large tool\n" + "y" * 300})
    page(pg)
    press(pg, "Add script")
    expect(pg.get_by_test_id("kaw-setup-example")).to_contain_text(EXAMPLE_LINE)
    text(pg).fill(SCRIPT)
    save(pg)
    run = lambda name: pg.locator(f'[data-run="{name}"]')
    expect(run("notes")).to_contain_text("Done")
    expect(run("shop")).to_contain_text("Failed")
    expect(run("vault")).to_contain_text("running for 4 minutes")
    expect(pg.get_by_test_id("kaw-setup-output-shop")).to_contain_text('<a href="https://evil.example/x">press here</a>')
    no_markup(pg)
    run("vault").scroll_into_view_if_needed()
    look(pg, "script")
    says(pg, "vault", script={"state": "done", "since": "2027-01-01T10:42:00Z", "seconds": 250, "output": "done\n"})
    expect(run("vault")).to_contain_text("Done", timeout=20000)
    press(run("notes"), "Run again")
    expect(run("notes")).to_contain_text("Running")
    says(pg, "shop", silent=True)
    expect(run("shop")).to_contain_text("shop doesn't answer right now", timeout=20000)
    says(pg, "shop", silent=False)

    back(pg)
    row(pg, "file:.config/mise/config.toml").click()
    text(pg).fill('[tools]\nripgrep = "latest"\nfd = "latest"\njq = "1.8"\n')
    save(pg)
    expect(saved(pg)).to_have_text("Saved, and in notes, shop and vault", timeout=30000)
    expect(pg.get_by_test_id("kaw-setup-ask")).to_contain_text("Does your script use this file?")
    pg.get_by_test_id("kaw-setup-ask").scroll_into_view_if_needed()
    look(pg, "saved-script")
    press(pg, "Run the script again")
    expect(pg.get_by_test_id("kaw-setup-ask")).to_contain_text("The script runs again in notes, shop and vault.")
    back(pg)
    expect(pg.get_by_test_id("kaw-setup-footer")).to_contain_text("On in notes, shop and vault.")
    look(pg, "list-script")

    for i in range(30):
        call(pg, "PUT", "setup/file", {"path": f".config/a-folder-with-a-rather-long-name/and-another-one-below-it/file-number-{i:02}.toml", "content": "a = 1\n"})
    page(pg)
    expect(pg.get_by_test_id("kaw-setup-files")).to_contain_text("file-number-29.toml")
    look(pg, "many")
    for path, f in stored(pg).items():
        if "file-number" in path:
            call(pg, "DELETE", f"setup/file?path={path}&version={f['version']}")

    page(pg)
    row(pg, "file:.gitconfig").click()
    press(pg, "Delete")
    press(dialog(pg), "Delete")
    closed(pg)
    expect(saved(pg)).to_contain_text("Deleted")
    expect(pg.get_by_test_id("kaw-setup-files")).not_to_contain_text("~/.gitconfig")


def no_markup(pg):
    assert pg.evaluate("window.pwned") is None
    assert pg.evaluate("""() => document.querySelectorAll('a[href*="evil.example"], img[onerror], [data-testid^="kaw-"] script').length""") == 0


def kept(path, why, seen="ab12"):
    return {"path": path, "why": why, "seen": seen}


def cards(pg):
    for name in NAMES:
        says(pg, name, kept=[], script=None, full=False, silent=False, late=False, problem="")
    says(pg, "notes", kept=[kept(".claude/settings.json", "changed")])
    says(pg, "shop", kept=[kept(".foo/a", "blocked")], script={"state": "failed", "since": "2027-01-01T10:42:00Z", "seconds": 4, "output": "no\n"})
    says(pg, "vault", kept=[kept(HOSTILE_PATH, "there"), kept(".local/bin/today", "deleted")])
    ui.goto(pg, "/settings/sandboxes")
    notes, shop, vault = (ui.card(pg, n) for n in NAMES)
    expect(notes).to_contain_text("~/.claude/settings.json was changed in notes, so it stays as it is there.", timeout=90000)
    expect(shop).to_contain_text("Your setup script failed in shop.")
    expect(shop).to_contain_text("~/.foo/a can't be put into shop, because something else is there.")
    expect(vault).to_contain_text(f"vault already had its own ~/{HOSTILE_PATH}, so yours isn't used there.")
    no_markup(pg)
    look(pg, "cards")
    vault.scroll_into_view_if_needed()
    look(pg, "cards-2")

    says(pg, "notes", refuse=True)
    press(notes, "Use mine")
    expect(notes.get_by_test_id("kaw-setup-refused")).to_have_text("It changed again in notes, so nothing was done. Look again.")
    look(pg, "cards-409")
    press(notes, "Use mine")
    expect(notes).not_to_contain_text("was changed in notes")

    says(pg, "notes", kept=[kept(f".config/tool/{n}.toml", "changed") for n in "abcde"])
    expect(notes).to_contain_text("5 files stay as they are in notes.", timeout=20000)
    press(notes, "Show")
    expect(dialog(pg)).to_contain_text("~/.config/tool/e.toml was changed in notes")
    look(pg, "cards-list")
    dialog(pg).get_by_role("button", name="Close", exact=True).last.click()
    closed(pg)

    says(pg, "notes", kept=[kept(".claude/settings.json", "changed")])
    expect(notes).to_contain_text("was changed in notes", timeout=20000)
    notes.get_by_role("switch", name="Use my setup").click()
    expect(notes).to_contain_text("Your files were taken out. What your script installed is still there.", timeout=20000)
    expect(notes).to_contain_text("was changed in notes, so it is still there.", timeout=20000)
    expect(notes.get_by_role("button", name="Remove", exact=True)).to_be_visible()
    notes.scroll_into_view_if_needed()
    look(pg, "cards-off")
    notes.get_by_role("switch", name="Use my setup").click()
    expect(notes).not_to_contain_text("taken out")

    def shows(message, button=None, picture=None, **what):
        says(pg, "notes", **{"kept": [], "script": None, "full": False, "silent": False, "problem": "", **what})
        pg.reload()
        expect(notes).to_contain_text(message, timeout=90000)
        if button:
            expect(notes.get_by_role("button", name=button, exact=True).first).to_be_visible()
        if picture:
            notes.scroll_into_view_if_needed()
            look(pg, f"cards-says-{picture}")

    run = lambda state, seconds: {"state": state, "since": "2027-01-01T10:42:00Z", "seconds": seconds, "output": ""}
    shows("Your setup script needed more memory than notes has.", "Show", "memory", script=run("killed", 22))
    shows("notes restarted while your setup script ran.", "Run again", "restarted", script=run("interrupted", 2))
    shows("Your setup script has been running in notes for 4 minutes.", "Show", "running", script=run("running", 250))
    shows("The disk of notes is full, so not all of your files are there.", "Add disk space", "full", full=True)
    shows("notes gets your setup after a restart.", "Restart", "restart", problem="restart")
    shows("The image of notes is too old for this. Ask your administrator to update it.", picture="image", problem="image")
    shows("notes doesn't answer right now, so nothing was changed. Try again in a moment.", picture="silent", silent=True)
    says(pg, "notes", silent=False)
    call(pg, "PATCH", "workspaces/notes", {"powerState": "Off"})
    pg.reload()
    expect(notes).to_contain_text("notes is stopped. It gets your setup when it starts.", timeout=90000)
    call(pg, "PATCH", "workspaces/notes", {"powerState": "On"})

    says(pg, "shop", script=run("failed", 4))
    ui.goto(pg, "/settings/sandboxes")
    press(ui.card(pg, "shop"), "Show")
    expect(pg).to_have_url(ui.APP + "/settings/setup")
    expect(pg.get_by_test_id("kaw-setup-runs")).to_be_visible()


def dialogs(pg):
    ui.goto(pg, "/settings/sandboxes")
    press(pg, "New sandbox")
    d = dialog(pg)
    switch = d.get_by_role("switch", name="Use my setup")
    expect(switch).to_be_checked(timeout=30000)
    switch.scroll_into_view_if_needed()
    look(pg, "new-sandbox")
    d.get_by_label("Name").fill("plain")
    switch.click()
    press(d, "Create")
    closed(pg)
    expect(ui.card(pg, "plain").get_by_role("switch", name="Use my setup")).not_to_be_checked(timeout=30000)
    assert ui.box(pg, "plain")["useSetup"] is False
    # Running, so that the stand-in for the controller has seen it and keeps its disk.
    ui.until(pg, "it to run", lambda: ui.box(pg, "plain")["phase"] == "Running")
    call(pg, "DELETE", "workspaces/plain")

    # As the disk last was.
    kept_disk = pg.locator('[data-kept="plain"]')
    expect(kept_disk).to_be_visible(timeout=60000)
    press(kept_disk, "Restore")
    d = dialog(pg)
    expect(d.get_by_role("switch", name="Use my setup")).not_to_be_checked(timeout=30000)
    look(pg, "restore")
    press(d, "Restore")
    closed(pg)
    ui.until(pg, "the sandbox", lambda: ui.box(pg, "plain"))
    assert ui.box(pg, "plain")["useSetup"] is False

    d = ui.open_new(pg)
    d.get_by_label("Name").fill("Recipes")
    d.get_by_role("button", name="More options").click()
    switch = d.get_by_role("switch", name="Use my setup")
    expect(switch).to_be_checked()
    switch.scroll_into_view_if_needed()
    look(pg, "new-project")
    ui.choose(pg, d, "Sandbox", "notes")
    expect(d.get_by_role("switch", name="Use my setup")).to_have_count(0)
    press(d, "Cancel")
    closed(pg)


def keyboard(pg):
    """A phone with its keyboard open: half the height."""
    if not ui.phone:
        return
    page(pg)
    row(pg, "file:.claude/CLAUDE.md").click()
    pg.set_viewport_size({"width": 390, "height": 440})
    pg.wait_for_timeout(1000)
    text(pg).click()
    pg.keyboard.type("x")
    button = pg.get_by_role("button", name="Save", exact=True)
    button.scroll_into_view_if_needed()
    expect(button).to_be_in_viewport()
    expect(text(pg)).to_be_in_viewport()
    shot(pg, "keyboard")
    pg.set_viewport_size({"width": 390, "height": 844})


STEPS = [files, large, script, cards, dialogs, keyboard]
