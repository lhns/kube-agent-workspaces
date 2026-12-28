"""Sign-ins as they are (docs/spec.md, A7, A8 and P4): the model selector, the pill and the chat of
one sandbox, on a computer and a phone. Part of test/plugin-ui.py: the helpers are its.

The sandbox "notes" has test/claude-standin.js as Claude Code, whose turns fail like the real
command's without a sign-in. test/plugin-ui.sh writes and removes its login and gives it
accounts."""
import re
import time
import __main__ as ui
from playwright.sync_api import expect

on, shot, touch, resize = ui.on, ui.shot, ui.touch, ui.resize


def tid(pg, name):
    return on(pg, name)


def message_box(pg):
    return pg.get_by_role("textbox", name=re.compile("message", re.I)).locator("visible=true").first


def say(pg, text):
    box = message_box(pg)
    box.fill(text)
    box.press("Enter")


def selector(pg):
    return on(pg, "combined-model-selector")


def open_agent(pg, agent):
    if not pg.get_by_test_id("model-picker").count():
        selector(pg).click()
    pg.get_by_test_id(f"model-provider-{agent}").click(timeout=60000)


def close_picker(pg):
    pg.keyboard.press("Escape")
    expect(pg.get_by_test_id("model-picker")).to_have_count(0)


def both(pg, name):
    """The same on a computer and a phone."""
    shot(pg, name)
    resize(pg, ui.PHONE)
    shot(pg, f"phone-{name}")
    resize(pg, ui.DESKTOP)


def phone_sheet(pg, name, check):
    """The phone's "Agent settings"."""
    resize(pg, ui.PHONE)
    selector(pg).click()
    check()
    shot(pg, f"phone-{name}")
    pg.get_by_test_id("agent-settings-done").click()
    expect(pg.get_by_test_id("agent-settings-done")).to_have_count(0)
    resize(pg, ui.DESKTOP)


def heading(pg, word):
    """The word over the sidebar's list."""
    return pg.get_by_text(word, exact=True).locator("visible=true")


def sidebar(pg):
    """Grouped by project: "Projects", no '+' at the top, and each project's own."""
    expect(heading(pg, "Projects")).to_be_visible(timeout=60000)
    expect(heading(pg, "Workspaces")).to_have_count(0)
    expect(pg.get_by_test_id("sidebar-global-new-workspace")).to_have_count(0)
    pg.mouse.move(900, 500)
    plus = pg.locator('[data-testid^="sidebar-project-new-worktree-"]').first
    expect(plus).to_be_visible()
    expect(plus).to_have_accessible_name("Create a new workspace for notes")
    plus.hover()
    expect(pg.get_by_text("Create a new workspace for notes", exact=True).locator("visible=true").first).to_be_visible()
    shot(pg, "sidebar-projects")
    pg.mouse.move(900, 500)
    # Grouped otherwise there are no project rows: Paseo's '+' is there, and Paseo's word.
    ui.group(pg, "status")
    expect(heading(pg, "Workspaces")).to_be_visible()
    expect(on(pg, "sidebar-global-new-workspace")).to_be_visible()
    shot(pg, "sidebar-status")
    ui.group(pg, "project")
    expect(heading(pg, "Projects")).to_be_visible()


