# The browser side of test/second-ui-pages.sh.
# Usage: second-ui-pages.py computer|phone empty|nobody|one|several|setup
import json, sys, time

from playwright.sync_api import expect, sync_playwright

APP = "https://app.site.test"
device, scenario = sys.argv[1], sys.argv[2]
phone = device == "phone"
expect.set_options(timeout=30000)
# A page of ours must never show these, whatever goes wrong.
RAW = ["TypeError", "Error:", "[object", "undefined", "NaN", "{\"", "T3"]


def shot(pg, name):
    pg.wait_for_timeout(600)
    pg.screenshot(path=f"/tmp/shots/{device}-{scenario}-{name}.png")


def tidy(pg):
    # As wide as the screen, and no technical text.
    assert pg.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), "the page scrolls sideways"
    wide = pg.evaluate("""() => [...document.querySelectorAll('[data-slot=dialog-popup] *, [data-settings-page-scroll] *')]
        .filter((e) => e.getBoundingClientRect().right > window.innerWidth + 1).slice(0, 3).map((e) => e.outerHTML.slice(0, 120))""")
    assert not wide, wide
    for part in pg.locator("[data-settings-page-scroll], [data-slot=dialog-popup], [data-slot=alert-dialog-popup]").all():
        said = part.inner_text()
        assert not any(r in said for r in RAW), said[:400]


def look(pg, name):
    tidy(pg)
    shot(pg, name)


# Ours, not the one the settings are in, which has no title.
DIALOG = "[data-slot=dialog-popup]:has([data-slot=dialog-title])"


def dialog(pg):
    return pg.locator(DIALOG).last


def press(where, name):
    where.get_by_role("button", name=name, exact=True).click()


def closed(pg):
    expect(pg.locator(DIALOG)).to_have_count(0)


def get(pg, path):
    return pg.evaluate("p => fetch('/.kaw/api/v1/' + p).then(r => r.json())", path)


def box(pg, name):
    return next((w for w in get(pg, "workspaces")["workspaces"] if w["name"] == name), None)


def until(pg, what, test, seconds=60):
    end = time.time() + seconds
    while not test():
        assert time.time() < end, f"no {what}"
        pg.wait_for_timeout(500)


def card(pg, name):
    return pg.locator(f'li[data-sandbox="{name}"]')


def choose(pg, where, label, option):
    where.get_by_role("combobox", name=label, exact=True).click()
    pg.get_by_role("option", name=option, exact=True).click()


def goto(pg, path):
    pg.goto(APP + path)


def empty(pg):
    goto(pg, "/")
    expect(pg.get_by_text("No sandbox is connected")).to_be_visible(timeout=90000)
    shot(pg, "home")
    press(pg, "Show sandboxes")
    expect(pg.get_by_text("No sandbox yet")).to_be_visible()
    look(pg, "sandboxes")
    press(pg, "New sandbox")
    expect(dialog(pg).get_by_label("Name")).to_have_value("sandbox")
    look(pg, "new-sandbox")
    press(dialog(pg), "Create")
    closed(pg)
    expect(card(pg, "sandbox")).to_contain_text("Its projects show while it runs.")
    # Upstream's page of environments leads to ours, and is in no menu.
    goto(pg, "/settings/connections")
    expect(pg).to_have_url(APP + "/settings/sandboxes")
    expect(pg.get_by_role("button", name="Environments", exact=True)).to_have_count(0)
    goto(pg, "/settings/accounts")
    expect(pg.get_by_text("No model accounts yet.")).to_be_visible()
    expect(pg.get_by_text("No Git accounts yet.")).to_be_visible()
    look(pg, "accounts")
    press(pg, "Add account")
    expect(dialog(pg)).to_contain_text("Sign in with Claude")
    look(pg, "add-account")
    press(dialog(pg), "Cancel")
    press(pg, "Add Git account")
    look(pg, "add-git-account")
    press(dialog(pg), "Cancel")


def picker(pg):
    # A new chat, once the sandbox is connected.
    goto(pg, "/")
    expect(pg.locator("[data-chat-provider-model-picker], [data-chat-provider-unavailable], button:has-text('Add account')").locator("visible=true").first).to_be_visible(timeout=90000)
    pg.wait_for_timeout(3000)


