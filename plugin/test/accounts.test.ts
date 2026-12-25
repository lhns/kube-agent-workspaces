import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultName, entryId, firstVendor, keepSignIn, pendingSignIn, placeOfModel, restarter, signInFor, spentText } from "../client/account/model.ts";
import { createApi, type Account, type Fetch } from "../client/api.ts";

const account = (id: string, label: string, more: Partial<Account> = {}): Account => ({
  id,
  provider: "claude",
  label,
  models: ["m"],
  harnesses: ["claude"],
  billing: "plan",
  phase: "Ready",
  message: "",
  createdAt: "2026-12-25T00:00:00Z",
  ...more,
});
const work = account("a000000000001", "Work");
const broken = account("a000000000002", "Old", { phase: "Failed", message: "the key was refused" });
const accounts = [work, broken];

const where = (provider: string, model: string | null) => {
  const place = placeOfModel(accounts, provider, model);
  return place && `${place.agent.id}/${place.account.label}/${place.model}`;
};

test("an entry's models belong to its agent and account", () => {
  assert.equal(where("claude", "opus"), "claude/Signed in here/opus");
  assert.equal(where(entryId("claude", work.id), "sonnet"), "claude/Work/sonnet");
  assert.equal(where(entryId("codex", work.id), null), "codex/Work/");
  // The administrator's models, one entry each.
  assert.equal(where("kaw-claude-deepseek-chat", "deepseek-chat"), "claude/Shared/deepseek-chat");
  // Deleted, in a sandbox that hasn't restarted.
  assert.equal(where("kaw-claude-a00000000000f", "m"), "claude/Removed account/m");
  assert.equal(where("copilot", "gpt"), null);
  assert.equal(where("kaw-other-x", "m"), null);
});

test("OpenCode and omp tell accounts apart by the model's id", () => {
  assert.equal(where("opencode", `kaw-${work.id}/openai/gpt`), "opencode/Work/openai/gpt");
  assert.equal(where("opencode", "litellm/a"), "opencode/Shared/a");
  assert.equal(where("omp", "litellm/a"), "omp/Shared/a");
  assert.equal(where("opencode", "anthropic/opus"), "opencode/Signed in here/opus");
  assert.equal(where("opencode", null), "opencode/Signed in here/");
});

test("an account that failed says why, in the order added", () => {
  const place = placeOfModel(accounts, entryId("claude", broken.id), "m")!;
  assert.equal(place.account.note, "the key was refused");
  assert.ok(place.account.order > placeOfModel(accounts, entryId("claude", work.id), "m")!.account.order);
});

test("a new account is named after its vendor, the next free number", () => {
  const claude = { id: "claude", label: "Claude subscription" };
  assert.equal(defaultName(claude, []), "Claude");
  assert.equal(defaultName(claude, [{ label: "Claude" }, { label: "Claude 2" }]), "Claude 3");
  assert.equal(defaultName({ id: "openai", label: "OpenAI" }, []), "OpenAI");
});

test("the vendor offered first is the one the agent uses by default", () => {
  const vendor = (id: string, defaultHarnesses: string[]) => ({ id, label: id, billing: "vendor", models: [], harnesses: defaultHarnesses, defaultHarnesses });
  const vendors = [vendor("claude", ["claude"]), vendor("openai", ["codex"])];
  assert.equal(firstVendor(vendors, "codex")?.id, "openai");
  assert.equal(firstVendor(vendors, undefined)?.id, "claude");
});

test("costs say who is billed", () => {
  assert.equal(spentText({ billing: "vendor", cost: { spend: "1.1" } }, "DeepSeek"), "$1.10, billed to you by DeepSeek");
  assert.equal(spentText({ billing: "plan", cost: { spend: "9.21" } }, "x"), "about $9 at list prices, covered by your plan");
  assert.equal(spentText({ billing: "plan", cost: { spend: "0.2" } }, "x"), "about $0.20 at list prices, covered by your plan");
  assert.equal(spentText({ billing: "vendor" }, "OpenAI"), "$0.00, billed to you by OpenAI");
  assert.equal(spentText({ billing: "plan" }, "x"), "about $0 at list prices, covered by your plan");
});

test("a restart stops, waits for the stop and starts", async () => {
  const sent: string[] = [];
  const phases = ["Stopping", "Off", "Starting", "Running"];
  const restart = restarter(
    {
      patch: async (name, { powerState }) => sent.push(`${name} ${powerState}`),
      workspaces: async () => [{ name: "notes", phase: phases.shift() as "Off" }],
    },
    async () => {},
  );
  const seen: (string | undefined)[] = [];
  restart.subscribe(() => seen.push(restart.state("notes")));
  await Promise.all([restart.run("notes"), restart.run("notes")]);
  assert.deepEqual(sent, ["notes Off", "notes On"]);
  assert.deepEqual(seen, ["stopping", "starting", undefined]);
});

test("a key is sent in the body only, and a refusal doesn't repeat it", async () => {
  const calls: { url: string; body?: string }[] = [];
  const reply = (status: number, body: unknown) => ({ status, type: "basic", headers: { get: () => "application/json" }, json: async () => body });
  const fetch: Fetch = async (url, init) => {
    calls.push({ url, body: init.body });
    return url.endsWith("me") ? reply(200, { csrf: "tok" }) : reply(400, { error: { code: "invalid", message: "bad request body" } });
  };
  const key = "sk-test-made-up-000";
  await assert.rejects(createApi(fetch).replaceKey("a000000000001", key), (error: Error) => !error.message.includes(key));
  assert.ok(calls.every((call) => !call.url.includes(key)));
  assert.equal(calls.at(-1)?.body, JSON.stringify({ key }));
});

test("a sign-in under way comes back where it was, and only there", () => {
  const values = new Map<string, string>();
  const store = { getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => void values.set(k, v) };
  assert.equal(pendingSignIn(store, "accounts"), undefined);
  keepSignIn(store, { at: "accounts", provider: "claude", label: "Work", id: "s1" });
  assert.equal(pendingSignIn(store, "srv_other"), undefined);
  assert.equal(pendingSignIn(store, "accounts")?.id, "s1");
  keepSignIn(store, undefined);
  assert.equal(pendingSignIn(store, "accounts"), undefined);
  assert.equal(pendingSignIn(undefined, "accounts"), undefined);
});

test("a sign-in is for a new account or for one there is", () => {
  assert.deepEqual(signInFor({ at: "accounts", provider: "claude", label: "Work" }), { provider: "claude", label: "Work" });
  assert.deepEqual(signInFor({ at: "accounts", provider: "claude", label: "Work", account: "a1" }), { provider: "claude", account: "a1" });
});

test("an unknown sign-in is told apart from a failed request", async () => {
  const reply = (status: number, body: unknown) => ({ status, type: "basic", headers: { get: () => "application/json" }, json: async () => body });
  const fetch: Fetch = async (url) => (url.endsWith("me") ? reply(200, { csrf: "tok" }) : reply(404, { error: { code: "not_found", message: "there is no such sign-in" } }));
  await assert.rejects(createApi(fetch).signInState("s1"), { code: "not_found", message: "There is no such sign-in." });
});