def nobody(pg):
    """The first user's state: no account, and the sandbox signed out."""
    pill = selector(pg)
    expect(pill).to_contain_text("Sign in", timeout=60000)
    expect(pill).to_contain_text("Claude")
    notice = tid(pg, "sign-in-notice")
    expect(notice).to_contain_text("You're not signed in to Claude.")
    say(pg, "hello")
    pg.wait_for_timeout(3000)
    # Not sent, and not lost.
    expect(message_box(pg)).to_have_value("hello")
    both(pg, "nobody")
    open_agent(pg, "claude")
    instead = tid(pg, "model-accounts-instead")
    expect(instead).to_contain_text("No Claude account yet.")
    expect(instead).to_contain_text("Once, for all your sandboxes.")
    expect(tid(pg, "model-account-action")).to_have_text("Sign in with Claude")
    expect(pg.locator('[data-testid^="model-row-claude-"]')).to_have_count(0)
    expect(tid(pg, "model-account-own")).to_have_count(0)
    shot(pg, "nobody-picker-claude")
    open_agent(pg, "codex")
    expect(instead).to_contain_text("No ChatGPT account yet.")
    expect(instead).to_contain_text("For this sandbox.")
    expect(tid(pg, "model-account-action")).to_have_text("Sign in with ChatGPT")
    shot(pg, "nobody-picker-codex")
    tid(pg, "model-account-action").click()
    expect(tid(pg, "kaw-signin-open")).to_be_visible(timeout=60000)
    touch("notes", "approve")
    expect(tid(pg, "kaw-signin-done")).to_be_visible(timeout=60000)
    tid(pg, "kaw-signin-done").click()
    expect(tid(pg, "kaw-signin-done")).to_have_count(0)
    open_agent(pg, "codex")
    expect(instead).to_have_count(0, timeout=30000)
    close_picker(pg)

    def check():
        expect(tid(pg, "model-accounts-instead")).to_contain_text("No Claude account yet.")
        expect(tid(pg, "agent-controls-model")).to_have_count(0)

    phone_sheet(pg, "nobody-sheet", check)


def sandbox_login(pg):
    """Signed in only inside the sandbox, from before."""
    touch("notes", "login-claude")
    open_agent(pg, "claude")
    expect(tid(pg, "model-account-own")).to_have_text("This sandbox", timeout=30000)
    expect(tid(pg, "model-accounts-instead")).to_have_count(0)
    expect(pg.locator('[data-testid^="model-row-claude-"]').first).to_be_visible()
    shot(pg, "sandbox-login-picker")
    pg.locator('[data-testid^="model-row-claude-claude-opus"]').first.click()
    expect(selector(pg)).not_to_contain_text("Sign in")
    expect(tid(pg, "sign-in-notice")).to_have_count(0)
    both(pg, "sandbox-login")
    say(pg, "hello")
    expect(pg.get_by_text("Done.", exact=True)).to_have_count(1, timeout=90000)


def login_ends(pg, api):
    """The login ends while the chat runs; signing in from the card, and the message again."""
    touch("notes", "logout-claude")
    say(pg, "do it again")
    card = tid(pg, "sign-in-notice")
    expect(card).to_contain_text("You're not signed in to Claude.", timeout=90000)
    expect(card).to_contain_text("Your message is kept")
    expect(pg.get_by_text("authentication_failed")).to_have_count(0)
    # Said once, not above the message box too.
    expect(card).to_have_count(1)
    both(pg, "card")
    tid(pg, "sign-in-notice-choose").click()
    expect(pg.get_by_test_id("model-picker")).to_be_visible()
    close_picker(pg)
    tid(pg, "sign-in-notice-sign-in").click()
    expect(tid(pg, "kaw-signin-open")).to_be_visible(timeout=60000)
    tid(pg, "kaw-signin-code").fill("good#code")
    tid(pg, "kaw-signin-send").click()
    expect(tid(pg, "kaw-added")).to_have_text("Claude was added.", timeout=60000)
    tid(pg, "kaw-added-done").click()
    expect(tid(pg, "kaw-added")).to_have_count(0)
    expect(card).to_contain_text("Getting Claude ready…", timeout=30000)
    both(pg, "card-getting-ready")
    # The account reaches the sandbox.
    touch("notes", "accounts=one")
    expect(card).to_contain_text("You're signed in to Claude now.", timeout=90000)
    both(pg, "card-send-again")
    tid(pg, "sign-in-notice-resend").click()
    expect(pg.get_by_text("Done.", exact=True)).to_have_count(2, timeout=120000)
    expect(pg.get_by_test_id("sign-in-notice-resend")).to_have_count(0)
    expect(card).to_have_text("Claude wasn't signed in.")
    shot(pg, "card-after")


