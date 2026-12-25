// Why a project couldn't be added. Paseo's clone gives no error code, only git's text.
import type { FailureCode } from "../shared/projects.ts";

export function failure(text: string, url = "", errorCode?: string | null): { code: FailureCode; text: string } {
  const fatal = text.split("\n").findLast((line) => line.startsWith("fatal:"));
  const said = fatal ? fatal.slice("fatal:".length).trim() : text.trim();
  const found = (pattern: RegExp) => pattern.test(text);
  const code = ((): FailureCode => {
    // Its "not found" is about the folder, not about a repository.
    if (errorCode === "directory_not_found") return "other";
    if (errorCode === "directory_exists" || found(/already exists/)) return "exists";
    if (found(/could not read Username for|Authentication failed for/)) {
      return /^https:\/\/github\.com\//i.test(url.trim()) ? "signin" : "private";
    }
    if (found(/response 403|error: 403|Could not resolve host/)) return "blocked";
    if (found(/not found/i)) return "notfound";
    if (found(/timed out|No response to project\.github\.clone/)) return "timeout";
    return "other";
  })();
  return { code, text: said };
}
