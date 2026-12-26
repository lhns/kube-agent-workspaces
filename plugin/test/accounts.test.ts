import assert from "node:assert/strict";
import { test } from "node:test";
import { accountsIn, addableAgents, unusableHint, vendorsFor, defaultName, entryId, firstVendor, keepSignIn, pendingSignIn, placeOfModel, restarter, signInFor, spentText } from "../client/account/model.ts";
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
  assert.equal(where("claude", "opus"), "claude/This sandbox/opus");
  assert.equal(where(entryId("claude", work.id), "sonnet"), "claude/Work/sonnet");
  assert.equal(where(entryId("codex", work.id), null), "codex/Work/");
  // The administrator's models, one entry each.
  assert.equal(where("kaw-claude-deepseek-chat", "deepseek-chat"), "claude/Provided/deepseek-chat");
  // Deleted, in a sandbox that hasn't restarted.
  assert.equal(where("kaw-claude-a00000000000f", "m"), "claude/Removed account/m");
  assert.equal(where("copilot", "gpt"), null);
  assert.equal(where("kaw-other-x", "m"), null);
});

test("OpenCode and omp tell accounts apart by the model's id", () => {
  assert.equal(where("opencode", `kaw-${work.id}/openai/gpt`), "opencode/Work/openai/gpt");
  assert.equal(where("opencode", "litellm/a"), "opencode/Provided/a");
  assert.equal(where("omp", "litellm/a"), "omp/Provided/a");
  assert.equal(where("opencode", "anthropic/opus"), "opencode/This sandbox/opus");
  assert.equal(where("opencode", null), "opencode/This sandbox/");
});

test("an account that failed says why, in the order added", () => {
  const place = placeOfModel(accounts, entryId("claude", broken.id), "m")!;
  assert.equal(place.account.note, "the key was refused");
  assert.ok(place.account.order > placeOfModel(accounts, entryId("claude", work.id), "m")!.account.order);
  // The user's accounts first, then the provided models, then the sandbox's own login.
  const provided = placeOfModel(accounts, "kaw-claude-deepseek-chat", "deepseek-chat")!.account.order;
  assert.ok(place.account.order < provided && provided < placeOfModel(accounts, "claude", "opus")!.account.order);
});

test("a new account is named after its vendor, the next free number", () => {
  const claude = { label: "Claude" };
  assert.equal(defaultName(claude, []), "Claude");
  assert.equal(defaultName(claude, [{ label: "Claude" }, { label: "Claude 2" }]), "Claude 3");
  assert.equal(defaultName({ label: "OpenAI" }, []), "OpenAI");
});

test("the vendor offered first is the one the agent uses by default", () => {
  const vendor = (id: string, defaultHarnesses: string[]) => ({ id, label: id, billing: "vendor", models: [], harnesses: defaultHarnesses, defaultHarnesses });
  const vendors = [vendor("claude", ["claude"]), vendor("openai", ["codex"])];
  assert.equal(firstVendor(vendors, "codex")?.id, "openai");
  assert.equal(firstVendor(vendors, undefined)?.id, "claude");
});

test("what an account has used never reads like a price", () => {
  const plan = (spend?: string) => spentText({ billing: "plan", ...(spend === undefined ? {} : { cost: { spend } }) }, "x");
  const key = (spend: string) => spentText({ billing: "vendor", cost: { spend } }, "DeepSeek");
  assert.deepEqual(plan("0.23"), { text: "Used so far: worth about $0.23.", note: "Covered by your subscription, nothing extra to pay." });
  assert.equal(plan("0.001").text, "Used so far: worth less than $0.01.");
  assert.deepEqual(plan("0"), { text: "Not used yet" });
  assert.deepEqual(plan(), { text: "What it has used isn't known yet." });
  assert.equal(key("1.1").text, "Used so far: $1.10, billed by DeepSeek");
  assert.equal(key("0.002").text, "Used so far: less than $0.01, billed by DeepSeek");
  assert.equal(key("0").text, "Not used yet");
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

test("OpenCode and Oh My Pi offer the vendors that work there, and say why a subscription doesn't", () => {
  const vendor = (id: string, harnesses: string[]) => ({ id, label: id, billing: "vendor", harnesses, defaultHarnesses: harnesses, models: [] });
  const vendors = [vendor("claude", ["claude"]), vendor("deepseek", ["claude", "codex", "opencode", "omp"])];
  assert.deepEqual(addableAgents(vendors), ["claude", "codex", "opencode", "omp"]);
  assert.deepEqual(vendorsFor(vendors, "omp").map((v) => v.id), ["deepseek"]);
  assert.deepEqual(vendorsFor(vendors, "claude").map((v) => v.id), ["claude", "deepseek"]);
  assert.equal(unusableHint([work], "claude"), null);
  assert.match(unusableHint([work], "omp")!, /only work in Claude/);
  assert.equal(unusableHint([], "opencode"), null);
});

test("an account that isn't listed is only called removed once the list was read again", () => {
  const place = (known: boolean) => placeOfModel([work], "kaw-claude-a00000000000f", "m", () => known)!.account;
  assert.equal(place(true).removed, true);
  assert.equal(place(false).removed, undefined);
  // Not among the choices until its name is known.
  assert.equal(place(false).unnamed, true);
  assert.equal(placeOfModel([work], "omp", "kaw-a00000000000f/m", () => false)!.account.unnamed, true);
});

test("which accounts a sandbox has, by agent", () => {
  const entries = [
    { provider: "claude", models: [{ id: "claude-opus-5-6" }] },
    { provider: "kaw-claude-a000000000001" },
    { provider: "kaw-codex-deepseek-chat" },
    { provider: "opencode", models: [{ id: "litellm/m" }, { id: "kaw-a000000000002/m" }, { id: "kaw-a000000000002/n" }] },
    { provider: "omp" },
  ];
  assert.deepEqual(accountsIn(entries), ["claude a000000000001", "opencode a000000000002"]);
});
