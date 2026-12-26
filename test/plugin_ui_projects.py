"""Projects and sandboxes apart (docs/research/projects-and-sandboxes.md, section 7), through
Paseo's own "Add project" sheet. Part of test/plugin-ui.py: the helpers are its.

Three stand-in Paseos without any project are the sandboxes "shop-app", "spare" and "solo"; their
git and gh stand in for GitHub (test/plugin-ui.sh). The computer run goes through all flows, the
phone run clicks through flows 1, 2 and 7 at a phone's size."""
import re
import time
import __main__ as ui
from playwright.sync_api import TimeoutError, expect

SHOP = "https://github.com/someone/online-shop.git"
on, shot = ui.on, ui.shot


phone = False
RESTORED = "srv_restored0001"  # the server ID shop-app has after its restore


def run(pg, api, on_a_phone):
    global phone
    phone = on_a_phone
    api.hosts = {}
    size(pg)
    ui.start(pg)
    expect(on(pg, "kaw-new")).to_be_visible()
    first_project(pg, api)
    technical_error(pg, api)
    refused_after_creating(pg, api)
    second_in_the_same_sandbox(pg, api)
    if not phone:
        same_name_twice(pg)
        stopped_sandbox(pg, api)
        sandbox_without_project(pg, api)
        private_repository(pg, api)
        one_repository_in_two_sandboxes(pg)
        remove_one_of_several(pg, api)
    remove_the_last(pg, api)
    if not phone:
        delete_and_restore(pg, api)
        reload_and_other_tabs(pg, api)
    typed_servers(pg, api)
    git_accounts(pg, api)


def size(pg):
    ui.resize(pg, ui.PHONE if phone else ui.DESKTOP)


def on_a_phone_too(pg, name, check=None):
    """A picture at a phone's size; the phone run takes its own of everything."""
    if phone:
        return
    ui.resize(pg, ui.PHONE)
    if check:
        check()
    shot(pg, f"phone-{name}")
    ui.resize(pg, ui.DESKTOP)


def lined_up(pg):
    """The address field and the button beside it: one height, one line."""
    field = on(pg, "kaw-git-address").locator("input").bounding_box()
    button = on(pg, "kaw-git-open").bounding_box()
    assert (round(field["y"]), round(field["height"])) == (round(button["y"]), round(button["height"])), (field, button)


def look(pg, name):
    shot(pg, f"clicked-phone-{name}" if phone else name)


def open_sidebar(pg):
    """On a phone it is behind the menu button, which the plugin's screens don't have. Loaded anew,
    so that a sidebar still sliding shut isn't taken for an open one."""
    if phone:
        pg.goto(ui.HOME + "/")
        on(pg, "menu-button").first.click(timeout=60000)
        expect(ui.sidebar(pg, "new-project")).to_be_visible()


def close_sidebar(pg):
    if phone:
        pg.goto(ui.HOME + "/")


def in_sidebar(pg, locator):
    open_sidebar(pg)
    expect(locator).to_have_count(1, timeout=60000)
    close_sidebar(pg)


def to_sandboxes(pg):
    if not phone:
        return ui.open_screen(pg)
    if not on(pg, "kaw-new").count():
        open_sidebar(pg)
        on(pg, "sidebar-more").click()
        ui.sidebar(pg, "workspaces").click()
        expect(on(pg, "kaw-new")).to_be_visible()


def hosts(api, *names):
    """The hosts the home server is to have (test/plugin-ui.sh)."""
    ids = [(n, api.hosts[n]) for n in names]
    workspaces = [{"name": n, "serverID": i, "address": f"{ui_host(i)}:6767"} for n, i in ids]
    with open("/tmp/wanted.tmp", "w") as f:
        ui.json.dump({"workspaces": workspaces}, f)
    ui.os.replace("/tmp/wanted.tmp", "/tmp/wanted.json")


