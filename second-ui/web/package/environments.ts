// Ours: the sandboxes the user API lists are the environments of this app. All their traffic goes
// to one host of its own; the gateway there signs in at each, so the token here is a placeholder.
import "./credentials";
import {
  BearerConnectionCredential,
  BearerConnectionProfile,
  BearerConnectionRegistration,
  BearerConnectionTarget,
  type PlatformConnectionRegistration,
} from "@t3tools/client-runtime/connection";
import { fetchRemoteEnvironmentDescriptor } from "@t3tools/client-runtime/environment";
import { EnvironmentId } from "@t3tools/contracts/baseSchemas";
import * as Effect from "effect/Effect";
import * as Stream from "effect/Stream";
import * as FetchHttpClient from "effect/http/FetchHttpClient";

import { answering, api, unanswered } from "./api";
import type { Workspace as Sandbox } from "./rules/client/api";

const known = new Map<string, PlatformConnectionRegistration>();
// A name may come to a new sandbox.
const key = (box: Sandbox) => `${box.name} ${box.serverID}`;

const registration = (boxes: string, box: Sandbox) =>
  Effect.gen(function* () {
    const httpBaseUrl = `${boxes}${box.name}/`;
    const wsBaseUrl = `${httpBaseUrl.replace(/^http/, "ws")}ws`;
    const descriptor = yield* fetchRemoteEnvironmentDescriptor({ httpBaseUrl });
    // A sandbox could name another one's ID and get its messages: the platform's list decides.
    if (descriptor.environmentId !== box.serverID) {
      return yield* Effect.fail(new Error("not that sandbox"));
    }
    const base = {
      environmentId: EnvironmentId.make(box.serverID),
      label: box.name,
      connectionId: `local:${box.name}`,
    };
    return new BearerConnectionRegistration({
      target: new BearerConnectionTarget(base),
      profile: new BearerConnectionProfile({ ...base, httpBaseUrl, wsBaseUrl }),
      credential: new BearerConnectionCredential({ token: "gateway" }),
    });
  });

const read = Effect.gen(function* () {
  const { boxes, workspaces } = yield* Effect.tryPromise(api.listed);
  // Only the app's own host is told it.
  if (!boxes) return;
  const listed = new Set(workspaces.map(key));
  for (const [id, made] of known) {
    if (listed.has(id)) continue;
    known.delete(id);
    answering.delete(made.target.environmentId);
  }
  for (const box of workspaces) {
    if (box.phase !== "Running" || known.has(key(box))) continue;
    const made = yield* registration(boxes, box).pipe(Effect.option);
    if (made._tag === "Some") {
      known.set(key(box), made.value);
      answering.add(box.serverID);
    }
  }
  for (const box of workspaces) {
    if (box.phase !== "Running" || answering.has(box.serverID)) unanswered.delete(box.serverID);
    else if (!unanswered.has(box.serverID)) unanswered.set(box.serverID, Date.now());
  }
}).pipe(
  // The next round tries again.
  Effect.ignore,
  Effect.map(() => [...known.values()] as ReadonlyArray<PlatformConnectionRegistration>),
  Effect.provide(FetchHttpClient.layer),
);

export const sandboxRegistrations = Stream.tick("3 seconds").pipe(Stream.mapEffect(() => read));
