"""Projects and sandboxes apart (docs/research/projects-and-sandboxes.md, section 7), through
Paseo's own "Add project" sheet. Part of test/plugin-ui.py: the helpers are its.

Three stand-in Paseos without any project are the sandboxes "shop-app", "spare" and "solo"; their
git and gh stand in for GitHub (test/plugin-ui.sh)."""
import re
import __main__ as ui
from playwright.sync_api import expect

SHOP = "https://github.com/someone/online-shop.git"
on, shot = ui.on, ui.shot


def run(pg, api):
    api.hosts = {}
    ui.start(pg)
    expect(on(pg, "kaw-new")).to_be_visible()
    first_project(pg, api)
    second_in_the_same_sandbox(pg, api)
    same_name_twice(pg)
    stopped_sandbox(pg, api)
    sandbox_without_project(pg, api)
    private_repository(pg)
    one_repository_in_two_sandboxes(pg)
    remove_one_of_several(pg, api)
    remove_the_last(pg, api)
    delete_with_projects(pg)
    reload_and_other_tabs(pg, api)


def hosts(api, *names):
    """The hosts the home server is to have (test/plugin-ui.sh)."""
    ids = [(n, api.hosts[n]) for n in names]
    at = {ui.notes_id: "notes", ui.shop_id: "shop", ui.vault_id: "vault"}
    workspaces = [{"name": n, "serverID": i, "address": f"{at[i]}:6767"} for n, i in ids]
    with open("/tmp/wanted.tmp", "w") as f:
        ui.json.dump({"workspaces": workspaces}, f)
    ui.os.replace("/tmp/wanted.tmp", "/tmp/wanted.json")


def open_sheet(pg, tab="empty"):
    if pg.viewport_size == ui.DESKTOP:  # on a phone the sidebar is already open
        ui.leave_settings(pg)
    ui.sidebar(pg, "new-project").click()
    ui.sheet(pg)
    on(pg, f"add-project-flow-tab-{tab}").click()


def choose_sandbox(pg, label):
    on(pg, "new-project-sandbox").click()
    pg.get_by_text(label, exact=True).locator("visible=true").last.click()


def paste(pg, url):
    """The address as Paseo takes it: typed, then chosen among the results."""
    on(pg, "add-project-flow-input").fill(url)
    result = pg.locator('[data-testid^="add-project-flow-repository-"]').locator("visible=true").filter(has_text=url.split("/")[-1].removesuffix(".git"))
    expect(result.first).to_be_visible()
    result.first.click()


def submit(pg):
    button = on(pg, "add-project-flow-submit")
    expect(button).to_have_text("Create project")
    expect(button).to_be_in_viewport(ratio=1)
    button.click()


def opened(pg, server_id):
    ui.opened_project(pg, server_id)


def row(pg, server_id, folder):
    return ui.project(pg, f"host:{server_id}:/workspace/{folder}")


def card_rows(pg, sandbox):
    return on(pg, f"kaw-projects-{sandbox}").locator('[data-testid^="kaw-row-"]')


def first_project(pg, api):
    open_sheet(pg)
    # No sandbox yet: a new one, named after the project.
    expect(on(pg, "new-project-sandbox")).to_contain_text("New sandbox")
    on(pg, "new-project-name").fill("Shop App")
    expect(on(pg, "new-project-note")).to_contain_text("It will be called shop-app.")
    shot(pg, "new-project-empty")
    ui.resize(pg, ui.PHONE)
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-new-project-empty")
    ui.resize(pg, ui.DESKTOP)
    on(pg, "new-project-more").click()
    expect(on(pg, "kaw-storage")).to_be_visible()
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "new-project-empty-options")
    submit(pg)
    ui.project_page(pg, re.compile("Starting the sandbox shop-app"))
    expect(ui.setting_up(pg)).to_have_count(1)
    shot(pg, "project-starting")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-project-starting")
    ui.resize(pg, ui.DESKTOP)
    posted = api.sent("POST")[-1][1]
    assert posted["name"] == "shop-app" and "repository" not in posted, posted
    hosts(api, "shop-app")
    opened(pg, api.hosts["shop-app"])
    expect(row(pg, api.hosts["shop-app"], "shop-app")).to_be_visible()
    expect(ui.setting_up(pg)).to_have_count(0)
    shot(pg, "project-first-task")
    ui.open_screen(pg)
    expect(card_rows(pg, "shop-app")).to_have_count(1)


