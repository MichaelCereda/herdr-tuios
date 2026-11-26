// A tiny helper for herdr-tuios plugins written in JavaScript: run the CLI
// this plugin was started by and parse its JSON.
const { execFileSync } = require("node:child_process");

function herdr(...args) {
  const out = execFileSync(process.env.HERDR_BIN_PATH || "herdr-tuios", args, { encoding: "utf8" });
  try { return JSON.parse(out); } catch { return out.trim(); }
}

module.exports = {
  agents: () => (herdr("agent", "list").result || {}).agents || [],
  pick: (title, items) => herdr("ui", "pick", title, ...items),
  focus: (pane) => herdr("agent", "focus", pane),
  notify: (title, body) => herdr("notification", "show", title, "--body", body || ""),
};