def open_sheet(pg, tab="empty"):
    # Before the first project, a phone has the page's own button.
    if phone and on(pg, "kaw-new-project").count():
        on(pg, "kaw-new-project").click()
    else:
        if phone:
            open_sidebar(pg)
        else:
            ui.leave_settings(pg)
        ui.sidebar(pg, "new-project").click()
    ui.sheet(pg)
    on(pg, f"add-project-flow-tab-{tab}").click()


def more_options(pg):
    """Opens "More options", where the sandbox is chosen, if it isn't open."""
    more = on(pg, "new-project-more")
    expect(more).to_be_visible()
    if more.inner_text() == "More options":
        more.click()


def default_is_new(pg, name):
    """Nothing is proposed: no choice to be seen, and the line says what happens."""
    expect(on(pg, "new-project-more")).to_have_text("More options")
    expect(on(pg, "new-project-sandbox")).to_have_count(0)
    expect(on(pg, "new-project-note")).to_have_text(f"It gets its own sandbox, called {name}.")


def add_on_card(pg, sandbox):
    """"Add project" on a sandbox's card: that one is chosen, and it shows."""
    to_sandboxes(pg)
    on(pg, f"kaw-add-{sandbox}").click()
    ui.sheet(pg)
    expect(on(pg, "new-project-more")).to_have_text("Fewer options")
    expect(on(pg, "new-project-sandbox")).to_contain_text(sandbox)
    expect(on(pg, "new-project-note")).to_contain_text(f"It goes into the sandbox {sandbox}.")


def choose_sandbox(pg, label):
    more_options(pg)
    on(pg, "new-project-sandbox").click()
    # The page and the sheet behind the list can say the same: the row is the one that takes a click.
    found = pg.get_by_text(label, exact=True).locator("visible=true")
    end = time.time() + 30
    while time.time() < end:
        for i in reversed(range(found.count())):
            try:
                # Long enough for a slow run: a click given up on can still land, and the next
                # one would open the list again.
                found.nth(i).click(timeout=5000)
            except TimeoutError:
                continue
            return expect(on(pg, "new-project-sandbox")).to_contain_text(label)
        pg.wait_for_timeout(200)
    raise AssertionError(f"no {label} to choose")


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
    # Ours is Paseo's button: the same shape and colour as the one in Paseo's sheet.
    ui.button_shape(pg, "kaw-new-project")
    primary = ui.background(on(pg, "kaw-new-project"))
    open_sheet(pg)
    assert ui.background(on(pg, "add-project-flow-submit")) == primary, primary
    # A new sandbox, named after the project.
    on(pg, "new-project-name").fill("Shop App")
    default_is_new(pg, "shop-app")
    look(pg, "new-project-empty")
    on_a_phone_too(pg, "new-project-empty", lambda: expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1))
    on(pg, "new-project-more").click()
    expect(on(pg, "new-project-sandbox")).to_contain_text("New sandbox")
    expect(on(pg, "kaw-storage")).to_be_visible()
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    look(pg, "new-project-empty-options")
    expect(on(pg, "new-project-more")).to_have_text("Fewer options")
    submit(pg)
    ui.project_page(pg, re.compile("Starting the sandbox shop-app"))
    look(pg, "project-starting")
    on_a_phone_too(pg, "project-starting")
    # Without any project yet a phone's pages have no menu button.
    if not phone:
        in_sidebar(pg, ui.setting_up(pg))
    posted = api.sent("POST")[-1][1]
    assert posted["name"] == "shop-app" and "repository" not in posted, posted
    hosts(api, "shop-app")
    opened(pg, api.hosts["shop-app"])
    look(pg, "project-first-task")
    in_sidebar(pg, row(pg, api.hosts["shop-app"], "shop-app"))
    expect(ui.setting_up(pg)).to_have_count(0)
    to_sandboxes(pg)
    expect(card_rows(pg, "shop-app")).to_have_count(1)


