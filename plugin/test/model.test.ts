import assert from "node:assert/strict";
import { test } from "node:test";
import type { Workspace } from "../client/api.ts";
import { costText, dollars, emptyForm, folder, guard, newWorkspace, pollInterval, sizeText, sizeValue, toggle } from "../client/model.ts";

const ws = (w: Partial<Workspace>): Workspace => ({
  name: "a",
  repository: null,
  profile: "default",
  storage: "10Gi",
  grants: [],
  powerState: "On",
  phase: "Running",
  message: "",
  serverID: "s",
  createdAt: "",
  ...w,
});

test("asks often only while something starts or stops", () => {
  assert.equal(pollInterval(undefined), 30000);
  assert.equal(pollInterval([ws({}), ws({ powerState: "Off", phase: "Off" }), ws({ phase: "Error" })]), 30000);
  for (const w of [{ phase: "Starting" }, { phase: "Stopping" }, { phase: "Off" }, { powerState: "Off" }] as const) {
    assert.equal(pollInterval([ws({}), ws(w)]), 5000, JSON.stringify(w));
  }
});

test("money", () => {
  assert.equal(costText({ spend: "1.5", budget: "20" }), "$1.50 of $20.00");
  assert.equal(dollars("0"), "$0.00");
  assert.equal(dollars("0.000001"), "less than $0.01");
});

test("sizes", () => {
  assert.equal(sizeText("10Gi"), "10 GB");
  assert.equal(sizeText("500Mi"), "500 MB");
  assert.equal(sizeText("12345"), "12345");
  assert.equal(sizeValue(" 20 "), "20Gi");
  assert.equal(sizeValue("1,5 GB"), "1.5Gi");
  assert.equal(sizeValue("500Mi"), "500Mi");
  assert.equal(sizeValue("much"), "much");
});

test("a new workspace leaves out what the server decides", () => {
  assert.deepEqual(newWorkspace({ ...emptyForm, name: " demo ", ref: "main" }), { name: "demo" });
  assert.deepEqual(
    newWorkspace({ name: "d", url: "https://h/r", ref: "dev", profile: "big", storage: "3", grants: ["x"] }),
    { name: "d", repository: { url: "https://h/r", ref: "dev" }, profile: "big", storage: "3Gi", grants: ["x"] },
  );
});

test("the folder to open", () => {
  assert.equal(folder(ws({})), "/workspace");
  assert.equal(folder(ws({ repository: { url: "https://github.com/o/Hello-World.git" } })), "/workspace/Hello-World");
  assert.equal(folder(ws({ repository: { url: "https://github.com/o/repo/" } })), "/workspace/repo");
});

test("grants toggle", () => {
  assert.deepEqual(toggle(["b"], "a", true), ["a", "b"]);
  assert.deepEqual(toggle(["a", "b"], "a", false), ["b"]);
});

test("a second press while busy does nothing", async () => {
  const run = guard();
  let count = 0;
  let release = () => {};
  const first = run(() => new Promise<void>((done) => ((count += 1), (release = done))));
  await run(async () => void (count += 1));
  release();
  await first;
  assert.equal(count, 1);
  await assert.rejects(run(async () => Promise.reject(new Error("x"))));
  await run(async () => void (count += 1));
  assert.equal(count, 2);
});
