// Ours: the platform's user API, by the client Paseo's plugin uses too.
import { createApi } from "./rules/client/api";

// Called at the time, so that credentials.ts has had its say.
export const api = createApi((url, init) => fetch(url, init));

// The sandboxes whose interface has answered, by server ID.
export const answering = new Set<string>();
// Since when a running one hasn't, by server ID.
export const unanswered = new Map<string, number>();