def second_in_the_same_sandbox(pg, api):
    posts = len(api.sent("POST"))
    open_sheet(pg)
    expect(on(pg, "new-project-sandbox")).to_contain_text("shop-app")
    on(pg, "new-project-name").fill("docs")
    submit(pg)
    opened(pg, api.hosts["shop-app"])
    expect(row(pg, api.hosts["shop-app"], "docs")).to_be_visible()

    # A repository and a branch of it, at phone size. Nobody is signed in: an address is pasted.
    ui.resize(pg, ui.PHONE)
    pg.goto(ui.HOME + "/")
    on(pg, "menu-button").first.click(timeout=60000)
    open_sheet(pg, "git")
    on(pg, "add-project-flow-input").fill("shop")
    expect(pg.get_by_text("Paste an address, or sign in to GitHub in a sandbox to search.")).to_be_visible()
    shot(pg, "phone-git-signed-out")
    paste(pg, SHOP)
    on(pg, "new-project-more").click()
    on(pg, "new-project-branch").fill("next")
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-git-branch")
    submit(pg)
    # It opens by itself only when the branch was there.
    opened(pg, api.hosts["shop-app"])
    ui.resize(pg, ui.DESKTOP)
    assert len(api.sent("POST")) == posts, api.sent("POST")
    ui.open_screen(pg)
    expect(card_rows(pg, "shop-app")).to_have_count(3)
    shot(pg, "sandboxes-three-projects")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-sandboxes")
    ui.resize(pg, ui.DESKTOP)


def same_name_twice(pg):
    open_sheet(pg)
    on(pg, "new-project-name").fill("Shop App")
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_have_text(
        "shop-app already has a project named Shop App. Choose another name or another sandbox.")
    shot(pg, "new-project-name-taken")
    ui.close_sheet(pg)


def stopped_sandbox(pg, api):
    sid = api.hosts["shop-app"]
    ui.open_screen(pg)
    ui.act(pg, "stop", "shop-app")
    ui.touch(ui_host(sid), "pause")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-state-shop-app")).to_have_text("Stopped", timeout=40000)
    expect(card_rows(pg, "shop-app")).to_have_count(3)
    shot(pg, "sandboxes-stopped")
    open_sheet(pg)
    # A name it has already is refused before it is started for nothing.
    patches = len(api.sent("PATCH"))
    on(pg, "new-project-name").fill("Shop App")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_contain_text("shop-app already has a project named Shop App.")
    assert len(api.sent("PATCH")) == patches, api.sent("PATCH")
    on(pg, "new-project-name").fill("later")
    shot(pg, "new-project-stopped-sandbox")
    submit(pg)
    ui.project_page(pg, re.compile("Starting the sandbox shop-app"))
    assert api.sent("PATCH")[-1] == ("workspaces/shop-app", {"powerState": "On"}), api.sent("PATCH")
    ui.touch(ui_host(sid), "unpause")
    opened(pg, sid)
    expect(row(pg, sid, "later")).to_be_visible()


def ui_host(server_id):
    return {ui.notes_id: "notes", ui.shop_id: "shop", ui.vault_id: "vault"}[server_id]


def sandbox_without_project(pg, api):
    ui.open_screen(pg)
    on(pg, "kaw-new").click()
    on(pg, "kaw-name").locator("input").fill("spare")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    hosts(api, "shop-app", "spare")
    expect(on(pg, "kaw-state-spare")).to_have_text("Running", timeout=40000)
    expect(on(pg, "kaw-projects-spare")).to_contain_text("No projects yet")
    rows = ui.rows(pg).count()
    ui.act(pg, "signin-github", "spare")
    on(pg, "kaw-confirm").dblclick()
    expect(on(pg, "kaw-device-code")).to_have_text("ABCD-1234", timeout=30000)
    ui.touch(ui_host(api.hosts["spare"]), "approve")
    expect(on(pg, "kaw-signin-status")).to_have_text("You are signed in to GitHub in spare.", timeout=30000)
    on(pg, "kaw-signin-done").click()
    ui.stays(pg)
    expect(ui.rows(pg)).to_have_count(rows)
    expect(ui.setting_up(pg)).to_have_count(0)
    shot(pg, "sandboxes-without-project")

    # Now there is a sandbox to search GitHub in.
    open_sheet(pg, "git")
    on(pg, "add-project-flow-input").fill("shop")
    expect(pg.get_by_text("someone/online-shop").locator("visible=true").first).to_be_visible(timeout=30000)
    shot(pg, "new-project-git-results")
    choose_sandbox(pg, "New sandbox")
    on(pg, "new-project-more").click()
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "new-project-git-new-sandbox")
    ui.resize(pg, ui.PHONE)
    # The sheet is built anew, with the options closed.
    if not on(pg, "kaw-storage").count():
        on(pg, "new-project-more").click()
    expect(on(pg, "kaw-storage")).to_be_visible()
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-new-project-git-new-sandbox")
    ui.resize(pg, ui.DESKTOP)
    ui.close_sheet(pg)


