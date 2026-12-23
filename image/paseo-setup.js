// paseo-config.json only seeds new volumes. What later images added to it goes into an older
// config.json too, but only where that file says nothing: what the user set stays.
"use strict";
const fs = require("fs");
const path = require("path");

const { HOME, PASEO_HOME } = process.env;
const file = path.join(PASEO_HOME || path.join(HOME, ".paseo"), "config.json");
const config = JSON.parse(fs.readFileSync(file, "utf8"));
// Paseo's built-in terminal profiles start the harnesses a second way, next to the agent tabs.
if (config.daemon?.terminalProfiles === undefined) {
  config.daemon = { ...config.daemon, terminalProfiles: [] };
  // Renamed into place: a full disk must not leave half a config.
  fs.writeFileSync(`${file}.tmp`, JSON.stringify(config, null, 2) + "\n", { mode: 0o600 });
  fs.renameSync(`${file}.tmp`, file);
}
