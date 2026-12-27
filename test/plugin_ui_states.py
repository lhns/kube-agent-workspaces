"""The interface says what is so: a sandbox that is stopped, the account and model of a chat, and
the list of chats to import, on a computer and a phone. Part of test/plugin-ui.py: the helpers are
its and test/plugin_ui_signins.py's.

The sandbox "notes" has test/claude-standin.js as Claude Code and two accounts for it, and is not
signed in itself."""
import re
import __main__ as ui
from playwright.sync_api import expect
from plugin_ui_signins import both, close_picker, message_box, open_agent, phone_sheet, say, selector, tid

on, shot, touch, resize = ui.on, ui.shot, ui.touch, ui.resize

FIRST, SECOND = "a000000000001", "a000000000002"
ROWS = '[data-testid^="import-session-session-"]'
NOTICE = "sandbox-down"
# claude-opus-5-6 as the sandbox's Paseo shortens it.
SHORTENED = re.compile(r"claude-opus-5(?!-)")


def choose(pg, account):
    open_agent(pg, "claude")
    tid(pg, f"model-account-{account}").click()
    pg.locator(f'[data-testid^="model-row-kaw-claude-{account}-claude-opus"]').click()
    expect(pg.get_by_test_id("model-picker")).to_have_count(0)


def answered(pg, times):
    expect(pg.get_by_text("Done.", exact=True).locator("visible=true")).to_have_count(times, timeout=120000)


def chat(pg):
    choose(pg, FIRST)
    say(pg, "first")
    answered(pg, 1)

    # Another account, inside the chat: a new tab starts with it, not with the one before.
    choose(pg, SECOND)
    expect(selector(pg)).to_contain_text("Work")
    say(pg, "second")
    answered(pg, 2)
    # "Switched from …" opened names both models.
    tid(pg, "provider-switch-marker-toggle").click()
    details = tid(pg, "provider-switch-marker-details")
    expect(details).to_contain_text("claude-opus-5-6")
    expect(details).not_to_contain_text(SHORTENED)
    shot(pg, "states-switched")


def new_tab(pg):
    ui.new_chat(pg)
    expect(selector(pg)).to_contain_text("Work", timeout=30000)
    shot(pg, "states-new-tab")

    def check():
        expect(tid(pg, "agent-controls-account")).to_contain_text("Work")

    phone_sheet(pg, "states-new-tab", check)


def import_chats(pg):
    touch("notes", "history")
    tid(pg, "composer-import-agent-pill").click()
    rows = pg.locator(ROWS)
    expect(rows.filter(has_text="Fix the login page")).to_have_count(1, timeout=60000)
    # Once, though Claude Code has an entry for each account and the provided model, and without
    # the chat that is only the history another was given.
    pg.wait_for_timeout(5000)
    expect(rows).to_have_count(1)
    expect(pg.get_by_text("chat-history-summary")).to_have_count(0)
    both(pg, "states-import")
    rows.first.click()
    expect(pg.get_by_test_id("import-session-sheet")).to_have_count(0, timeout=60000)
    # The sandbox isn't signed in: it opens on the account used last.
    expect(selector(pg)).not_to_contain_text("Sign in", timeout=60000)
    expect(selector(pg)).to_contain_text("Work")
    # Its model was never chosen here: what the sandbox's Paseo reports is the entry's.
    say(pg, "hello")
    answered(pg, 1)
    pg.wait_for_timeout(3000)
    expect(selector(pg)).to_contain_text("claude-opus-5-6")


def platforms(pg):
    """What the platform looks after isn't offered: removing a sandbox's host, and updating the
    agents its image brings."""
    back = pg.url
    pg.goto(f"{ui.HOME}/settings/hosts")
    expect(tid(pg, "client-hosts-card")).to_be_visible(timeout=60000)
    expect(tid(pg, "client-hosts-add-row")).to_have_count(0)
    tid(pg, f"client-host-row-{ui.notes_id}").click()
    expect(tid(pg, "host-page-connections-card")).to_be_visible()
    expect(tid(pg, "client-host-add-route")).to_have_count(0)
    expect(tid(pg, "host-page-remove-host-card")).to_have_count(0)
    both(pg, "states-sandbox-host")
    pg.goto(f"{ui.HOME}/settings/hosts/{ui.notes_id}/providers/claude")
    expect(tid(pg, "provider-installation-version")).to_be_visible(timeout=60000)
    pg.wait_for_timeout(5000)
    expect(pg.get_by_test_id("provider-updates")).to_have_count(0)
    # Nor its switch: the provided model's entry would stay on.
    expect(tid(pg, "provider-detail").get_by_text("Enabled", exact=True)).to_have_count(0)
    shot(pg, "states-provider")
    pg.goto(back)
    expect(message_box(pg)).to_be_visible(timeout=60000)