def accounts_in_picker(pg, api):
    ui.new_chat(pg)
    expect(selector(pg)).not_to_contain_text("Sign in", timeout=60000)
    open_agent(pg, "claude")
    expect(tid(pg, "model-account-a000000000001")).to_have_text("Claude")
    expect(tid(pg, "model-account-shared")).to_have_text("Provided: DeepSeek")
    expect(tid(pg, "model-account-own")).to_have_count(0)
    tid(pg, "model-account-a000000000001").click()
    pg.locator('[data-testid^="model-row-kaw-claude-a000000000001-claude-opus"]').click()
    open_agent(pg, "claude")
    shot(pg, "one-account-picker")
    close_picker(pg)
    both(pg, "one-account")

    # The sandbox has the new account before the app has read of it: not a removed one.
    touch("notes", "accounts=two")
    open_agent(pg, "claude")
    pg.wait_for_timeout(3000)
    expect(pg.get_by_text("Removed account")).to_have_count(0)
    close_picker(pg)
    api.accounts.append(ui.new_account("a000000000002", "claude", "Work", "claude-opus-5-6", "claude-haiku-5-5"))
    open_agent(pg, "claude")
    expect(tid(pg, "model-account-a000000000002")).to_be_visible(timeout=90000)
    tid(pg, "model-account-a000000000002").click()
    pg.locator('[data-testid^="model-row-kaw-claude-a000000000002-claude-opus"]').click()
    expect(selector(pg)).to_contain_text("Work")
    open_agent(pg, "claude")
    # Not our Paseo's own buttons beside ours.
    expect(pg.get_by_test_id("model-accounts-manage")).to_have_count(1)
    order = pg.locator('[data-testid="model-accounts"] > *').all_inner_texts()
    assert order == ["Claude", "Work", "Provided: DeepSeek", "+ Add account"], order
    shot(pg, "two-accounts-picker")
    close_picker(pg)
    both(pg, "two-accounts")

    def check():
        expect(tid(pg, "agent-controls-account")).to_contain_text("Work")
        tid(pg, "agent-controls-account").click()
        expect(pg.get_by_text("Provided: DeepSeek").last).to_be_visible()
        shot(pg, "phone-two-accounts-choices")
        pg.get_by_text("Work", exact=True).last.click()

    phone_sheet(pg, "two-accounts-sheet", check)


def refused(pg, api):
    say(pg, "first")
    expect(pg.get_by_text("Done.", exact=True).locator("visible=true")).to_have_count(1, timeout=90000)
    touch("notes", "refused")
    say(pg, "second")
    card = tid(pg, "sign-in-notice")
    expect(card).to_contain_text("Claude no longer accepts the sign-in of Work.", timeout=90000)
    both(pg, "card-refused")
    tid(pg, "sign-in-notice-renew").click()
    expect(pg.get_by_text("Sign in to Work")).to_be_visible()
    expect(tid(pg, "kaw-signin-open")).to_be_visible(timeout=60000)
    tid(pg, "kaw-signin-code").fill("good#code")
    tid(pg, "kaw-signin-send").click()
    expect(tid(pg, "kaw-signin-status")).to_have_text("Work is signed in. Running sandboxes use it at once.", timeout=60000)
    tid(pg, "kaw-added-done").click()
    touch("notes", "accepted")
    expect(card).to_contain_text("You're signed in to Claude now.")
    tid(pg, "sign-in-notice-resend").click()
    expect(pg.get_by_text("Done.", exact=True).locator("visible=true")).to_have_count(2, timeout=120000)


