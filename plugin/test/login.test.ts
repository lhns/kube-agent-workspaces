import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import type { Account } from "../client/api.ts";
import { claudeLogin, codexFound, isAuthError, loginAfter } from "../client/account/login.ts";
import { emptyState, providedLabel, signInNotice, wasRemoved, type Situation } from "../client/account/notice.ts";
import { otherKind, vendorChoices, vendorName } from "../client/account/vendors.ts";

// What the harnesses of the image printed, as Paseo stored it in the chat, ids shortened.
const errors: Record<string, string> = JSON.parse(readFileSync(`${import.meta.dirname}/fixtures/auth-errors.json`, "utf8"));

test("a failed turn for want of a sign-in is told from any other", () => {
  for (const [name, text] of Object.entries(errors)) {
    assert.equal(isAuthError(name.startsWith("claude") ? "claude" : "codex", text), true, name);
  }
  assert.equal(isAuthError("claude", "[System Error] You've hit your session limit\n\ncode: rate_limit"), false);
  assert.equal(isAuthError("codex", "[System Error] stream disconnected\n\ncode: httpConnectionFailed"), false);
  // An answer that quotes an error is none.
  assert.equal(isAuthError("claude", "It said:\ncode: authentication_failed"), false);
});

test("the sandbox's own login as Paseo tells it", () => {
  assert.equal(claudeLogin('Claude Code\n  Auth: {\n  "loggedIn": false,\n}\nCommand failed'), "out");
  assert.equal(claudeLogin('  Auth: {"loggedIn": true}'), "in");
  assert.equal(claudeLogin("Claude Code\n  Error: timed out"), "unknown");
  assert.deepEqual(codexFound(null), { login: "out" });
  assert.deepEqual(codexFound([{ name: "config.toml", modifiedAt: "2026-12-26T00:00:00Z" }]), { login: "out" });
  assert.equal(codexFound([{ name: "auth.json", modifiedAt: "2026-12-26T00:00:00Z" }]).login, "in");
});

test("a turn that failed outranks what is stored, until a newer login is written", () => {
  assert.equal(loginAfter(undefined, undefined), "unknown");
  assert.equal(loginAfter(undefined, 5), "out");
  assert.equal(loginAfter({ login: "in", changed: 4 }, 5), "out");
  assert.equal(loginAfter({ login: "in" }, 5), "out");
  assert.equal(loginAfter({ login: "in", changed: 6 }, 5), "in");
  assert.equal(loginAfter({ login: "out" }, undefined), "out");
});

const account = (id: string, more: Partial<Account> = {}): Account => ({
  id,
  provider: "claude",
  label: "Work",
  models: ["m"],
  harnesses: ["claude"],
  billing: "plan",
  phase: "Ready",
  message: "",
  createdAt: "2026-12-26T10:00:00Z",
  ...more,
});
const at = (more: Partial<Situation> = {}): Situation => ({
  data: { accounts: [], signIn: ["claude"] },
  sandbox: "notes",
  login: "out",
  restarting: false,
  ready: new Set(),
  slow: false,
  renewed: new Set(),
  ...more,
});
const failed = { error: errors["claude-signed-out"]!, at: Date.parse("2026-12-26T09:00:00Z") };
const own = { agent: "claude", kind: "own" } as const;

test("nobody signed in: the chat says it, with the ways on", () => {
  const notice = signInNotice(own, at(), failed)!;
  assert.equal(notice.title, "You're not signed in to Claude.");
  assert.deepEqual(notice.actions, [{ kind: "sign-in" }]);
  assert.equal(notice.choose, true);
  assert.equal(notice.resend, undefined);
  // Above the message box, only where it is known.
  assert.equal(signInNotice(own, at())?.title, "You're not signed in to Claude.");
  assert.equal(signInNotice(own, at({ login: "unknown" })), null);
  assert.equal(signInNotice(own, at({ login: "in" })), null);
  // Any other error stays Paseo's.
  assert.equal(signInNotice(own, at(), { error: "[System Error] overloaded", at: 1 }), null);
});