def providers(pg, api):
    """Settings > Providers: each installed agent once, whatever the accounts, which have a page of
    their own."""
    back, accounts = pg.url, api.accounts
    for count, name in enumerate(("none", "one", "two")):
        touch("notes", f"accounts={name}")
        api.accounts = accounts[:count]
        pg.goto(f"{ui.HOME}/settings/hosts/{ui.notes_id}/providers")
        rows = pg.locator('[data-testid^="provider-row-"]')
        expect(tid(pg, "provider-row-claude")).to_be_visible(timeout=60000)
        # "stub" is test/plugin-ui.sh's own; the others have no program in this image.
        expect(rows).to_have_count(3, timeout=30000)
        for agent in ("codex", "stub"):
            expect(tid(pg, f"provider-row-{agent}")).to_be_visible()
        for gone in ("provider-list-add", "provider-list-add-row"):
            expect(pg.get_by_test_id(gone)).to_have_count(0)
        # The provided model's entry is Claude Code's too: off would not turn Claude off.
        expect(tid(pg, "provider-row-claude").get_by_role("switch")).to_have_count(0)
        expect(tid(pg, "provider-row-codex").get_by_role("switch")).to_have_count(1)
        both(pg, f"states-providers-{name}")
    tid(pg, "provider-list-accounts").click()
    pg.wait_for_url(ui.ACCOUNTS)
    expect(tid(pg, "kaw-accounts-screen")).to_be_visible()
    pg.goto(back)
    expect(message_box(pg)).to_be_visible(timeout=60000)

    # The picker offers the accounts as before, without a way to their entries.
    open_agent(pg, "claude")
    tid(pg, f"model-account-{SECOND}").click()
    expect(pg.locator(f'[data-testid^="model-row-kaw-claude-{SECOND}-"]').first).to_be_visible()
    expect(pg.locator('[data-testid^="selector-header-settings-kaw-"]')).to_have_count(0)
    close_picker(pg)


def power(pg, api, state):
    """Stopped or started elsewhere, as the platform does it."""
    api.change(api.workspaces["notes"], state)
    touch("notes", "stop" if state == "Off" else "start")


def stopped(pg, api):
    dot = pg.get_by_test_id("workspace-status-indicator-attention").locator("visible=true")
    # A second workspace with an answer not yet read: a green dot.
    touch("notes", "chat")
    expect(pg.get_by_text("kept chat").locator("visible=true")).to_be_visible(timeout=90000)
    expect(dot.first).to_be_visible(timeout=90000)
    message_box(pg).fill("keep me")
    power(pg, api, "Off")
    notice = tid(pg, NOTICE)
    expect(notice).to_contain_text("This sandbox is stopped.", timeout=90000)
    expect(pg.get_by_text("Reconnecting")).to_have_count(0)
    expect(dot).to_have_count(0)
    both(pg, "states-stopped")

    api.requests.clear()
    tid(pg, "sandbox-down-start").click()
    expect(notice).to_contain_text("Starting…", timeout=20000)
    assert api.sent("PATCH") == [("workspaces/notes", {"powerState": "On"})], api.sent("PATCH")
    both(pg, "states-starting")
    touch("notes", "start")
    # It goes on by itself, with what was typed.
    expect(notice).to_have_count(0, timeout=120000)
    expect(pg.get_by_text("Reconnecting")).to_have_count(0, timeout=120000)
    expect(message_box(pg)).to_have_value("keep me")
    message_box(pg).press("Enter")
    expect(pg.get_by_text("keep me", exact=True).locator("visible=true").first).to_be_visible()
    expect(message_box(pg)).to_have_value("", timeout=60000)

    # Opened while it is stopped, and no room to start it.
    power(pg, api, "Off")
    expect(notice).to_contain_text("This sandbox is stopped.", timeout=90000)
    pg.reload(wait_until="domcontentloaded")
    expect(notice).to_contain_text("This sandbox is stopped.", timeout=90000)
    both(pg, "states-stopped-reloaded")
    api.full["notes"] = "the cluster has no room for more memory"
    tid(pg, "sandbox-down-start").click()
    expect(notice).to_contain_text("This sandbox is waiting for room.", timeout=20000)
    expect(notice).to_contain_text("The cluster has no room for more memory.")
    both(pg, "states-waiting")
    del api.full["notes"]
    touch("notes", "start")
    expect(notice).to_have_count(0, timeout=120000)
    expect(message_box(pg)).to_be_visible(timeout=60000)


def run(pg, api):
    api.accounts, api.sign_in, api.git = [ui.new_account(FIRST, "claude", "Claude", "claude-opus-5-6", "claude-haiku-5-5"),
                                         ui.new_account(SECOND, "claude", "Work", "claude-opus-5-6", "claude-haiku-5-5")], True, None
    touch("notes", "accounts=two")
    api.reply("POST", "workspaces", {"name": "notes"})
    ui.wanted("notes")
    ui.start(pg)
    ui.open_sandbox(pg, "notes", ui.notes_id)
    ui.new_chat(pg)
    chat(pg)
    stopped(pg, api)
    platforms(pg)
    providers(pg, api)
    new_tab(pg)
    import_chats(pg)
    ui.wanted()