def nobody(pg):
    picker(pg)
    # Upstream's warning that a sandbox runs short of memory or disk, where it shows.
    for warning in pg.locator("[data-host-pressure]").all():
        print("warning:", warning.get_attribute("aria-label"))
    shot(pg, "composer")
    expect(pg.get_by_text("No account is signed in").first).to_be_visible()
    press(pg, "Add account")
    expect(pg).to_have_url(APP + "/settings/accounts")
    expect(pg.get_by_text("No model accounts yet.")).to_be_visible()


def manage(pg):
    picker(pg)
    pg.locator("[data-chat-provider-model-picker]").first.click()
    expect(pg.get_by_role("button", name="Manage accounts")).to_be_visible()
    shot(pg, "picker")
    pg.get_by_role("button", name="Manage accounts").click()
    expect(pg).to_have_url(APP + "/settings/accounts")


def sandboxes(pg):
    goto(pg, "/settings/sandboxes")
    a, off = card(pg, "a"), card(pg, "off")
    expect(a).to_contain_text("Running", timeout=60000)
    expect(a).to_contain_text("Web shop", timeout=60000)
    expect(a).not_to_contain_text("Waiting for the interface")
    expect(off).to_contain_text("Stopped")
    expect(off).to_contain_text("Its projects show while it runs.")
    expect(pg.get_by_test_id("kaw-month")).to_contain_text("$3.50 of $50.00")
    expect(pg.locator('[data-kept="old-notes"]')).to_contain_text("Deleted for good on")
    look(pg, "sandboxes")

    press(off, "Start")
    expect(off).to_contain_text("Waiting for the interface")
    press(off, "Access")
    d = dialog(pg)
    choose(pg, d, "github.com", "alice-hub")
    d.get_by_label("Address").fill("git@codeberg.org:alice/x.git")
    press(d, "Open")
    expect(d).to_contain_text("codeberg.org")
    d.get_by_text("registry", exact=True).click()
    look(pg, "access")
    press(d, "Save")
    closed(pg)
    w = box(pg, "off")
    assert w["gitServers"] == ["codeberg.org"] and w["grants"] == ["registry"] and len(w["gitAccounts"]) == 1, w

    press(off, "Add disk space")
    dialog(pg).get_by_label("New size in GB").fill("5")
    look(pg, "disk")
    press(dialog(pg), "Enlarge")
    closed(pg)
    expect(off).to_contain_text("Disk: 5 GB")

    press(off, "Stop")
    look(pg, "stop")
    press(dialog(pg), "Stop")
    closed(pg)
    expect(off).to_contain_text("Stopped")

    press(off, "Delete")
    expect(dialog(pg)).to_contain_text("are kept for 14 days")
    look(pg, "delete")
    press(dialog(pg), "Delete")
    closed(pg)
    kept = pg.locator('[data-kept="off"]')
    expect(kept).to_be_visible(timeout=60000)
    press(kept, "Restore")
    expect(dialog(pg)).to_contain_text("comes back with its files")
    look(pg, "restore")
    press(dialog(pg), "Restore")
    closed(pg)
    expect(off).to_be_visible()
    expect(kept).to_have_count(0, timeout=60000)

    old = pg.locator('[data-kept="old-notes"]')
    press(old, "Delete")
    d = dialog(pg)
    expect(d.get_by_role("button", name="Delete", exact=True)).to_be_disabled()
    d.get_by_label("Type old-notes to confirm").fill("old-notes")
    look(pg, "delete-disk")
    press(d, "Delete")
    closed(pg)
    expect(old).to_have_count(0, timeout=60000)

    # The server's refusal, in its words.
    press(pg, "New sandbox")
    dialog(pg).get_by_label("Disk space in GB").fill("lots")
    press(dialog(pg), "Create")
    expect(dialog(pg).get_by_test_id("kaw-dialog-error")).to_have_text("Storage is not a size.")
    look(pg, "refused")
    press(dialog(pg), "Cancel")


