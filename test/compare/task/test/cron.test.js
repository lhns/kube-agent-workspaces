import test from "node:test"; import assert from "node:assert/strict";
import { nextRun } from "../src/cron.js";
const n = (e, f) => nextRun(e, new Date(f))?.toISOString() ?? null;
test("every minute", () => assert.equal(n("* * * * *", "2026-01-01T00:00:30Z"), "2026-01-01T00:01:00.000Z"));
test("strictly after", () => assert.equal(n("0 12 * * *", "2026-01-01T12:00:00Z"), "2026-01-02T12:00:00.000Z"));
test("names", () => assert.equal(n("0 9 * * mon-fri", "2026-01-02T10:00:00Z"), "2026-01-05T09:00:00.000Z"));
test("invalid", () => assert.throws(() => n("60 * * * *", "2026-01-01T00:00:00Z"), RangeError));
