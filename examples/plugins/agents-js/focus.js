// The palette entry: pick an agent in a dialog and go to it.
const h = require("./herdr.js");
const list = h.agents();
if (!list.length) { h.notify("Agents (JS)", "no agents"); process.exit(0); }
const choice = h.pick("Go to agent", list.map((a) => `${a.agent} ${a.pane_id}`));
const picked = typeof choice === "string" ? choice : (choice.result || {}).value || "";
const pane = picked.split(" ").pop();
if (pane) h.focus(pane);
