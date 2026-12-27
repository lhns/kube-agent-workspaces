// Ours: the sandboxes answer on another host, and the browser sends the sign-in proxy's cookie
// there only when asked. The page's policy allows no third host, so "another host" is that one.
const other = (url: string | URL) => {
  const at = new URL(url, self.location.href);
  return at.origin !== self.location.origin && /^https?:$/.test(at.protocol);
};

const plainFetch = globalThis.fetch.bind(globalThis);
globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) =>
  plainFetch(
    input,
    other(input instanceof Request ? input.url : input) ? { ...init, credentials: "include" } : init,
  )) as typeof fetch;

// Uploads go by XMLHttpRequest.
if (typeof XMLHttpRequest !== "undefined") {
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (
    this: XMLHttpRequest,
    method: string,
    url: string | URL,
    ...rest: [boolean?, string?, string?]
  ) {
    if (other(url)) this.withCredentials = true;
    return (open as (...a: ReadonlyArray<unknown>) => void).call(
      this, method, url, ...(rest.length ? rest : [true]),
    );
  } as typeof open;
}