def private_repository(pg):
    open_sheet(pg, "git")
    paste(pg, "https://github.com/someone/private-app.git")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    text = "The code couldn't be copied. If the repository is private, sign in to GitHub in shop-app."
    expect(on(pg, "kaw-project-status")).to_have_text(text, timeout=60000)
    shot(pg, "project-private")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-project-private")
    ui.resize(pg, ui.DESKTOP)
    on(pg, "kaw-project-retry").click()
    expect(on(pg, "kaw-project-status")).to_have_text(text, timeout=60000)
    on(pg, "kaw-project-signin").click()
    on(pg, "kaw-confirm").dblclick()
    expect(on(pg, "kaw-device-code")).to_have_text("ABCD-1234", timeout=30000)
    ui.touch("notes", "approve")
    expect(on(pg, "kaw-signin-status")).to_have_text("You are signed in to GitHub in shop-app.", timeout=30000)
    on(pg, "kaw-signin-done").click()
    # It goes on by itself.
    opened(pg, ui.notes_id)
    expect(ui.project(pg, "remote:github.com/someone/private-app")).to_be_visible()


def one_repository_in_two_sandboxes(pg):
    open_sheet(pg, "git")
    paste(pg, SHOP)
    choose_sandbox(pg, "spare")
    submit(pg)
    opened(pg, ui.shop_id)
    key = "remote:github.com/someone/online-shop"
    expect(ui.project(pg, key)).to_have_count(1)
    on(pg, "host-picker-trigger").click()
    for server_id in (ui.notes_id, ui.shop_id):
        expect(pg.get_by_test_id(f"new-workspace-host-picker-option-{server_id}")).to_be_visible()
    shot(pg, "new-workspace-two-sandboxes")
    pg.keyboard.press("Escape")
    asked = ui.remove_confirmation(pg, key)
    assert re.search(r"It is in 2 sandboxes: (shop-app, spare|spare, shop-app)\.", asked), asked


def remove(pg, key):
    asked = ui.remove_confirmation(pg, key, accept=True)
    assert "Its chats don't come back if you add it again." in asked, asked
    expect(ui.project(pg, key)).to_have_count(0, timeout=30000)


def stock_confirmation(pg, name):
    """What Paseo itself asks, in the sandbox's own web app: the "before" of our two sentences."""
    original = pg.context.new_page()
    original.goto("http://notes:6767/")
    skip = original.get_by_text("Skip setup").first
    project = original.locator('[data-testid^="sidebar-project-row-"]').filter(has_text=name)
    expect(skip.or_(project).first).to_be_visible(timeout=60000)
    original.wait_for_timeout(3000)
    if skip.is_visible():
        skip.click()

    def choose():
        project.click(button="right")
        original.locator('[data-testid^="sidebar-project-menu-remove-"]').click()

    assert "don't come back" not in ui.confirmation(original, choose)
    original.close()


def remove_one_of_several(pg, api):
    sid = api.hosts["shop-app"]
    stock_confirmation(pg, "docs")
    remove(pg, f"host:{sid}:/workspace/docs")
    pg.wait_for_timeout(3000)
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    ui.open_screen(pg)
    expect(on(pg, "kaw-row-docs")).to_have_count(0, timeout=40000)
    # The folder is still there.
    open_sheet(pg)
    on(pg, "new-project-name").fill("docs")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    expect(on(pg, "kaw-project-status")).to_have_text("shop-app already has a folder named docs, maybe from a project you removed.", timeout=60000)
    shot(pg, "project-folder-there")
    on(pg, "kaw-project-use").click()
    opened(pg, sid)
    expect(row(pg, sid, "docs")).to_be_visible()