def removed(pg, api):
    """The account of the chat is removed, elsewhere: its next message fails, and can go to another."""
    work = api.accounts.pop()
    touch("notes", "accounts=one")
    touch("notes", "refused")
    say(pg, "third")
    card = tid(pg, "sign-in-notice")
    expect(card.last).to_contain_text("This account was removed.", timeout=90000)
    expect(pg.get_by_text("authentication_failed")).to_have_count(0)
    both(pg, "card-removed")
    touch("notes", "accepted")
    tid(pg, "sign-in-notice-choose").click()
    expect(tid(pg, "model-account-a000000000001")).to_be_visible()
    tid(pg, "model-account-a000000000001").click()
    pg.locator('[data-testid^="model-row-kaw-claude-a000000000001-claude-opus"]').click()
    tid(pg, "sign-in-notice-resend").click()
    expect(pg.get_by_text("Done.", exact=True).locator("visible=true")).to_have_count(3, timeout=120000)
    api.accounts.append(work)


def accounts_page(pg, api):
    api.accounts[0]["cost"] = {"spend": "0.23"}
    api.accounts[1]["cost"] = {"spend": "0"}
    api.accounts.append(ui.new_account("a000000000003", "deepseek", "DeepSeek", "deepseek-chat", cost={"spend": "1.1"}, harnesses=["opencode"]))
    api.accounts.append(ui.new_account("a000000000004", "anthropic", "Key", "claude-opus-5-6"))
    ui.open_accounts(pg)
    expect(tid(pg, "kaw-account-a000000000001")).to_contain_text("Used so far: worth about $0.23.")
    expect(tid(pg, "kaw-account-a000000000001")).to_contain_text("Covered by your subscription, nothing extra to pay.")
    expect(tid(pg, "kaw-cost-a000000000002")).to_have_text("Not used yet")
    expect(tid(pg, "kaw-cost-a000000000003")).to_have_text("Used so far: $1.10, billed by DeepSeek")
    expect(tid(pg, "kaw-cost-a000000000004")).to_have_text("What it has used isn't known yet.")
    expect(tid(pg, "kaw-vendor-a000000000001")).to_have_text("Claude · Subscription")
    expect(tid(pg, "kaw-vendor-a000000000004")).to_have_text("Claude · API key")
    both(pg, "accounts-page-costs")

    tid(pg, "kaw-add-account").click()
    expect(tid(pg, "kaw-vendor")).to_contain_text("Claude")
    expect(tid(pg, "kaw-sign-in")).to_be_visible()
    both(pg, "add-account-subscription")
    tid(pg, "kaw-way-anthropic").click()
    expect(tid(pg, "kaw-sign-in")).to_have_count(0)
    expect(pg.get_by_text("It is billed by use, in Anthropic's console.")).to_be_visible()
    both(pg, "add-account-key")
    field = tid(pg, "kaw-key").locator("input")
    field.fill("sk-ant-oat01-made-up")
    expect(tid(pg, "kaw-other-kind")).to_contain_text("That is a subscription's token")
    expect(tid(pg, "kaw-confirm")).to_be_disabled()
    both(pg, "add-account-other-kind")
    tid(pg, "kaw-switch-kind").click()
    expect(tid(pg, "kaw-other-kind")).to_have_count(0)
    expect(field).to_have_value("sk-ant-oat01-made-up")
    field.fill("sk-ant-api03-made-up")
    tid(pg, "kaw-switch-kind").click()
    expect(field).to_have_value("sk-ant-api03-made-up")
    tid(pg, "kaw-cancel").click()
    expect(tid(pg, "kaw-cancel")).to_have_count(0)


def run(pg, api):
    api.accounts, api.sign_in, api.git = [], True, None
    api.reply("POST", "workspaces", {"name": "notes"})
    ui.wanted("notes")
    ui.start(pg)
    ui.open_sandbox(pg, "notes", ui.notes_id)
    sidebar(pg)
    ui.new_chat(pg)
    nobody(pg)
    sandbox_login(pg)
    login_ends(pg, api)
    accounts_in_picker(pg, api)
    refused(pg, api)
    removed(pg, api)
    accounts_page(pg, api)
    ui.wanted()