def second_in_the_same_sandbox(pg, api):
    posts = len(api.sent("POST"))
    # The one just used isn't proposed.
    open_sheet(pg)
    on(pg, "new-project-name").fill("docs")
    default_is_new(pg, "docs")
    ui.close_sheet(pg)
    add_on_card(pg, "shop-app")
    on(pg, "new-project-name").fill("docs")
    look(pg, "new-project-existing-sandbox")
    submit(pg)
    opened(pg, api.hosts["shop-app"])
    in_sidebar(pg, row(pg, api.hosts["shop-app"], "docs"))

    # A repository and a branch of it, clicked at a phone's size. There are no accounts here: an
    # address is pasted.
    ui.resize(pg, ui.PHONE)
    pg.goto(ui.HOME + "/")
    on(pg, "menu-button").first.click(timeout=60000)
    ui.sidebar(pg, "new-project").click()
    ui.sheet(pg)
    on(pg, "add-project-flow-tab-git").click()
    on(pg, "add-project-flow-input").fill("shop")
    expect(pg.get_by_text("Paste a Git URL or owner/repo")).to_be_visible()
    shot(pg, "phone-git-no-search")
    paste(pg, SHOP)
    default_is_new(pg, "online-shop")
    choose_sandbox(pg, "shop-app")
    on(pg, "new-project-branch").fill("next")
    expect(on(pg, "add-project-flow-submit")).to_be_in_viewport(ratio=1)
    shot(pg, "phone-git-branch")
    submit(pg)
    # It opens by itself only when the branch was there.
    opened(pg, api.hosts["shop-app"])
    size(pg)
    assert len(api.sent("POST")) == posts, api.sent("POST")
    to_sandboxes(pg)
    expect(card_rows(pg, "shop-app")).to_have_count(3)
    look(pg, "sandboxes-three-projects")
    on_a_phone_too(pg, "sandboxes")


def same_name_twice(pg):
    open_sheet(pg)
    on(pg, "new-project-name").fill("Shop App")
    choose_sandbox(pg, "shop-app")
    # The line stays while the choice is hidden.
    on(pg, "new-project-more").click()
    expect(on(pg, "new-project-sandbox")).to_have_count(0)
    expect(on(pg, "new-project-note")).to_contain_text("It goes into the sandbox shop-app.")
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_have_text(
        "shop-app already has a project named Shop App. Choose another name or another sandbox.")
    # What is to be changed comes into view.
    expect(on(pg, "new-project-sandbox")).to_contain_text("shop-app")
    shot(pg, "new-project-name-taken")
    ui.close_sheet(pg)


def address_text(pg, url, text, creatable):
    """What the sheet says under the field about a typed address."""
    paste(pg, url)
    expect(on(pg, "new-project-address")).to_have_text(text)
    button = on(pg, "add-project-flow-submit")
    expect(button).to_be_enabled() if creatable else expect(button).to_be_disabled()