def accounts(pg):
    goto(pg, "/settings/accounts")
    row = lambda name: pg.locator(f'li[data-account="{name}"]')
    expect(row("Claude")).to_contain_text("Used so far: worth about $1.23.")
    look(pg, "accounts")

    press(pg, "Add account")
    d = dialog(pg)
    choose(pg, d, "Vendor", "Claude")
    press(d, "API key")
    d.get_by_label("API key").fill("sk-ant-oat-not-a-key")
    expect(d).to_contain_text("That is a subscription's token")
    d.get_by_label("API key").fill("sk-ant-api-0000000000")
    d.get_by_label("Name").fill("Work key")
    press(d, "Test")
    expect(d).to_contain_text("works", ignore_case=True)
    look(pg, "add-key")
    press(d, "Save")
    expect(dialog(pg)).to_contain_text("Work key was added.")
    press(dialog(pg), "Done")
    closed(pg)
    key = row("Work key")

    press(key, "Rename")
    dialog(pg).get_by_label("Name").fill("Team key")
    press(dialog(pg), "Save")
    closed(pg)
    key = row("Team key")
    press(key, "Models")
    d = dialog(pg)
    d.get_by_label("Another model").fill("claude-next")
    press(d, "Add to the list")
    look(pg, "models")
    press(d, "Save")
    closed(pg)
    expect(key).to_contain_text("claude-next")
    press(key, "Agents")
    look(pg, "agents")
    press(dialog(pg), "Save")
    closed(pg)
    press(key, "Replace key")
    dialog(pg).get_by_label("API key").fill("sk-ant-api-1111111111")
    look(pg, "replace-key")
    press(dialog(pg), "Replace")
    closed(pg)
    press(key, "Test")
    expect(key).to_contain_text("works", ignore_case=True)
    press(key, "Remove")
    look(pg, "remove-account")
    press(dialog(pg), "Remove")
    closed(pg)
    expect(key).to_have_count(0)

    # The sign-in: only the vendor's page is opened.
    pg.evaluate("window.opened = []; window.open = (u) => { window.opened.push(u); return null; }; 0")
    press(pg, "Add account")
    d = dialog(pg)
    d.get_by_label("Name").fill("Mine")
    press(d, "Sign in with Claude")
    expect(dialog(pg)).to_contain_text("Sign in on Claude's page")
    look(pg, "sign-in")
    press(dialog(pg), "Open claude.ai")
    opened = pg.evaluate("window.opened")
    assert opened == ["https://claude.ai/oauth/authorize?code=true"], opened
    dialog(pg).get_by_label("Paste the code from the page.").fill("wrong")
    press(dialog(pg), "Continue")
    expect(dialog(pg)).to_contain_text("That code didn't work.")
    look(pg, "sign-in-wrong-code")
    dialog(pg).get_by_label("Paste the code from the page.").fill("good#code")
    press(dialog(pg), "Continue")
    expect(dialog(pg)).to_contain_text("Mine is signed in.")
    press(dialog(pg), "Done")
    closed(pg)
    expect(row("Mine")).to_be_visible()
    press(row("Mine"), "Sign in again")
    expect(dialog(pg)).to_contain_text("Sign in on Claude's page")
    look(pg, "sign-in-again")
    dialog(pg).get_by_label("Paste the code from the page.").fill("good#code")
    press(dialog(pg), "Continue")
    expect(dialog(pg)).to_contain_text("Mine is signed in.")
    press(dialog(pg), "Done")
    closed(pg)

    press(pg, "Add Git account")
    d = dialog(pg)
    press(d, "Other server")
    d.get_by_label("Address").fill("https://needs-name.example.org")
    d.get_by_label("Token").fill("wrong-token-000")
    press(d, "Add")
    expect(d).to_contain_text("This server also needs your user name.")
    d.get_by_label("User name").fill("bob")
    press(d, "Add")
    expect(d.get_by_test_id("kaw-dialog-error")).to_have_text("The server does not accept this token.")
    look(pg, "git-refused")
    d.get_by_label("Token").fill("right-token-000")
    press(d, "Add")
    expect(dialog(pg)).to_contain_text("Added bob on needs-name.example.org.")
    look(pg, "git-added")
    press(dialog(pg), "Done")
    other = pg.locator('li[data-git-account="bob"]')
    press(other, "Replace token")
    dialog(pg).get_by_label("Token").fill("another-token-000")
    press(dialog(pg), "Replace")
    closed(pg)
    press(other, "Remove")
    look(pg, "remove-git-account")
    press(dialog(pg), "Remove")
    closed(pg)
    expect(other).to_have_count(0)

    press(pg, "Add Git account")
    press(dialog(pg), "Sign in to GitHub")
    expect(dialog(pg)).to_contain_text("read and change every repository")
    look(pg, "github-ask")
    press(dialog(pg), "Continue")
    expect(dialog(pg).get_by_test_id("kaw-device-code")).to_have_text("WDJB-MJHT")
    look(pg, "github-code")
    expect(dialog(pg)).to_contain_text("Added alice-hub on github.com.")
    press(dialog(pg), "Done")
    closed(pg)


