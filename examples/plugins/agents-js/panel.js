// The panel: every agent with its state, redrawn every second.
const h = require("./herdr.js");
const mark = { working: "◐", blocked: "×", done: "✓", idle: "○" };
function draw() {
  let lines = ["\x1b[1mAgents (JS)\x1b[0m", ""];
  try {
    const list = h.agents();
    if (!list.length) lines.push("no agents");
    for (const a of list) lines.push(`${mark[a.agent_status] || "·"} ${a.agent || "agent"}  ${a.agent_status}  ${a.pane_id}`);
  } catch (e) {
    lines.push("error: " + e.message);
  }
  process.stdout.write("\x1b[H\x1b[2J" + lines.join("\n"));
}
draw();
setInterval(draw, 1000);