def typed_servers(pg, api):
    """Any public server works by typing its address (ADR 0035): no account, and nobody listed it."""
    prefix = "clicked-phone-" if phone else ""
    open_sheet(pg, "git")
    address_text(
        pg,
        "https://private.example.org/someone/tools.git",
        "private.example.org leads to a private address here, and sandboxes may not connect to those. "
        "If this is your own server, the administrator can allow it: accounts.gitServers in the chart.",
        False,
    )
    # Nothing is said to open for it.
    default_is_new(pg, "tools")
    shot(pg, f"{prefix}new-project-private-address")
    address_text(pg, "https://moved.example.org/someone/tools.git", "This address leads to codeberg.org. Use that one.", False)

    # An SSH form stands for its https address: the field keeps what was typed.
    on(pg, "add-project-flow-input").fill("git@codeberg.org:someone/tools.git")
    expect(pg.get_by_text("https://codeberg.org/someone/tools.git", exact=True).locator("visible=true").first).to_be_visible()
    expect(on(pg, "add-project-flow-input")).to_have_value("git@codeberg.org:someone/tools.git")
    expect(on(pg, "new-project-address")).to_have_text("It is copied from https://codeberg.org/someone/tools.git.")
    shot(pg, f"{prefix}new-project-ssh-form")
    on(pg, "add-project-flow-input").fill("ssh://git@down.example.org:2222/someone/tools.git")
    expect(on(pg, "new-project-address")).to_have_text("down.example.org only seems to offer SSH. Sandboxes connect over https.")

    # The one line says what is opened, without "More options", also for a new sandbox.
    paste(pg, "https://codeberg.org/someone/tools.git")
    note = on(pg, "new-project-note")
    expect(note).to_have_text("It gets its own sandbox, called tools. Its agents will be able to connect to codeberg.org.")
    expect(on(pg, "new-project-more")).to_have_text("More options")
    expect(on(pg, "new-project-address")).to_have_count(0)
    shot(pg, f"{prefix}new-project-typed-server")
    on_a_phone_too(pg, "new-project-typed-server")

    # Into a sandbox that runs: it goes on by itself while the sandbox's proxy is replaced.
    choose_sandbox(pg, "shop-app")
    on(pg, "new-project-more").click()
    expect(note).to_have_text("It goes into the sandbox shop-app. Its agents will be able to connect to codeberg.org.")
    shot(pg, f"{prefix}new-project-typed-server-existing")
    on_a_phone_too(pg, "new-project-typed-server-existing")
    submit(pg)
    sid = api.hosts["shop-app"]
    opened(pg, sid)
    assert api.sent("PATCH")[-1] == ("workspaces/shop-app", {"gitServers": ["codeberg.org"]}), api.sent("PATCH")
    in_sidebar(pg, ui.project(pg, "remote:codeberg.org/someone/tools"))

    # Closed again by somebody else before the copy began: the page offers to open it.
    api.closes = "git.example.net"
    open_sheet(pg, "git")
    paste(pg, "https://git.example.net/someone/library.git")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    expect(on(pg, "kaw-project-status")).to_have_text("shop-app may not connect to git.example.net yet.", timeout=60000)
    allow = on(pg, "kaw-project-allow")
    expect(allow).to_have_text("Open git.example.net and try again")
    shot(pg, f"{prefix}project-blocked")
    on_a_phone_too(pg, "project-blocked")
    allow.click()
    opened(pg, sid)
    in_sidebar(pg, ui.project(pg, "remote:git.example.net/someone/library"))

    # A server that is open and doesn't answer.
    api.workspaces["shop-app"]["gitServers"] = sorted([*api.workspaces["shop-app"]["gitServers"], "down.example.org"])
    open_sheet(pg, "git")
    paste(pg, "https://down.example.org/someone/tools2.git")
    expect(on(pg, "new-project-address")).to_have_text("down.example.org can't be reached.")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    expect(on(pg, "kaw-project-status")).to_have_text("down.example.org can't be reached.", timeout=60000)
    shot(pg, f"{prefix}project-unreachable")
    on(pg, "kaw-project-remove").click()

    # Access lists what was opened, closes it and opens another by its address.
    to_sandboxes(pg)
    ui.act(pg, "access", "shop-app")
    expect(on(pg, "kaw-git-server-codeberg.org")).to_be_visible()
    shot(pg, f"{prefix}access-git-servers")
    lined_up(pg)
    on_a_phone_too(pg, "access-git-servers", lambda: lined_up(pg))
    on(pg, "kaw-git-close-codeberg.org").click()
    on(pg, "kaw-git-address").locator("input").fill("http://gitlab.com/someone/x.git")
    on(pg, "kaw-git-open").click()
    expect(on(pg, "kaw-git-error")).to_have_text("Use the address that starts with https://")
    on(pg, "kaw-git-address").locator("input").fill("git@gitlab.com:someone/x.git")
    on(pg, "kaw-git-open").click()
    expect(on(pg, "kaw-git-server-gitlab.com")).to_be_visible()
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    method, (path, body) = "PATCH", api.sent("PATCH")[-1]
    assert path == "workspaces/shop-app" and body == {"gitServers": ["down.example.org", "git.example.net", "gitlab.com"]}, (method, path, body)