def listed(pg, project):
    # A phone's list has no button to remove: the project's page does.
    if phone:
        return pg.locator("[data-settings-page-scroll]").get_by_text(project, exact=True)
    return pg.get_by_role("button", name=f"Remove {project}", exact=True)


def trash(pg, project):
    goto(pg, "/settings/projects")
    listed(pg, project).click()
    if phone:
        press(pg, "Remove project")
    return pg.locator("[data-slot=alert-dialog-popup]")


def removal(pg):
    # The one the run before made, if it ran.
    goto(pg, "/settings/projects")
    listed(pg, "Notes").wait_for(timeout=60000)
    if listed(pg, "Extra").count():
        d = trash(pg, "Extra")
        press(d, "Remove")
        expect(d).to_have_count(0)
        goto(pg, "/settings/projects")
        listed(pg, "Notes").wait_for(timeout=60000)
        expect(listed(pg, "Extra")).to_have_count(0)
    # Not the last one of its sandbox: nothing to ask about it.
    d = trash(pg, "Notes")
    expect(d).to_contain_text('"Notes"')
    expect(d).not_to_contain_text("Delete the sandbox")
    expect(d).to_contain_text("Its threads are deleted from Agents. The files stay.")
    expect(d).not_to_contain_text("Path:")
    expect(d).not_to_contain_text("Environment")
    look(pg, "remove-project")
    press(d, "Remove")
    expect(d).to_have_count(0)
    d = trash(pg, "Web shop")
    tick = d.get_by_role("checkbox")
    expect(tick).to_be_checked()
    expect(d).to_contain_text("Delete the sandbox too")
    expect(d).to_contain_text("a has no other project here. Paseo may still list some.")
    look(pg, "remove-last-project")
    press(d, "Remove")
    # The sandbox is deleted once the project is gone: the page stays until then.
    until(pg, "the deletion", lambda: any("DELETE /.kaw/api/v1/workspaces/a 202" in x for x in get_changes(pg)))
    goto(pg, "/settings/sandboxes")
    expect(pg.locator('[data-kept="a"]')).to_be_visible(timeout=60000)
    expect(card(pg, "a")).to_have_count(0)


def several(pg):
    goto(pg, "/settings/sandboxes")
    expect(card(pg, "a")).to_contain_text("Web shop", timeout=60000)
    expect(card(pg, "b")).to_contain_text("Garden planner", timeout=60000)
    expect(pg.locator("[data-kept]")).to_have_count(2)
    expect(card(pg, "a")).to_contain_text("Model costs: $0.42 of $10.00")
    expect(card(pg, "off")).to_contain_text("Waiting for room")
    expect(card(pg, "off")).to_contain_text("There is no memory left to start this sandbox")
    look(pg, "sandboxes")
    press(card(pg, "b"), "Delete")
    expect(dialog(pg).get_by_test_id("kaw-delete-projects")).to_contain_text("Garden planner")
    look(pg, "delete")
    press(dialog(pg), "Cancel")
    goto(pg, "/settings/accounts")
    expect(pg.locator("li[data-account]")).to_have_count(3)
    expect(pg.locator("li[data-git-account]")).to_have_count(3)
    look(pg, "accounts")
    # Unticked, the sandbox stays.
    d = trash(pg, "Recipes")
    press(d, "Remove")
    expect(d).to_have_count(0)
    d = trash(pg, "Garden planner")
    d.get_by_role("checkbox").click()
    expect(d.get_by_role("checkbox")).not_to_be_checked()
    look(pg, "remove-unticked")
    press(d, "Remove")
    expect(d).to_have_count(0)
    goto(pg, "/settings/sandboxes")
    expect(card(pg, "b")).to_contain_text("No projects yet.", timeout=60000)
    assert box(pg, "b"), "the sandbox is gone"


