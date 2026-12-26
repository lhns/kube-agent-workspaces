# The browser side of test/browser-safety.sh.
# Usage: browser-safety.py <server ID of the sandbox> <its workspace> <its agent>
import base64, json, re, sys, time, traceback, urllib.request
from playwright.sync_api import TimeoutError, expect, sync_playwright

box_id, workspace, agent = sys.argv[1:4]
GATEWAY = "http://localhost:8080"  # test/safety/front: the gateway's handler and so its policy
DIRECT = "http://home:6767"  # the home server itself, without a policy
OUTSIDE = "http://outside:9000"
SHOTS = "/tmp/shots"
expect.set_options(timeout=30000)

failed, violations, errors = [], [], []


def hits():
    return json.load(urllib.request.urlopen(f"{OUTSIDE}/hits"))


def check(name, step, pg):
    """Runs one check. A failure doesn't stop the others."""
    try:
        step()
        print("PASS", name, flush=True)
    except Exception:
        failed.append(name)
        print("FAIL", name, flush=True)
        traceback.print_exc()
    try:
        # Artifacts take no colons in file names.
        pg.screenshot(path=f"{SHOTS}/{re.sub('[^A-Za-z0-9]+', '-', name)}.png")
    except Exception:
        traceback.print_exc()


def browser(p, profile, base):
    c = p.chromium.launch_persistent_context(
        f"/tmp/{profile}", headless=True, viewport={"width": 1400, "height": 900},
        args=[f"--unsafely-treat-insecure-origin-as-secure={DIRECT}"])
    c.expose_function("kawViolation", lambda v: violations.append(v))
    c.add_init_script("""
        document.addEventListener('securitypolicyviolation', (e) =>
          window.kawViolation?.(`${location.protocol} ${e.effectiveDirective} ${e.blockedURI.slice(0, 120)}`));
        let last;
        window.kawTerminals = [];
        Object.defineProperty(window, '__paseoTerminal', {
          configurable: true, get: () => last, set: (t) => { last = t; if (t) window.kawTerminals.push(t); },
        });
        window.kawShown = () => window.kawTerminals.find((t) => t.element?.isConnected && t.element.checkVisibility({ visibilityProperty: true }));
    """)
    c.grant_permissions(["clipboard-read", "clipboard-write"], origin=base)
    pg = c.pages[0] if c.pages else c.new_page()
    pg.on("console", lambda m: m.type == "error" and errors.append(m.text[:300]))
    pg.on("pageerror", lambda e: errors.append(str(e)[:300]))
    welcome(pg, base)
    return c, pg


def welcome(pg, base):
    """The first visit: Paseo's welcome dialog, and the sandbox's host from the home server."""
    pg.goto(base + "/", wait_until="domcontentloaded")
    skip = pg.get_by_test_id("onboarding-modal").get_by_text("Skip setup").first
    # Only a Paseo without our patches asks before it runs the plugin.
    allow = pg.get_by_test_id("plugin-execution-approval-allow").first
    # Done once the plugin's button has shown for a few seconds with nothing asked.
    plugin_button = pg.get_by_role("button", name="Sandboxes", exact=True).first
    quiet = None
    end = time.time() + 25
    while time.time() < end:
        if skip.is_visible() or allow.is_visible() or not plugin_button.is_visible():
            quiet = None
        else:
            quiet = quiet or time.time()
            if time.time() - quiet >= 5:
                break
        for button in (skip, allow):
            if button.is_visible():
                try:
                    button.click(timeout=2000)
                except TimeoutError:
                    pass
        pg.wait_for_timeout(500)
    online(pg, base)


def online(pg, base):
    pg.goto(f"{base}/settings/hosts/{box_id}/daemon", wait_until="domcontentloaded")
    expect(pg.get_by_test_id("host-page-identity").first).to_contain_text("Online", timeout=60000)


def show(pg, base, open_):
    pg.goto(f"{base}/h/{box_id}/workspace/{workspace}?open={open_}", wait_until="domcontentloaded")


def file(name):
    return "file:" + base64.urlsafe_b64encode(name.encode()).decode().rstrip("=")


def until(pg, what, test, seconds=60):
    end = time.time() + seconds
    while not test():
        assert time.time() < end, f"no {what}"
        pg.wait_for_timeout(500)


def preview(pg, base, name):
    show(pg, base, file(name))
    # Not its content: a page that was stopped on its way out is replaced by the browser's.
    expect(pg.get_by_test_id("file-html-preview").locator("visible=true")).to_be_visible()
    pg.wait_for_timeout(8000)  # time to leave