def technical_error(pg, api):
    """A sandbox is created, and our server half refuses what it is told about it: a sentence, and
    the detail in the console."""
    logged = []
    pg.on("console", lambda m: logged.append(m.text))
    open_sheet(pg)
    on(pg, "new-project-name").fill("broken")
    api.no_server_id = True
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_have_text(
        "The sandbox broken is there, but the project couldn't be added: Something went wrong here. Try again.")
    look(pg, "new-project-technical-error")
    assert any("kaw: a call to the server half failed" in line for line in logged), logged
    api.no_server_id = False
    ui.close_sheet(pg)
    del api.workspaces["broken"]
    del api.hosts["broken"]


def refused_after_creating(pg, api):
    """A sandbox is created and the project refused: the sheet chooses that sandbox, and shows it.
    The new one gets shop-app's stand-in, which has a project of this name already."""
    api.hosts["shop-app-2"] = api.hosts["shop-app"]
    open_sheet(pg)
    on(pg, "new-project-name").fill("Shop App")
    submit(pg)
    expect(on(pg, "add-project-flow-error")).to_contain_text(
        "The sandbox shop-app-2 is there, but the project couldn't be added: ")
    expect(on(pg, "new-project-more")).to_have_text("Fewer options")
    expect(on(pg, "new-project-sandbox")).to_contain_text("shop-app")
    expect(on(pg, "new-project-note")).to_contain_text("It goes into the sandbox shop-app")
    look(pg, "new-project-refused-after-creating")
    ui.close_sheet(pg)
    del api.workspaces["shop-app-2"]
    del api.hosts["shop-app-2"]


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
    return {ui.notes_id: "notes", ui.shop_id: "shop", ui.vault_id: "vault", RESTORED: "notes"}[server_id]


def sandbox_without_project(pg, api):
    ui.open_screen(pg)
    on(pg, "kaw-new").click()
    on(pg, "kaw-name").locator("input").fill("spare")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    hosts(api, "shop-app", "spare")
    expect(on(pg, "kaw-state-spare")).to_have_text("Running", timeout=40000)
    expect(on(pg, "kaw-projects-spare")).to_contain_text("No projects yet")
    ui.stays(pg)
    expect(ui.setting_up(pg)).to_have_count(0)
    shot(pg, "sandboxes-without-project")


def account_field(pg, chosen):
    expect(on(pg, "new-project-account")).to_contain_text(chosen)


def choose_account(pg, label):
    on(pg, "new-project-account").click()
    pg.get_by_text(label, exact=True).locator("visible=true").last.click()