OUTDATED = "This sandbox is from before this interface. Restart it once to use it here."


def outdated(pg):
    goto(pg, "/")
    expect(pg.get_by_text("No sandbox is connected")).to_be_visible(timeout=90000)
    # Only once it has had the time to answer.
    row = pg.locator('[data-outdated="old"]')
    expect(row).to_contain_text(OUTDATED, timeout=60000)
    shot(pg, "home")
    # Silent, but not said to be from before: it is starting, as far as anyone knows.
    expect(pg.locator('[data-outdated="silent"]')).to_have_count(0)
    goto(pg, "/settings/sandboxes")
    expect(card(pg, "silent")).to_contain_text("Waiting for the interface in the sandbox.")
    expect(card(pg, "silent").get_by_role("button", name="Restart")).to_have_count(0)
    card_ = card(pg, "old")
    expect(card_).to_contain_text(OUTDATED, timeout=60000)
    look(pg, "sandboxes")
    goto(pg, "/")
    press(pg.locator('[data-outdated="old"]'), "Restart")
    expect(dialog(pg)).to_contain_text("A running answer ends")
    look(pg, "restart")
    press(dialog(pg), "Restart")
    closed(pg)
    expect(row.get_by_role("button")).to_have_text("Restarting…")
    shot(pg, "restarting")
    # Stopped, waited for, and started again.
    until(pg, "the two changes", lambda: sum("PATCH /.kaw/api/v1/workspaces/old 200" in x for x in get_changes(pg)) == 2)
    until(pg, "the sandbox", lambda: box(pg, "old")["phase"] == "Running")


def get_changes(pg):
    return pg.evaluate("fetch('/_changes').then(r => r.json())")


def say(pg, name, state="", code="", text=""):
    assert pg.context.request.get(f"{APP}/_say", params=dict(name=name, state=state, code=code, text=text)).ok


def open_new(pg):
    goto(pg, "/settings/projects")
    expect(pg.get_by_role("button", name="Add project")).to_have_count(0)
    pg.locator("[data-settings-page-scroll]").get_by_role("button", name="New project").click()
    expect(dialog(pg)).to_contain_text("New project")
    return dialog(pg)


def sidebar_row(pg, name):
    goto(pg, "/")
    pg.wait_for_timeout(1500)
    if phone:
        pg.locator('[aria-label="Toggle main sidebar"], [aria-label="Show sidebar"]').locator("visible=true").first.click()
    row = pg.locator(f'[data-asked="{name}"]').last
    expect(row).to_be_visible(timeout=60000)
    return row


