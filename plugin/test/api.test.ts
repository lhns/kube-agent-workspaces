import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, createApi, SIGNED_OUT, type Fetch, type Reply } from "../client/api.ts";

const json = (status: number, body: unknown, type = "application/json"): Reply => ({
  status,
  type: "basic",
  headers: { get: () => type },
  json: async () => body,
});

function fake(...replies: (Reply | Error)[]) {
  const calls: { url: string; init: Parameters<Fetch>[1] }[] = [];
  const api = createApi(async (url, init) => {
    calls.push({ url, init });
    const reply = replies.shift();
    if (!reply) throw new Error("no reply left");
    if (reply instanceof Error) throw reply;
    return reply;
  });
  return { api, calls };
}

async function refused(promise: Promise<unknown>): Promise<ApiError> {
  const error = await promise.then(
    () => assert.fail("not refused"),
    (e: unknown) => e,
  );
  assert.ok(error instanceof ApiError);
  return error;
}

test("reads on the same origin and takes redirects for itself", async () => {
  const { api, calls } = fake(json(200, { workspaces: [{ name: "a" }] }));
  assert.deepEqual(await api.workspaces(), [{ name: "a" }]);
  assert.equal(calls[0]?.url, "/.kaw/api/v1/workspaces");
  assert.equal(calls[0]?.init.credentials, "same-origin");
  assert.equal(calls[0]?.init.redirect, "manual");
  assert.equal(calls[0]?.init.headers["X-Kaw-CSRF"], undefined);
});

test("a change sends a fresh token", async () => {
  const { api, calls } = fake(json(200, { csrf: "t1" }), json(201, {}), json(200, { csrf: "t2" }), json(202, {}));
  await api.create({ name: "a" });
  await api.remove("a");
  assert.deepEqual(
    calls.map((c) => [c.init.method, c.url, c.init.headers["X-Kaw-CSRF"], c.init.body]),
    [
      ["GET", "/.kaw/api/v1/me", undefined, undefined],
      ["POST", "/.kaw/api/v1/workspaces", "t1", '{"name":"a"}'],
      ["GET", "/.kaw/api/v1/me", undefined, undefined],
      ["DELETE", "/.kaw/api/v1/workspaces/a", "t2", undefined],
    ],
  );
});

test("shows the server's message as a sentence", async () => {
  const { api } = fake(json(200, { csrf: "t" }), json(409, { error: { code: "conflict", message: "this name is taken" } }));
  const error = await refused(api.patch("a", { powerState: "Off" }));
  assert.equal(error.message, "This name is taken.");
  assert.equal(error.signedOut, false);
});

test("knows an ended sign-in", async () => {
  const redirect = { ...json(0, null), type: "opaqueredirect" };
  for (const reply of [redirect, json(401, {}), json(200, null, "text/html")]) {
    const error = await refused(fake(reply).api.me());
    assert.deepEqual([error.message, error.signedOut], [SIGNED_OUT, true]);
  }
});

test("a broken connection or proxy is not an ended sign-in", async () => {
  for (const reply of [new TypeError("offline"), json(502, null, "text/html"), json(503, {})]) {
    assert.equal((await refused(fake(reply).api.me())).signedOut, false);
  }
});

test("kept disks: listed, and deleted by name only", async () => {
  const disk = { name: "a b", storage: "2Gi", createdAt: "2026-01-02T03:04:05Z" };
  const { api, calls } = fake(json(200, { disks: [disk] }), json(200, { csrf: "t" }), json(202, {}));
  assert.deepEqual(await api.disks(), [disk]);
  await api.deleteDisk("a b");
  assert.deepEqual(
    [calls[2]?.init.method, calls[2]?.url, calls[2]?.init.headers["X-Kaw-CSRF"], calls[2]?.init.body],
    ["DELETE", "/.kaw/api/v1/disks/a%20b", "t", undefined],
  );
});
