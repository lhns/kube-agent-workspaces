// Asks setup.js as the gateway does, without a server, and says what it answers in one line.
// drive.js [replace PATH SEEN]
"use strict";
const { EventEmitter } = require("events");
const setup = require(process.env.KAW_SETUP_JS || "/etc/kaw/setup.js");

const ask = (method, url, body) =>
  new Promise((resolve) => {
    const request = Object.assign(new EventEmitter(), { method, url, destroy() {} });
    let status;
    const response = { writeHead: (code) => ((status = code), response), end: (text) => resolve([status, JSON.parse(text)]) };
    setup.handle(request, response);
    if (body) request.emit("data", JSON.stringify(body));
    request.emit("end");
  });

(async () => {
  const [verb, file, seen] = process.argv.slice(2);
  const [status, said] = verb === "replace" ? await ask("POST", "/setup/replace", { path: file, seen }) : await ask("GET", "/setup");
  if (status !== 200) return console.log(status);
  console.log(`kept=[${said.kept.map((k) => `${k.path}:${k.why}`).join(" ")}]${said.full ? " full" : ""}`);
  if (process.env.SEEN) console.error(said.kept.find((k) => k.path === process.env.SEEN)?.seen ?? "none");
})();