def private_repository(pg, api):
    """A private repository and no account: the address says so, and the failed copy offers one,
    which is added by signing in, given to the sandbox, and the copy goes on by itself."""
    url = "https://github.com/someone/private-app.git"
    api.accounts, api.git, api.sign_in = [], [], True
    open_sheet(pg, "git")
    expect(on(pg, "add-project-flow")).to_contain_text("Add a Git account to search your repositories, or paste an address.")
    expect(on(pg, "new-project-search-help")).to_have_text("Add Git account")
    shot(pg, "new-project-no-account")
    paste(pg, url)
    expect(on(pg, "new-project-address")).to_have_text("This repository is private or doesn't exist. Choose an account on github.com.")
    expect(on(pg, "new-project-address-help")).to_be_visible()
    shot(pg, "new-project-private-no-account")
    choose_sandbox(pg, "shop-app")
    submit(pg)
    text = "The code couldn't be copied. If the repository is private, shop-app needs an account on github.com."
    expect(on(pg, "kaw-project-status")).to_have_text(text, timeout=60000)
    shot(pg, "project-private")
    ui.resize(pg, ui.PHONE)
    shot(pg, "phone-project-private")
    ui.resize(pg, ui.DESKTOP)
    on(pg, "kaw-project-add-account").click()
    on(pg, "kaw-sign-in").click()
    expect(pg.get_by_text("Agents in the sandboxes you choose can then read and change every repository")).to_be_visible()
    shot(pg, "github-intro")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-device-code")).to_have_text("ABCD-1234", timeout=30000)
    shot(pg, "signin-github")
    api.approved = True
    expect(on(pg, "kaw-signin-status")).to_contain_text("Added octo on github.com.", timeout=30000)
    on(pg, "kaw-added-done").click()
    expect(on(pg, "kaw-added-done")).to_have_count(0)
    octo = api.git[0]["id"]
    on(pg, "kaw-project-use-account").click()
    opened(pg, ui.notes_id)
    assert api.sent("PATCH")[-1] == ("workspaces/shop-app", {"gitAccounts": [octo]}), api.sent("PATCH")
    expect(ui.project(pg, "remote:github.com/someone/private-app")).to_be_visible()
    api.sign_in = False
    api.accounts, api.git = None, None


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
    open_sidebar(pg)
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
    hosts(api, *api.hosts)
    sid = api.hosts["solo"]
    opened(pg, sid)
    remove(pg, f"host:{sid}:/workspace/solo")
    expect(pg.get_by_text("Delete the sandbox too?")).to_be_visible(timeout=30000)
    for button in ("kaw-cancel", "kaw-confirm"):
        ui.button_shape(pg, button)
    assert ui.background(on(pg, "kaw-cancel")) != ui.background(on(pg, "kaw-confirm"))
    look(pg, "last-project")
    on_a_phone_too(pg, "last-project")
    on(pg, "kaw-cancel").click()
    to_sandboxes(pg)
    expect(on(pg, "kaw-projects-solo")).to_contain_text("No projects yet", timeout=40000)

    open_sheet(pg)
    on(pg, "new-project-name").fill("again")
    choose_sandbox(pg, "solo")
    submit(pg)
    opened(pg, sid)
    remove(pg, f"host:{sid}:/workspace/again")
    expect(pg.get_by_text("Delete the sandbox too?")).to_be_visible(timeout=30000)
    on(pg, "kaw-confirm").click()
    # On a phone the next step loads the page anew, which would cancel the request.
    expect(pg.get_by_text("Delete the sandbox too?")).to_have_count(0, timeout=30000)
    assert api.sent("DELETE")[-1] == ("workspaces/solo", None), api.sent("DELETE")
    to_sandboxes(pg)
    if not phone:  # loading the page can take longer than the deletion
        expect(on(pg, "kaw-state-solo")).to_have_text("Deleting…")
    expect(on(pg, "kaw-state-solo")).to_have_count(0, timeout=40000)
    del api.hosts["solo"]
    hosts(api, *api.hosts)


def delete_and_restore(pg, api):
    """A sandbox goes with its projects, and comes back from its disk with them and their chats,
    under a new server ID."""
    at = ui_host(api.hosts["shop-app"])
    ui.touch(at, "chat")  # a task with a stand-in agent, in "docs"
    to_sandboxes(pg)
    names = ("Shop App", "docs", "later")
    ui.act(pg, "delete", "shop-app")
    for name in names:
        expect(on(pg, "kaw-delete-projects")).to_contain_text(name)
    look(pg, "delete-with-projects")
    on_a_phone_too(pg, "delete-with-projects")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-state-shop-app")).to_have_text("Deleting…")
    del api.hosts["shop-app"]
    hosts(api, *api.hosts)
    expect(on(pg, "kaw-kept-shop-app")).to_be_visible(timeout=40000)

    # The same volume, and a new server ID, as a sandbox made anew has.
    api.hosts["shop-app"] = RESTORED
    ui.touch(at, f"id={RESTORED}")
    on(pg, "kaw-kept-restore-shop-app").click()
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-state-shop-app")).to_be_visible()
    hosts(api, *api.hosts)
    expect(on(pg, "kaw-state-shop-app")).to_have_text("Running", timeout=40000)
    for name in names:
        expect(card_rows(pg, "shop-app").filter(has_text=name)).to_be_enabled(timeout=90000)
    look(pg, "restored-with-projects")
    open_sidebar(pg)
    chat = pg.locator(f'[data-testid^="sidebar-workspace-row-{RESTORED}:"]').filter(has_text="kept chat")
    chat.click(timeout=60000)
    expect(pg.get_by_text("Agent says").locator("visible=true")).to_be_visible(timeout=60000)
    look(pg, "restored-chat")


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