def projects(pg):
    d = open_new(pg)
    expect(d.get_by_role("button", name="Create project")).to_be_disabled()
    d.get_by_label("Name").fill("Blog")
    expect(d.get_by_test_id("kaw-destination")).to_have_text("It gets its own sandbox, called blog.")
    look(pg, "new-empty")
    press(d, "Create project")
    row = dialog(pg).locator('[data-asked="Blog"]')
    expect(row).to_be_visible()
    look(pg, "setting-up")
    assert box(pg, "blog")["projects"][0]["kind"] == "folder"
    press(dialog(pg).locator('[data-slot=dialog-footer]'), "Close")
    closed(pg)
    row = sidebar_row(pg, "Blog")
    look(pg, "sidebar")
    say(pg, "blog", "working")
    expect(row).to_contain_text("Setting up…")
    say(pg, "blog", "failed", "other", "<img src=x> fatal: boom")
    expect(row).to_contain_text("The project couldn't be created.")
    expect(row).to_contain_text("<img src=x> fatal: boom")
    shot(pg, "failed-other")
    say(pg, "blog")
    press(row, "Try again")
    expect(row).not_to_contain_text("couldn't be created")
    say(pg, "blog", "failed", "exists")
    expect(row).to_contain_text("blog already has a folder named blog")
    expect(row.get_by_role("button", name="Use that folder")).to_be_visible()
    say(pg, "blog")
    press(row, "Take Blog off the list")
    expect(pg.locator('[data-asked="Blog"]')).to_have_count(0)

    d = open_new(pg)
    press(d, "Git")
    d.get_by_label("Repository").fill("web")
    d.get_by_text("example/web-shop", exact=True).click()
    expect(d.get_by_role("combobox", name="Git account")).to_contain_text("alice-hub")
    expect(d.get_by_test_id("kaw-destination")).to_contain_text("It gets its own sandbox, called web-shop, which can use alice-hub on github.com.")
    d.get_by_label("Repository").fill("git@github.com:example/secret-shop.git")
    expect(d.get_by_test_id("kaw-https")).to_have_text("It is copied from https://github.com/example/secret-shop.git.")
    expect(d.get_by_test_id("kaw-look")).to_contain_text("private or doesn't exist")
    d.get_by_role("button", name="More options").click()
    d.get_by_label("Branch").fill("dev")
    look(pg, "new-git")
    press(d, "Create project")
    expect(dialog(pg).locator('[data-asked="secret-shop"]')).to_be_visible()
    made = box(pg, "secret-shop")
    assert made["projects"][0]["url"] == "https://github.com/example/secret-shop.git" and len(made["gitAccounts"]) == 1, made
    say(pg, "secret-shop", "failed", "signin")
    expect(dialog(pg)).to_contain_text("needs an account on github.com", timeout=30000)
    look(pg, "failed-signin")
    say(pg, "secret-shop")
    press(dialog(pg), "Try again")
    expect(dialog(pg)).not_to_contain_text("needs an account")
    say(pg, "secret-shop", "restart")
    expect(dialog(pg)).to_contain_text("Stop and start it once.")
    look(pg, "needs-restart")
    press(dialog(pg).locator('[data-slot=dialog-footer]'), "Close")

    # Into a sandbox there is.
    d = open_new(pg)
    d.get_by_label("Name").fill("Web shop")
    d.get_by_role("button", name="More options").click()
    choose(pg, d, "Sandbox", "a")
    expect(d.get_by_test_id("kaw-destination")).to_contain_text("It goes into the sandbox a.")
    press(d, "Create project")
    expect(d.get_by_test_id("kaw-dialog-error")).to_have_text("a already has a project named Web shop. Choose another name or another sandbox.")
    look(pg, "new-taken")
    d.get_by_label("Name").fill("Extra")
    press(d, "Create project")
    expect(dialog(pg).locator('[data-asked="Extra"]')).to_be_visible()
    say(pg, "a", "working")
    expect(dialog(pg)).to_contain_text("Setting up…", timeout=30000)
    # The test now puts the project into the sandbox, as its helper does.
    open("/tmp/shots/.asked", "w").close()
    say(pg, "a", "done")
    expect(dialog(pg)).to_contain_text("Extra is in a.", timeout=120000)
    until(pg, "the request to be taken off", lambda: not box(pg, "a")["projects"])
    look(pg, "ready")
    press(dialog(pg), "Start a chat")
    closed(pg)
    expect(pg.get_by_text("What should we build").locator("visible=true").first).to_be_visible()
    shot(pg, "new-chat")


with sync_playwright() as p:
    browser = p.chromium.launch(args=["--ignore-certificate-errors"])
    how = dict(viewport={"width": 390, "height": 844}, is_mobile=True, has_touch=True) if phone else dict(viewport={"width": 1400, "height": 900})
    c = browser.new_context(ignore_https_errors=True, **how)
    assert c.request.get(APP + "/login").ok
    seed = {"empty": "none", "nobody": "none", "outdated": "none", "projects": "one", "setup": "none"}.get(scenario, scenario)
    assert c.request.get(f"{APP}/_seed?as={seed}").ok
    pg = c.new_page()
    # The browser's own boxes never appear (R6).
    boxes = []
    pg.on("dialog", lambda d: (boxes.append(d.message), d.dismiss()))
    errors = []
    pg.on("pageerror", lambda e: errors.append(str(e)[:300]))
    if scenario == "setup":
        import second_ui_setup  # it uses the helpers above
    steps = {"empty": [empty], "nobody": [nobody], "one": [manage, sandboxes, accounts, removal], "several": [several],
             "outdated": [outdated], "projects": [projects], "setup": scenario == "setup" and second_ui_setup.STEPS}[scenario]
    try:
        for step in steps:
            step(pg)
            print(f"ok {device} {scenario} {step.__name__}", flush=True)
    except Exception:
        shot(pg, "failed")
        print(pg.inner_text("body")[:2000])
        print("\n".join(errors))
        raise
    assert not boxes, boxes