test("an account added since is waited for, then the message can go to it", () => {
  const data = { accounts: [account("a1")], signIn: ["claude"] };
  assert.equal(signInNotice(own, at({ data }), failed)?.title, "Getting Work ready…");
  const slow = signInNotice(own, at({ data, slow: true }), failed)!;
  assert.deepEqual(slow.actions, [{ kind: "restart" }]);
  assert.equal(signInNotice(own, at({ data, restarting: true }), failed)?.title, "Restarting notes…");
  assert.deepEqual(signInNotice(own, at({ data, ready: new Set(["a1"]) }), failed)?.resend, { account: "a1" });
});

test("OpenCode's error of a removed account is told from one of the user's own models", () => {
  assert.equal(wasRemoved("[System Error] Model unavailable: kaw-a000000000001/deepseek-v4-pro\n\ncode: provider.no-route"), true);
  assert.equal(wasRemoved("[System Error] Model unavailable: openai/gpt"), false);
  assert.equal(wasRemoved("It said: Model unavailable: kaw-a000000000001/m"), false);
});

test("a login of the sandbox made since: the message can be sent again", () => {
  assert.deepEqual(signInNotice(own, at({ login: "in" }), failed)?.resend, {});
});

test("a refused account says so, by what can be done", () => {
  const data = { accounts: [account("a1")], signIn: ["claude"] };
  const target = { agent: "claude", kind: "account", id: "a1" } as const;
  const notice = signInNotice(target, at({ data }), failed)!;
  assert.equal(notice.title, "Claude no longer accepts the sign-in of Work.");
  assert.equal(notice.actions[0]?.kind, "renew");
  assert.deepEqual(signInNotice(target, at({ data, renewed: new Set(["a1"]) }), failed)?.resend, {});
  assert.equal(signInNotice(target, at({ data })), null);
  const key = { accounts: [account("a1", { provider: "anthropic" })], signIn: ["claude"] };
  assert.equal(signInNotice(target, at({ data: key }), failed)?.actions[0]?.kind, "key");
  assert.equal(signInNotice(target, at(), failed)?.title, "This account was removed.");
});

test("the empty state only with no account of the user's and no login in the sandbox", () => {
  assert.equal(emptyState("claude", { accounts: [] }, "out")?.hint, "Once, for all your sandboxes.");
  assert.equal(emptyState("codex", { accounts: [account("a1")] }, "out")?.button, "Sign in with ChatGPT");
  assert.equal(emptyState("claude", { accounts: [account("a1")] }, "out"), null);
  assert.equal(emptyState("claude", { accounts: [] }, "unknown"), null);
  assert.equal(emptyState("claude", { accounts: [] }, "in"), null);
});

test("the administrator's models are named after their vendor or model", () => {
  const vendors = [{ id: "deepseek", label: "DeepSeek" }];
  assert.equal(providedLabel(["deepseek-chat", "deepseek-reasoner"], vendors), "Provided: DeepSeek");
  assert.equal(providedLabel(["deepseek"], vendors), "Provided: DeepSeek");
  assert.equal(providedLabel(["qwen"], vendors), "Provided: qwen");
  assert.equal(providedLabel(["qwen", "deepseek-chat"], vendors), "Provided");
});

test("each vendor once, with its ways", () => {
  const vendor = (id: string, label: string) => ({ id, label, billing: "vendor", harnesses: [], defaultHarnesses: [], models: [] });
  const providers = [vendor("claude", "Claude subscription"), vendor("anthropic", "Anthropic"), vendor("openai", "OpenAI")];
  assert.deepEqual(vendorChoices(providers).map((c) => [c.label, c.ways.map((w) => w.label)]), [
    ["Claude", ["Subscription", "API key"]],
    ["OpenAI", ["OpenAI"]],
  ]);
  assert.equal(vendorName(providers, "claude"), "Claude · Subscription");
  assert.equal(vendorName(providers, "anthropic"), "Claude · API key");
  assert.equal(vendorName(providers, "openai"), "OpenAI");
  assert.equal(otherKind("anthropic", " sk-ant-oat01-made")?.provider, "claude");
  assert.equal(otherKind("claude", "sk-ant-api03-made")?.provider, "anthropic");
  assert.equal(otherKind("claude", "sk-ant-oat01-made"), null);
});