def remove_the_last(pg, api):
    open_sheet(pg)
    on(pg, "new-project-name").fill("solo")
    choose_sandbox(pg, "New sandbox")
    submit(pg)
    ui.project_page(pg, re.compile("Starting the sandbox solo"))
    hosts(api, "shop-app", "spare", "solo")
    sid = api.hosts["solo"]
    opened(pg, sid)
    remove(pg, f"host:{sid}:/workspace/solo")
    expect(pg.get_by_text("Delete the sandbox too?")).to_be_visible(timeout=30000)
    shot(pg, "last-project")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-last-project")
    ui.resize(pg, ui.DESKTOP)
    on(pg, "kaw-cancel").click()
    ui.open_screen(pg)
    expect(on(pg, "kaw-projects-solo")).to_contain_text("No projects yet", timeout=40000)

    open_sheet(pg)
    on(pg, "new-project-name").fill("again")
    choose_sandbox(pg, "solo")
    submit(pg)
    opened(pg, sid)
    remove(pg, f"host:{sid}:/workspace/again")
    expect(pg.get_by_text("Delete the sandbox too?")).to_be_visible(timeout=30000)
    on(pg, "kaw-confirm").click()
    ui.open_screen(pg)
    assert api.sent("DELETE")[-1] == ("workspaces/solo", None), api.sent("DELETE")
    expect(on(pg, "kaw-state-solo")).to_have_text("Deleting…")
    hosts(api, "shop-app", "spare")
    del api.workspaces["solo"]


def delete_with_projects(pg):
    ui.open_screen(pg)
    ui.act(pg, "delete", "shop-app")
    going = on(pg, "kaw-delete-projects")
    for name in ("Shop App", "docs", "later"):
        expect(going).to_contain_text(name)
    shot(pg, "delete-with-projects")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-delete-with-projects")
    ui.resize(pg, ui.DESKTOP)
    on(pg, "kaw-cancel").click()


def reload_and_other_tabs(pg, api):
    """The home server goes on with a project whoever looks, and nobody at all."""
    sandbox = ui_host(api.hosts["spare"])
    open_sheet(pg, "git")
    paste(pg, "https://github.com/someone/slow.git")
    choose_sandbox(pg, "spare")
    submit(pg)
    expect(on(pg, "kaw-project-status")).to_have_text("Copying the code…", timeout=60000)
    at = pg.url
    # What is still being set up holds its name too.
    open_sheet(pg)
    on(pg, "new-project-name").fill("slow")
    choose_sandbox(pg, "spare")
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_contain_text("spare already has a project named slow.")
    ui.close_sheet(pg)
    pg.reload()
    expect(on(pg, "kaw-project-status")).to_have_text("Copying the code…", timeout=60000)
    expect(ui.setting_up(pg)).to_have_count(1)
    other = pg.context.new_page()
    other.goto(at)
    expect(on(other, "kaw-project-status")).to_have_text("Copying the code…", timeout=60000)
    expect(ui.setting_up(other)).to_have_count(1)
    other.close()
    # A browser that never was here.
    # (Its terminals are not looked at, so it needs none of the first one's scripts.)
    browser = ui.playwright.chromium.launch(args=ui.ARGS)
    fresh = browser.new_context(viewport=ui.DESKTOP, service_workers="block")
    fresh.route("**/.kaw/api/v1/**", api.handle)
    page = fresh.new_page()
    ui.start(page)
    expect(ui.setting_up(page)).to_have_count(1, timeout=60000)
    browser.close()
    # Away altogether: it finishes without anybody.
    pg.goto("about:blank")
    ui.touch(sandbox, "go")
    pg.wait_for_timeout(15000)
    pg.goto(ui.HOME + "/")
    expect(ui.project(pg, "remote:github.com/someone/slow")).to_be_visible(timeout=60000)
    expect(ui.setting_up(pg)).to_have_count(0)
    shot(pg, "finished-while-away")
