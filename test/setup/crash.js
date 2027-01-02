// --require'd: kills the process right before its CRASH-th change of the disk, so that every state
// in between is tried. A file being written is then half there.
"use strict";
const fs = require("fs");
let left = Number(process.env.CRASH);
if (left) {
  for (const name of ["writeFileSync", "renameSync", "rmSync", "rmdirSync", "mkdirSync", "symlinkSync", "linkSync", "copyFileSync", "openSync", "fsyncSync"]) {
    const real = fs[name];
    fs[name] = (...args) => {
      if (name === "openSync" && !String(args[1]).includes("w")) return real(...args);
      if (--left === 0) {
        if (name === "writeFileSync") real(args[0], String(args[1]).slice(0, args[1].length / 2));
        process.kill(process.pid, "SIGKILL");
      }
      return real(...args);
    };
  }
}