def control(p):
    """Without the policy the same files do reach the outside: what the checks below see is real."""
    c, pg = browser(p, "control", DIRECT)

    def leaks():
        for name in ("meta.html", "script.html"):
            preview(pg, DIRECT, name)
        show(pg, DIRECT, file("doc.md"))
        until(pg, "outside image in Markdown", lambda: any("md-img" in h for h in hits()))
        for path in ("meta-refresh", "script-nav"):
            assert any(path in h for h in hits()), f"{path} didn't arrive: {hits()}"

    check("control: without the policy the files leak", leaks, pg)
    c.close()


def guarded(p):
    violations.clear()
    errors.clear()
    before = len(hits())
    c, pg = browser(p, "guarded", GATEWAY)

    def quiet():
        new = hits()[before:]
        assert not new, f"reached the outside: {new}"

    def header():
        res = pg.request.get(GATEWAY + "/")
        policy = res.headers.get("content-security-policy", "")
        print(policy)
        assert "'sha256-" in policy and "default-src 'self'" in policy, policy

    def connects():
        online(pg, GATEWAY)

    def markdown():
        show(pg, GATEWAY, file("doc.md"))
        until(pg, "KaTeX", lambda: pg.locator(".katex").count() > 0)

        def drawn():
            for f in pg.frames[1:]:
                try:
                    if f.locator("#diagram svg").count():
                        return True
                except Exception:
                    pass
            return False

        until(pg, "Mermaid diagram", drawn)
        until(pg, "local image", lambda: pg.evaluate("[...document.images].some((i) => i.naturalWidth === 41)"))
        until(pg, "refused outside image", lambda: any("img-src" in v and "md-img" in v for v in violations))
        pg.wait_for_timeout(2000)
        quiet()

    def html_refresh():
        preview(pg, GATEWAY, "meta.html")
        quiet()

    def html_script():
        preview(pg, GATEWAY, "script.html")
        quiet()

    def on_screen(*texts):
        read = """() => {
          const b = window.kawShown()?.buffer.active;
          let text = '';
          for (let i = 0; b && i < b.length; i++) text += (b.getLine(i).isWrapped ? '' : '\\n') + b.getLine(i).translateToString(true);
          return text;
        }"""
        end = time.time() + 40
        while True:
            said = pg.evaluate(read)
            if all(t in said for t in texts):
                return
            assert time.time() < end, f"the terminal says {said!r}, not {texts}"
            pg.wait_for_timeout(300)

    def terminal():
        show(pg, GATEWAY, file("code.js"))
        # Its tab moves the button.
        pg.get_by_text("code.js", exact=True).locator("visible=true").first.wait_for()
        pg.get_by_test_id("workspace-new-tab-button").locator("visible=true").first.click()
        pg.get_by_test_id("workspace-new-tab-menu-terminal").click()
        pg.wait_for_function("() => window.kawShown()")
        on_screen("$")
        pg.keyboard.type("echo term-$((40+2))\n")
        on_screen("term-42")

    def ctrl_v():
        pg.evaluate("navigator.clipboard.writeText('echo pasted-$((20+3))')")
        pg.keyboard.press("Control+V")
        pg.wait_for_timeout(1000)
        pg.keyboard.press("Enter")
        on_screen("pasted-23")

    def osc52():
        pg.evaluate("navigator.clipboard.writeText('CLIP-SECRET')")
        # The reply is what the program in the sandbox reads: an empty one, not the clipboard.
        pg.keyboard.type("clear; rm -f /tmp/osc; stty raw -echo; printf '\\033]52;c;?\\007'; timeout --foreground 3 cat > /tmp/osc; "
                         "stty sane; echo; od -An -tx1 /tmp/osc; echo read-$((1+1))\n")
        on_screen("read-2", "\n 1b 5d 35 32 3b 63 3b 07\n")
        # Setting it still works.
        pg.keyboard.type("printf '\\033]52;c;%s\\007' $(printf from-the-sandbox | base64)\n")
        until(pg, "clipboard from the sandbox",
              lambda: pg.evaluate("navigator.clipboard.readText()") == "from-the-sandbox", 20)

    def chat():
        show(pg, GATEWAY, "agent:" + agent)
        expect(pg.get_by_text("Agent says").first).to_be_visible(timeout=60000)
        until(pg, "refused outside image", lambda: any("img-src" in v and "agent-img" in v for v in violations))
        pg.wait_for_timeout(2000)
        quiet()

    def editor():
        show(pg, GATEWAY, file("code.js"))
        expect(pg.get_by_text("changed").locator("visible=true").first).to_be_visible()

    def diff():
        show(pg, GATEWAY, file("code.js"))
        explorer = pg.get_by_test_id("workspace-explorer-sidebar").locator("visible=true")
        if not explorer.count():
            pg.get_by_test_id("workspace-explorer-toggle").locator("visible=true").first.click()
        explorer.get_by_role("button", name=re.compile("Working tree diff", re.I)).first.click()
        changed = explorer.locator('[data-testid^="diff-tree-file-"][data-testid$="-toggle"]').first
        expect(changed).to_be_visible()
        changed.click()
        # The diff is painted: there is no text to read, so the screenshot is what shows it.
        until(pg, "painted diff", lambda: pg.evaluate(
            "[...document.querySelectorAll('canvas')].some((c) => c.checkVisibility() && c.width > 300 && c.height > 300)"), 30)
        pg.wait_for_timeout(2000)

    def plugin():
        pg.goto(GATEWAY + "/", wait_until="domcontentloaded")
        # Paseo's Hosts menu, which lists the sandboxes here.
        pg.get_by_role("button", name="Sandboxes", exact=True).first.click()
        pg.get_by_test_id("sidebar-sandbox-manage").click()
        expect(pg.get_by_test_id("kaw-new").locator("visible=true")).to_be_visible()
        expect(pg.get_by_test_id("kaw-add-box").locator("visible=true")).to_be_visible()

    def dialogs_and_sign_in():
        # Whatever the policy refuses from here on is ours, unless it is what a file or the agent
        # asks of the outside again.
        seen = len(violations)
        tid = lambda t: pg.get_by_test_id(t).locator("visible=true")
        tid("kaw-kept-restore-old").click()
        expect(pg.get_by_text("The sandbox comes back with its files")).to_be_visible()
        tid("kaw-confirm").click()
        expect(tid("kaw-state-old")).to_be_visible()
        tid("kaw-more-box").click()
        tid("kaw-access-box").click()
        expect(tid("kaw-access-accounts")).to_be_visible()
        tid("kaw-cancel").click()
        expect(tid("kaw-access-accounts")).to_have_count(0)
        tid("kaw-to-accounts").click()
        tid("kaw-add-git-account").click()
        tid("kaw-git-other").click()
        expect(tid("kaw-git-server")).to_be_visible()
        tid("kaw-cancel").click()
        expect(tid("kaw-git-server")).to_have_count(0)
        # The sign-in inside a sandbox, whose terminal nobody sees. It is at the message bar where
        # there are no accounts for models.
        pg.route("**/.kaw/api/v1/accounts", lambda r: r.fulfill(json={"enabled": False, "providers": [], "accounts": [], "restartNeeded": []}))
        pg.goto(f"{GATEWAY}/h/{box_id}/workspace/{workspace}", wait_until="domcontentloaded")
        tid("workspace-new-tab-button").first.click()
        pg.get_by_test_id("workspace-new-tab-menu-agent").click()
        tid("kaw-composer-signin-codex").click()
        # The stand-in signs nobody in; what counts is that the dialog and the terminal behind it work.
        expect(tid("kaw-signin-status")).to_contain_text("That didn't work", timeout=60000)
        with pg.expect_event("load"):
            tid("kaw-signin-terminal").click()
        pg.wait_for_function("() => window.kawShown()", timeout=60000)
        on_screen("signin-stand-in")
        ours = [v for v in violations[seen:] if "outside" not in v]
        assert not ours, f"the policy refused: {ours}"

    for name, step in (("policy header", header), ("UI connects", connects), ("Markdown, KaTeX, Mermaid, images", markdown),
                       ("HTML preview with meta refresh", html_refresh), ("HTML preview with a script", html_script),
                       ("terminal", terminal), ("Ctrl+V", ctrl_v), ("OSC 52", osc52), ("agent chat", chat),
                       ("file editor", editor), ("diff view", diff), ("plugin page", plugin),
                       ("our dialogs and a sandbox sign-in", dialogs_and_sign_in), ("nothing left", quiet)):
        check(name, step, pg)

    # For the reader: what the policy refused. Outside images and previews' scripts are meant.
    for v in sorted(set(violations)):
        print("refused:", v)
    for e in sorted(set(errors))[:40]:
        print("console:", e)
    c.close()


with sync_playwright() as p:
    control(p)
    guarded(p)
print("outside saw:", hits())
if failed:
    sys.exit("failed: " + ", ".join(failed))