def git_accounts(pg, api):
    """Accounts on Git servers: added in the settings, chosen for a sandbox under Access and in
    New project, where a search finds private repositories without any sandbox."""
    prefix = "clicked-phone-" if phone else ""
    api.accounts, api.git, api.sign_in = [], [], True
    api.git_account("github", "https://github.com", "octo", pasted=False)
    # By way of the Sandboxes page, which a phone reaches too. Loaded anew: the accounts were
    # switched on since the page last asked.
    pg.goto(ui.HOME + "/")
    to_sandboxes(pg)
    on(pg, "kaw-to-accounts").click()
    expect(on(pg, "kaw-git-accounts")).to_contain_text("Your sandboxes use only the accounts you choose for them, and never see the token.")
    # Model accounts first, Git accounts below, each with its button and a list or a line.
    expect(on(pg, "kaw-no-accounts")).to_have_text("No model accounts yet.")
    assert on(pg, "kaw-model-accounts").bounding_box()["y"] < on(pg, "kaw-git-accounts").bounding_box()["y"]
    on(pg, "kaw-add-git-account").click()
    # GitHub first, with the button to sign in and the token as the second way.
    expect(on(pg, "kaw-sign-in")).to_be_visible()
    assert on(pg, "kaw-sign-in").bounding_box()["y"] < on(pg, "kaw-paste").bounding_box()["y"]
    shot(pg, f"{prefix}git-add-github")
    on_a_phone_too(pg, "git-add-github")
    on(pg, "kaw-git-other").click()
    on(pg, "kaw-git-server").locator("input").fill("https://plain.example.org")
    on(pg, "kaw-git-token").locator("input").fill("made-up-token")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-git-needs-name")).to_be_visible()
    shot(pg, f"{prefix}git-add-other")
    on_a_phone_too(pg, "git-add-other")
    on(pg, "kaw-git-username").locator("input").fill("carl")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-added")).to_have_text("Added carl on plain.example.org. Choose it for a sandbox under Access, or in New project.")
    on(pg, "kaw-added-done").click()
    on(pg, "kaw-add-git-account").click()
    on(pg, "kaw-git-other").click()
    on(pg, "kaw-git-server").locator("input").fill("git.example.org")
    on(pg, "kaw-git-token").locator("input").fill("bad-token")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-dialog-error")).to_have_text("Git.example.org refused this token.")
    on(pg, "kaw-git-token").locator("input").fill("made-up-token")
    on(pg, "kaw-confirm").click()
    on(pg, "kaw-added-done").click()
    octo, carl, ann = api.git
    expect(on(pg, f"kaw-git-account-{ann['id']}")).to_contain_text("ann on git.example.org")
    expect(on(pg, f"kaw-git-account-{ann['id']}")).to_contain_text("Not used by any sandbox")
    # The next look at the list, after carl is removed, shows that its sign-in ended.
    ann["signInNeeded"] = True
    on(pg, f"kaw-git-remove-{carl['id']}").click()
    expect(pg.get_by_text("The token stays valid until you delete it on plain.example.org.")).to_be_visible()
    shot(pg, f"{prefix}git-remove")
    on(pg, "kaw-confirm").click()
    expect(on(pg, f"kaw-git-account-{carl['id']}")).to_have_count(0)
    expect(on(pg, f"kaw-git-ended-{ann['id']}")).to_have_text("git.example.org ended this sign-in.")
    shot(pg, f"{prefix}git-accounts")
    on_a_phone_too(pg, "git-accounts")
    on(pg, f"kaw-git-key-{ann['id']}").click()
    on(pg, "kaw-git-token").locator("input").fill("made-up-token")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    expect(on(pg, f"kaw-git-ended-{ann['id']}")).to_have_count(0)

    # Access: a select per server.
    to_sandboxes(pg)
    ui.act(pg, "access", "shop-app")
    on(pg, "kaw-git-account-on-git.example.org").get_by_text("None").click()
    pg.get_by_text("ann", exact=True).locator("visible=true").last.click()
    shot(pg, f"{prefix}access-git-accounts")
    on_a_phone_too(pg, "access-git-accounts")
    on(pg, "kaw-confirm").click()
    expect(on(pg, "kaw-confirm")).to_have_count(0)
    assert ann["id"] in api.sent("PATCH")[-1][1]["gitAccounts"], api.sent("PATCH")

    # New project: what the accounts find, the one that found it chosen in the open.
    open_sheet(pg, "git")
    expect(on(pg, "add-project-flow-input")).to_have_attribute("placeholder", "Search your repositories or paste a Git URL")
    on(pg, "add-project-flow-input").fill("private")
    result = pg.get_by_text("someone/private-app").locator("visible=true").first
    expect(result).to_be_visible(timeout=30000)
    result.click()
    account_field(pg, "octo")
    expect(on(pg, "new-project-note")).to_have_text("It gets its own sandbox, called private-app, which can use octo on github.com.")
    expect(on(pg, "new-project-sandbox")).to_have_count(0)
    shot(pg, f"{prefix}new-project-git-account")
    on_a_phone_too(pg, "new-project-git-account")
    choose_sandbox(pg, "shop-app")
    expect(on(pg, "new-project-note")).to_contain_text("shop-app can't use octo on github.com yet. All projects in shop-app will be able to.")
    expect(on(pg, "add-project-flow-submit")).to_have_text("Allow and create")
    shot(pg, f"{prefix}new-project-allow")
    on_a_phone_too(pg, "new-project-allow")
    ui.close_sheet(pg)

    # Another account on the same server: the sandbox switches.
    api.workspaces["shop-app"]["gitAccounts"] = sorted([ann["id"], octo["id"]])
    second = api.git_account("github", "https://github.com", "second")
    open_sheet(pg, "git")
    on(pg, "add-project-flow-input").fill("private")
    expect(result).to_be_visible(timeout=30000)
    result.click()
    choose_sandbox(pg, "shop-app")
    account_field(pg, "octo")
    choose_account(pg, "second")
    expect(on(pg, "new-project-note")).to_contain_text(
        "shop-app uses octo on github.com. A sandbox has one account per server, so all projects in shop-app switch to second. To keep both, choose New sandbox.")
    expect(on(pg, "add-project-flow-submit")).to_have_text("Switch and create")
    shot(pg, f"{prefix}new-project-switch")
    ui.close_sheet(pg)

    # A private repository on Forgejo, pasted, into a new sandbox: the only account on that server
    # is proposed in the open, can be switched off, and the copy works without another step.
    api.git.remove(second)
    api.workspaces["shop-app"]["gitAccounts"] = []
    open_sheet(pg, "git")
    # The stand-ins are used up: the new sandbox gets shop-app's.
    api.hosts["secret"] = api.hosts["shop-app"]
    paste(pg, "https://git.example.org/someone/secret.git")
    account_field(pg, "ann")
    expect(on(pg, "new-project-note")).to_have_text("It gets its own sandbox, called secret, which can use ann on git.example.org.")
    expect(on(pg, "new-project-address")).to_have_count(0)
    choose_account(pg, "None")
    account_field(pg, "None")
    expect(on(pg, "new-project-address")).to_contain_text("Choose an account on git.example.org.")
    choose_account(pg, "ann")
    shot(pg, f"{prefix}new-project-pasted-private")
    on_a_phone_too(pg, "new-project-pasted-private")
    submit(pg)
    expect(on(pg, "add-project-flow-title")).to_have_count(0, timeout=30000)
    posted = api.sent("POST")[-1][1]
    assert posted["gitAccounts"] == [ann["id"]] and "gitServers" not in posted, posted
    opened(pg, api.hosts["shop-app"])
    api.accounts, api.git, api.sign_in = None, None, False
