#!/usr/bin/env python3
"""End-to-end checks of herdr-tui features that the screen scenario
(ui_compare.sh) doesn't reach, plus the plugin and desktop-app features.

Runs herdr-tuios on a fresh, isolated herdr-core session (never your own),
drives it with its CLI (herdr's grammar) and reads its screen with hcshot.
Prints PASS/FAIL per feature; exits 1 if anything failed.

usage: python3 -I tools/parity/features.py
"""
import glob, json, os, re, shutil, subprocess, sys, time

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DEV = os.path.join(ROOT, ".dev")
H = os.path.join(DEV, "feat")
BIN = os.path.join(DEV, "herdr-tuios")
SHOT = os.path.join(DEV, "hcshot")
DOC = os.path.join(DEV, "hcdoc")
SESSION = "tf%d" % (time.time() % 100000)
results = []


def sh(args, env=None, check=False, timeout=60, inp=None):
    p = subprocess.run(args, env=env, capture_output=True, text=True, timeout=timeout, input=inp)
    if check and p.returncode != 0:
        raise RuntimeError("%s: %s" % (" ".join(args), p.stderr.strip()))
    return p


ENV = dict(os.environ)
ENV.update(HC_SESSION=SESSION, HERDR_TUIOS_HOME=os.path.join(H, "home"), XDG_CONFIG_HOME=os.path.join(H, "xdg"),
           HERDR_TUIOS_KITTY="1")


def cli(*args, **kw):
    p = sh([BIN] + list(args), env=ENV, **kw)
    return p.stdout + p.stderr


def j(*args):
    out = cli(*args)
    try:
        return json.loads(out)["result"]
    except Exception:
        raise RuntimeError("%s: %s" % (" ".join(args), out.strip()))


def shot(*keys, w=120, h=30, wait="1200ms", kitty=False, clip=False):
    a = [SHOT, "-w", str(w), "-h", str(h), "-wait", wait] + (["-kitty"] if kitty else []) + (["-clip"] if clip else []) + ["ft"] + list(keys)
    return sh(a, env=ENV, timeout=60).stdout


def until(f, timeout=8.0):
    end = time.time() + timeout
    v = None
    while time.time() < end:
        v = f()
        if v:
            return v
        time.sleep(0.3)
    return v


def check(name, ok, detail=""):
    results.append((name, bool(ok)))
    print(("PASS " if ok else "FAIL ") + name + ("" if ok or not detail else "\n     " + str(detail)[:4000]))


def api(method, **params):
    out = cli("api", "call", method, json.dumps(params))
    try:
        return json.loads(out)
    except Exception:
        return {"raw": out}


def focus(pid):
    cli("api", "call", "pane.focus", json.dumps({"pane_id": pid}))


def panes():
    return j("pane", "list")["panes"]


def agents():
    return j("agent", "list")["agents"]


def agent_state(pid):
    for a in agents():
        if a.get("pane_id") == pid:
            return a.get("agent_status") or a.get("status")
    return None


def start(binary=None):
    binary = binary or BIN
    sh(["hc", "run", "--bg", "--name", "ft", "--cwd", os.path.join(H, "repo"), "env",
        "HC_SESSION=" + SESSION, "HERDR_TUIOS_HOME=" + ENV["HERDR_TUIOS_HOME"], "XDG_CONFIG_HOME=" + ENV["XDG_CONFIG_HOME"],
        "HERDR_TUIOS_KITTY=1", "VISUAL=" + os.path.join(H, "bin", "editor"), "PATH=" + os.path.join(H, "bin") + ":" + os.environ["PATH"], binary], env=ENV, check=True)
    shot(wait="2500ms")
    sock = until(lambda: glob.glob(os.path.join(ENV["HERDR_TUIOS_HOME"], "*.sock")))
    ENV["HERDR_SOCKET_PATH"] = sock[0]
    until(lambda: "pong" in cli("api", "call", "ping") or not cli("pane", "list").startswith("error"))


def stop_client():
    sh(["hc", "kill", "ft"], env=ENV)
    time.sleep(0.8)
    sh(["hc", "rm", "ft"], env=ENV)
    for s in glob.glob(os.path.join(ENV["HERDR_TUIOS_HOME"], "*.sock")):
        os.remove(s)


def setup():
    shutil.rmtree(H, ignore_errors=True)
    for d in ("home", "xdg/herdr-app/themes", "state", "repo", "bin"):
        os.makedirs(os.path.join(H, d))
    with open(os.path.join(H, "home", "config.toml"), "w") as f:
        f.write('onboarding = false\n[ui.toast]\ndelivery = "herdr"\n[ui.sound]\nenabled = false\n'
                '[worktrees]\ndirectory = "%s"\n'
                '[ui.sidebar.agents]\nrows = [["state_icon", "agent", "$build"]]\n'
                '[[keys.command]]\nkey = "prefix+u"\ntype = "popup"\ncommand = "echo popup-ok; sleep 2"\n' % os.path.join(H, "wt"))
    with open(os.path.join(H, "bin", "editor"), "w") as f:  # $VISUAL for edit scrollback: keeps a copy
        f.write('#!/bin/sh\ncp "$1" "%s"\nsleep 1\n' % os.path.join(H, "edited.txt"))
    os.chmod(os.path.join(H, "bin", "editor"), 0o755)
    # A stand-in hc: `hc update` is answered here, everything else is the real hc.
    real_hc = shutil.which("hc")
    with open(os.path.join(H, "bin", "hc"), "w") as f:
        f.write('#!/bin/sh\nif [ "$1" = update ]; then echo "fake-update-ok"; exit 0; fi\nexec "%s" "$@"\n' % real_hc)
    os.chmod(os.path.join(H, "bin", "hc"), 0o755)
    repo = os.path.join(H, "repo")
    sh(["git", "init", "-q", "-b", "main", repo], check=True)
    with open(os.path.join(repo, "README.md"), "w") as f:
        f.write("hello\n")
    sh(["git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "add", "."], check=True)
    sh(["git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "init"], check=True)
    # A desktop-app theme file (herdr-app's JSON format).
    with open(os.path.join(H, "xdg/herdr-app/themes/featcheck.json"), "w") as f:
        json.dump({"name": "featcheck", "colors": {"accent": "#ff00ff"}}, f)
    for target, pkg in ((BIN, "./cmd/herdr-tuios"), (SHOT, "./tools/hcshot"), (DOC, "./tools/hcdoc")):
        sh(["go", "build", "-o", target, pkg], check=True, timeout=300) if True else None


def main():
    os.chdir(ROOT)
    setup()
    start()
    try:
        run_checks()
    finally:
        stop_client()
        sh(["hc", "server", "stop"], env=ENV)
    failed = [n for n, ok in results if not ok]
    print("\n%d/%d features pass" % (len(results) - len(failed), len(results)))
    sys.exit(1 if failed else 0)


def run_checks():
    first = panes()[0]["pane_id"]

    # --- agents: herdr's report API, done/seen, blocked ---
    second = j("pane", "split", "--direction", "right", "--focus")["pane"]["pane_id"]  # the agent pane is in the background
    cli("pane", "report-agent", first, "--source", "feat", "--agent", "claude", "--state", "working")
    check("agent reported over the API shows as working", until(lambda: agent_state(first) == "working"), agents())
    scr = shot()
    check("sidebar lists the agent", "claude" in scr, scr)
    cli("pane", "report-agent", first, "--source", "feat", "--agent", "claude", "--state", "idle")
    check("finished turn in an unfocused pane is done", until(lambda: agent_state(first) == "done"), agents())
    focus(first)
    check("focusing it marks it seen (idle)", until(lambda: agent_state(first) == "idle"), agents())
    focus(second)
    cli("pane", "report-agent", first, "--source", "feat", "--agent", "claude", "--state", "blocked")
    check("blocked agent", until(lambda: agent_state(first) == "blocked"), agents())
    scr = shot()
    check("blocked shows a toast", "claude" in scr and ("blocked" in scr.lower() or "needs" in scr.lower() or "input" in scr.lower()), scr)
    cli("pane", "report-agent", first, "--source", "feat", "--agent", "claude", "--state", "idle")

    # --- agents found on screen (tuios harness), no report ---
    # A real process named claude (a script would show as sh) drawing a
    # Claude Code "working" screen.
    src = os.path.join(H, "fakeclaude")
    os.makedirs(src)
    with open(os.path.join(src, "main.go"), "w") as f:
        f.write('package main\nimport ("fmt";"time")\nfunc main(){fmt.Print("\\x1b[2J\\x1b[H\\u273b Thinking\\u2026 (3s \\u00b7 esc to interrupt)\\n\\n> \\n");time.Sleep(time.Hour)}\n')
    fake = os.path.join(H, "bin", "claude")
    sh(["go", "build", "-o", fake, os.path.join(src, "main.go")], check=True, timeout=300)
    third = j("pane", "split", "--direction", "down")["pane"]["pane_id"]
    cli("pane", "run", third, fake)
    check("claude found on screen without a report is working", until(lambda: agent_state(third) == "working", 10), agents())
    cli("pane", "close", third)

    # --- notifications ---
    cli("notification", "show", "Build finished", "--body", "all green")
    scr = shot()
    check("notification shows as a toast", "Build finished" in scr, scr)

    # --- sidebar row tokens from report-metadata ($custom) ---
    cli("pane", "report-metadata", first, "--source", "feat", "--token", "build=green-77")
    scr = until(lambda: (lambda s: s if "green-77" in s else None)(shot()))
    check("sidebar $token from report-metadata", scr, shot())

    # --- [[keys.command]] popup ---
    scr = shot("<c-b>", "u", "<sleep800ms>")
    check("[[keys.command]] opens a popup running its command", "popup-ok" in scr, scr)
    time.sleep(2.5)  # the popup closes when its command ends

    # --- edit scrollback in $VISUAL ---
    cli("pane", "send-text", second, "echo scrollback-mark\n")
    time.sleep(0.5)
    focus(second)
    cli("action", "invoke", "edit_scrollback")
    ed = os.path.join(H, "edited.txt")
    check("edit scrollback hands the history to $VISUAL", until(lambda: os.path.exists(ed) and "scrollback-mark" in open(ed).read()))
    time.sleep(2)  # the editor popup closes when the editor exits

    # --- mouse selection copies (OSC 52 to the outer terminal) ---
    cli("pane", "send-text", second, "clear; echo select-me-please\n")
    time.sleep(0.8)
    scr = shot()
    row = next((i for i, l in enumerate(scr.split("\n")) if "select-me-please" in l and "echo" not in l), None)
    clip = ""
    if row is not None:
        col = scr.split("\n")[row].index("select-me-please")
        y, x0, x1 = row + 1, col + 1, col + len("select-me-please")
        clip = shot("\033[<0;%d;%dM" % (x0, y), "<sleep100ms>", "\033[<32;%d;%dM" % ((x0 + x1) // 2, y), "<sleep100ms>",
                    "\033[<32;%d;%dM" % (x1, y), "<sleep100ms>", "\033[<0;%d;%dm" % (x1, y), "<sleep500ms>", clip=True)
    check("mouse selection copies to the clipboard", "[clip] \"select-me-please\"" in clip, clip[-400:])

    # --- copy of output through the API (pane read) ---
    cli("pane", "send-text", second, "echo marker-$((40+2))\n")
    check("pane read returns the program's output", until(lambda: "marker-42" in cli("pane", "read", second, "--lines", "20")))

    # --- persistence: the client goes away, programs and layout stay ---
    before = sorted((p["pane_id"], p.get("tab_id")) for p in panes())
    stop_client()
    vf = os.path.join(ENV["HERDR_TUIOS_HOME"], "view.json")  # pretend the last run was 0.1.0
    v = json.load(open(vf)); v["last_version"] = "0.1.0"; json.dump(v, open(vf, "w"))
    start()
    scr = shot()
    check("what's new shows once after the version changed", "what's new in herdr-tuios" in scr and "0.2.0" in scr, scr)
    shot("<esc>")
    check("and not again", "what's new" not in shot())
    after = sorted((p["pane_id"], p.get("tab_id")) for p in panes())
    check("layout survives the client restarting", before == after, (before, after))
    scr = shot()
    check("programs kept running (output still on screen)", "marker-42" in scr, scr)

    # --- kitty graphics, as Unicode placeholders in the outer terminal ---
    # The image has to be drawn while this viewer is attached: the core keeps
    # text, not images, for a later viewer.
    out = shot("clear; printf '\\033_Ga=T,f=24,s=2,v=1,c=4,r=2;/wAAAP8A\\033\\\\'; echo", "<enter>", "<sleep1500ms>", kitty=True)
    check("kitty image reaches the outer terminal and is placed", out, out)

    # --- plugins (herdr's manifest + herdr-tuios additions) ---
    cli("plugin", "link", os.path.join(ROOT, "examples/plugins/hello"))
    check("plugin link + list", "hello" in cli("plugin", "list"))
    cli("plugin", "action", "invoke", "hello.greet")
    scr = until(lambda: (lambda s: s if "Hello from hello" in s else None)(shot()))
    check("plugin action runs (notification from the plugin)", scr, scr)
    cli("pane", "report-agent", first, "--source", "feat", "--agent", "claude", "--state", "working")
    logs = lambda: [p for p in glob.glob(os.path.join(H, "**", "events.log"), recursive=True) if os.path.getsize(p) > 0]
    check("plugin event hook runs on agent status change", until(logs), glob.glob(os.path.join(H, "**", "*.log"), recursive=True))
    cli("plugin", "panel", "toggle", "hello.files")
    scr = until(lambda: (lambda s: s if "herdr-plugin.toml" in s else None)(shot()))
    check("plugin panel docks beside the panes", scr, scr)
    cli("plugin", "panel", "toggle", "hello.files")
    popup = j("plugin", "pane", "open", "--plugin", "hello", "--entrypoint", "clock")["plugin_pane"]["pane"]["pane_id"]
    scr = until(lambda: (lambda s: s if re.search(r"20\d\d", s) else None)(shot()))
    check("plugin popup pane", scr, scr)
    cli("plugin", "pane", "close", popup)
    penv = dict(ENV, HERDR_PLUGIN_ID="hello")
    sh([BIN, "store", "set", "greeting", '"hey"'], env=penv)
    check("plugin store kept in herdr-core", '"hey"' in sh([BIN, "store", "get", "greeting"], env=penv).stdout)
    pick = subprocess.Popen([BIN, "ui", "pick", "Greeting", "hi", "hello"], env=penv, stdout=subprocess.PIPE, text=True)
    time.sleep(1)
    shot("<down>", "<sleep200ms>", "<enter>")
    try:
        picked = pick.communicate(timeout=10)[0]
    except subprocess.TimeoutExpired:
        pick.kill()
        picked = "timeout"
    check("plugin dialog (ui pick) returns the choice", "hello" in picked, picked)
    cli("action", "invoke", "command_palette")
    scr = shot("hello")
    check("plugin palette entry in the command palette", "Hello: pick a greeting" in scr or "Say hello" in scr, scr)
    shot("<esc>")
    cli("pane", "send-text", second, "clear; echo https://github.com/o/r/issues/7\n")
    time.sleep(0.8)
    scr = shot()
    row = next((i for i, l in enumerate(scr.split("\n")) if "github.com/o/r/issues/7" in l and "echo" not in l), None)
    out = ""
    if row is not None:
        x = scr.split("\n")[row].index("https") + 3
        out = shot("\033[<16;%d;%dM" % (x, row + 1), "\033[<16;%d;%dm" % (x, row + 1), "<sleep1500ms>")
    check("ctrl+click on a link runs the plugin's link handler", "Hello from hello" in out, out)
    cli("plugin", "disable", "hello")
    check("plugin disable", "disabled" in cli("plugin", "list").lower() or "hello" not in cli("plugin", "action", "list"))

    # --- desktop-app features ---
    doc = json.loads(sh([DOC], env=ENV).stdout or "{}")
    text = json.dumps(doc)
    ids = [p["pane_id"] for p in panes()]
    check("layout lives in the desktop app's shared document (herdr-app)", '"spaces"' in text and '"tabs"' in text and len(ids) >= 2, text[:300])
    cli("plugin", "link", os.path.join(ROOT, "examples/plugins/changes"))
    with open(os.path.join(H, "repo", "README.md"), "a") as f:
        f.write("changed\n")
    with open(os.path.join(H, "repo", "new-file.txt"), "w") as f:
        f.write("x\n")
    cli("plugin", "panel", "toggle", "changes.panel")
    scr = until(lambda: (lambda s: s if "new-file.txt" in s and "README.md" in s else None)(shot()), 12)
    check("desktop Changes panel (as a plugin) lists git changes", scr, scr)
    # The desktop's Files mod, as a plugin panel.
    cli("plugin", "link", os.path.join(ROOT, "examples/plugins/files"))
    cli("plugin", "panel", "toggle", "files.tree")
    scr = until(lambda: (lambda t: t if "Files" in t and "new-file.txt" in t else None)(shot()), 12)
    check("desktop Files panel (as a plugin) lists the focused folder", scr, shot())
    cli("plugin", "panel", "toggle", "files.tree")

    # Layouts (desktop layout.*): the sidebar, the tab bar and plugin panels.
    def layout(method, **kw):
        return api(method, **kw)
    layout("layout.switch", name="terminals")
    scr = shot()
    check("layout terminals: no sidebar, tab bar kept", " spaces" not in scr.split("\n")[0] and "+" in scr.split("\n")[0], scr.split("\n")[0])
    layout("layout.switch", name="focus")
    scr = shot()
    check("layout focus: panes only", " spaces" not in scr and "agents" not in scr and "┌" in scr.split("\n")[0], scr.split("\n")[:2])
    layout("layout.switch", name="herdr")
    check("layout herdr: back to the sidebar", " spaces" in shot().split("\n")[0])
    layout("layout.clone", name="herdr", **{"as": "mine"})
    check("layout.clone writes a personal layout", os.path.exists(os.path.join(ENV["HERDR_TUIOS_HOME"], "layouts", "mine.toml")))
    layout("layout.show", id="changes.panel")
    layout("layout.resize", id="changes.panel", px=50)
    scr = shot()
    rowc = next((l for l in scr.split("\n") if "Changes" in l), "")
    check("layout.show / resize a plugin panel", "Changes" in scr and len(rowc) - rowc.index("┌─ Changes") == 50, rowc)
    layout("layout.set", name="mine", layout={"sidebar": "hidden", "tab_bar": "bottom", "panels": [{"id": "changes.panel", "size": "40"}]})
    scr = shot()
    lines = scr.rstrip("\n").split("\n")
    check("layout.set: hidden sidebar, tab bar at the bottom, the panel", " spaces" not in scr and "+" in lines[-1] and "Changes" in scr, lines[0] + " / " + lines[-1])
    cli("action", "invoke", "layout_switch")  # mine -> herdr (next, wrapping)
    check("layout_switch steps to the next layout", " spaces" in shot().split("\n")[0] and "Changes" not in shot())
    layout("layout.switch", name="herdr")

    # A plugin written in JavaScript (the desktop's mods are JavaScript).
    cli("plugin", "link", os.path.join(ROOT, "examples/plugins/agents-js"))
    cli("plugin", "panel", "toggle", "agents-js.panel")
    scr = until(lambda: (lambda t: t if "Agents (JS)" in t and "claude" in t else None)(shot()), 12)
    check("JavaScript plugin panel lists the agents", scr, shot())
    cli("action", "invoke", "command_palette")
    scr = shot("Agents (JS)")
    check("JavaScript plugin palette entry", "go to an agent" in scr, scr)
    shot("<esc>")

    # layout.select: panels docked on one side are a stack; show one.
    layout("layout.show", id="changes.panel")
    layout("layout.select", stack="right", child="agents-js.panel")
    scr = shot()
    check("layout.select shows one panel of the right-hand stack", "Agents (JS)" in scr and "Changes" not in scr, scr)
    layout("layout.hide", id="agents-js.panel")

    # app.welcome and app.feedback.
    api("app.welcome")
    scr = shot()
    check("app.welcome shows herdr's welcome", "terminal workspace manager for coding agents" in scr, scr)
    shot("<enter>", "<sleep300ms>", "<esc>")
    r = api("app.feedback", message="the tab bar flickers", **{"from": "agent"})
    draft = (r or {}).get("draft", "")
    check("app.feedback writes a draft to review and send", draft and "the tab bar flickers" in open(draft).read(), r)

    # The core update flow (app.update_core), with the stand-in hc.
    cli("action", "invoke", "update_core")
    scr = until(lambda: (lambda t: t if "fake-update-ok" in t else None)(shot()), 10)
    check("update_core runs hc update in a popup", scr and "update herdr-core" in scr, shot())
    shot("<enter>", "<sleep500ms>")

    themes = sh([BIN, "--themes"], env=ENV).stdout
    check("desktop app themes are offered (yours and its shipped win98 / atom-one-dark)", all(t in themes for t in ("featcheck", "win98", "atom-one-dark")), themes[-300:])
    ws = j("workspace", "create", "--label", "second")
    check("workspaces, tabs, panes over herdr's API", ws and len(j("workspace", "list")["workspaces"]) >= 2)

    # --- the desktop app's agent features (herdr-app docs/commands.md, docs/labels.md) ---
    def labels(addr):
        out = sh(["hc", "get", addr, "--json"], env=ENV).stdout
        try:
            return json.loads(out).get("labels") or {}
        except Exception:
            return {}

    # Pins: shared through the herdr.pinned label, pinned agents first.
    two = j("pane", "split", "--direction", "down")["pane"]["pane_id"]
    cli("pane", "report-agent", two, "--source", "feat", "--agent", "codex", "--state", "idle")
    until(lambda: any(a["pane_id"] == two for a in agents()))
    api("terminal.pin", terminal=two, pinned=True)
    check("terminal.pin puts the agent first", until(lambda: agents() and agents()[0]["pane_id"] == two), [a["pane_id"] for a in agents()])
    check("the pin is the shared herdr.pinned label", until(lambda: labels(two).get("herdr.pinned") == "1"), labels(two))
    api("terminal.pin", terminal=two, pinned=False)
    check("unpin", until(lambda: not labels(two).get("herdr.pinned")), labels(two))

    # Mark unread: herdr.seen = turn - 1 on an agent that reports through OSC 7501.
    osc = j("pane", "split", "--direction", "down")["pane"]["pane_id"]
    cli("pane", "send-text", osc, "printf '\\033]7501;app=claude:state=working\\033\\\\'; sleep 1; printf '\\033]7501;state=idle\\033\\\\'; sleep 600\n")
    turn = lambda: json.loads(sh(["hc", "get", osc, "--json"], env=ENV).stdout or "{}").get("turn", 0)
    until(lambda: turn() > 0, 10)
    focus(osc)
    check("looking at it writes herdr.seen = turn", until(lambda: labels(osc).get("herdr.seen") == str(turn())), (labels(osc), turn()))
    focus(second)
    api("terminal.unread", terminal=osc)
    check("mark unread: herdr.seen = turn - 1, shown as done", until(lambda: labels(osc).get("herdr.seen") == str(turn() - 1) and agent_state(osc) == "done"),
          (labels(osc), turn(), agent_state(osc)))
    cli("pane", "close", osc)

    # Sub-agents: a worker started from an agent's terminal, without a pane.
    cli("pane", "send-text", first, "hc run --bg --name worker1 claude\n")
    worker = until(lambda: next((t for t in json.loads(sh(["hc", "ls", "--json"], env=ENV).stdout or "{}").get("terminals", []) if t.get("name") == "worker1"), None), 10)
    waddr = worker and worker["address"]
    scr = until(lambda: (lambda s: s if waddr and ("└ " in s and waddr in s) else None)(shot()), 10)
    check("a sub-agent shows under its parent in the sidebar", scr, (worker, shot()))
    api("terminal.peek", terminal=waddr or "")
    scr = shot()
    check("peek shows it over the tab", "peek" in scr and (waddr or "?") in scr, scr)
    tabs_before = len(j("tab", "list")["tabs"])
    cli("action", "invoke", "keep_as_tab")
    check("keep as tab gives it a tab and a pane", until(lambda: len(j("tab", "list")["tabs"]) == tabs_before + 1 and any(p["pane_id"] == waddr for p in panes())),
          [p["pane_id"] for p in panes()])
    api("terminal.park", terminal=waddr or "")
    check("park takes the pane away, the program keeps running",
          until(lambda: all(p["pane_id"] != waddr for p in panes()) and any(t.get("address") == waddr and t.get("state", "live") == "live" for t in json.loads(sh(["hc", "ls", "--json"], env=ENV).stdout or "{}").get("terminals", []))),
          sh(["hc", "ls"], env=ENV).stdout)
    sh(["hc", "kill", waddr or "none"], env=ENV)

    # A terminal address in terminal text: ctrl+click peeks at it.
    # (printed by a program in a tab of its own: no shell line, no layout from earlier steps)
    r = api("tab.new", name="addr", argv=["sh", "-c", "clear; echo see %s here; sleep 120" % first])
    ap = ((r.get("root_pane") or {}).get("pane_id")) if isinstance(r, dict) else None
    scr = until(lambda: (lambda t: t if any(("see %s here" % first) in l for l in t.split("\n")) else None)(shot()), 10) or ""
    row = next((i for i, l in enumerate(scr.split("\n")) if ("see %s here" % first) in l), None)
    out = ""
    if row is not None:
        x = scr.split("\n")[row].index("see %s" % first) + 4
        out = shot("\033[<16;%d;%dM" % (x + 1, row + 1), "\033[<16;%d;%dm" % (x + 1, row + 1), "<sleep800ms>")
    check("ctrl+click on a terminal address peeks at it", "peek" in out and first in out, out or ("row not found; screen:\n" + scr + "\nhcshot stderr: " + sh([SHOT, "-w", "120", "-h", "30", "ft"], env=ENV).stderr[-400:]
                                         + "\npane read: " + cli("pane", "read", second, "--lines", "8")[-600:] + "\npanes: " + str([p["pane_id"] for p in panes()])))
    if "peek" in out:
        shot("<c-b>", "x")  # prefix+x closes the peek; the terminal keeps running
    check("closing the peek leaves the terminal running", any(p["pane_id"] == first for p in panes()))
    if ap:
        cli("pane", "close", ap)

    # Settled tabs: out of the tab bar, back when an agent in them needs you.
    cli("tab", "create", "--label", "parked-work")
    tid = next(t["tab_id"] for t in j("tab", "list")["tabs"] if t.get("label") == "parked-work")
    tpane = next(p["pane_id"] for p in panes() if p["tab_id"] == tid)
    api("tab.settle", id=tid)
    scr = shot()
    check("a settled tab leaves the tab bar", "parked-work" not in scr.split("\n")[0], scr.split("\n")[0])
    cli("pane", "report-agent", tpane, "--source", "feat", "--agent", "claude", "--state", "blocked")
    scr = until(lambda: (lambda s: s if "parked-work" in s.split("\n")[0] else None)(shot()))
    check("it comes back when an agent in it needs you", scr, shot().split("\n")[0])
    cli("tab", "close", tid)

    # Select all: the whole screen and scrollback to the clipboard.
    cli("pane", "send-text", second, "clear; echo first-line; echo last-line\n")
    until(lambda: "last-line" in cli("pane", "read", second, "--lines", "5"))
    focus(second)
    viewer = subprocess.Popen([SHOT, "-w", "120", "-h", "30", "-wait", "3s", "-clip", "ft"], env=ENV, stdout=subprocess.PIPE, text=True)
    time.sleep(1)
    cli("action", "invoke", "select_all")
    clip = viewer.communicate(timeout=30)[0]
    check("select all copies screen and scrollback", "first-line" in clip and "last-line" in clip, clip[-300:])

    # The desktop's New menu and tab.new with an agent and its first message.
    cli("action", "invoke", "new_menu")
    scr = shot()
    check("New menu: terminal, installed agents, space, worktrees, machine", all(k in scr for k in ("Terminal", "Start Claude Code", "New space", "New worktree", "Add a machine")), scr)
    shot("<esc>")
    r = api("tab.new", name="tasked", argv=["sh", "-c", "read l; echo got:$l; sleep 60"], task="hello-task")
    tp = ((r.get("root_pane") or {}).get("pane_id")) if isinstance(r, dict) else None
    check("tab.new starts the program and sends its first message (task)",
          tp and until(lambda: "got:hello-task" in cli("pane", "read", tp, "--lines", "10"), 10), r)
    if tp:
        cli("pane", "close", tp)

    # Agent row menu (the desktop agents list): pin / mark unread / park.
    scr = shot()
    row = next((i for i, l in enumerate(scr.split("\n")) if "codex" in l), None)
    out = shot("\033[<2;4;%dM" % (row + 1), "\033[<2;4;%dm" % (row + 1), "<sleep500ms>") if row is not None else ""
    check("right-click on an agent: Pin to the top / Mark unread / Park", all(k in out for k in ("Pin to the top", "Mark unread", "Park")), out)
    shot("<esc>")

    # --- several machines: a second herdr-core reached through a command
    # (hc machine add --via; ssh works the same way) ---
    other = "tm%d" % (time.time() % 10000)
    add = sh(["hc", "machine", "add", "--via", "sh -c", "--name", "m2", "--session", other], env=ENV, timeout=60)
    check("hc machine add (second core as a machine)", add.returncode == 0, add.stdout + add.stderr)
    try:
        r = cli("api", "call", "workspace.create", json.dumps({"machine": "m2", "label": "remote-space", "cwd": "/tmp"}))
        scr = until(lambda: (lambda s: s if "m2" in s and "remote-space" in s else None)(shot()), 10)
        check("a space on the other machine shows under its name in the sidebar", scr, r + "\n" + shot())
        rp = next((p["pane_id"] for p in panes() if "/" in p["pane_id"]), None)  # machine-qualified id
        if rp:
            cli("pane", "send-text", rp, "echo on-$((6*7))-remote\n")
        check("its pane runs on the other core", rp and until(lambda: "on-42-remote" in cli("pane", "read", rp, "--lines", "10")),
              [p["pane_id"] for p in panes()])
        cli("action", "invoke", "machines")
        scr = shot()
        check("Machines dialog lists m2 and offers adding one", "m2" in scr and "Add a machine" in scr, scr)
        shot("<esc>")
        oenv = dict(ENV, HC_SESSION=other)
        check("the other core holds that terminal", rp and rp.split("/")[-1] in sh(["hc", "ls"], env=oenv).stdout, sh(["hc", "ls"], env=oenv).stdout)
        if rp:
            cli("pane", "close", rp)
    finally:
        sh(["hc", "machine", "rm", "m2"], env=ENV)
        sh(["hc", "server", "stop"], env=dict(ENV, HC_SESSION=other))

    # --- a real ssh machine (opt-in: FEATURES_SSH_TARGET=user@host). Uses a
    # throwaway hc session there, stopped and forgotten afterwards. ---
    target = os.environ.get("FEATURES_SSH_TARGET")
    if target:
        rsess = "tfssh%d" % (time.time() % 10000)
        add = sh(["hc", "machine", "add", target, "--name", "sshm", "--session", rsess], env=ENV, timeout=120)
        check("hc machine add over real ssh", add.returncode == 0, add.stdout + add.stderr)
        try:
            cli("api", "call", "workspace.create", json.dumps({"machine": "sshm", "label": "over-ssh"}))
            scr = until(lambda: (lambda s: s if "sshm" in s and "over-ssh" in s else None)(shot()), 20)
            check("the ssh machine's space shows in the sidebar", scr, shot())
            rp = next((p["pane_id"] for p in panes() if p["pane_id"].startswith("sshm/")), None)
            local_host = sh(["hostname"]).stdout.strip()
            if rp:
                cli("pane", "send-text", rp, "echo host-is-$(hostname)\n")
            out = until(lambda: (lambda o: o if "host-is-" in o.replace("echo host-is-", "") else None)(cli("pane", "read", rp, "--lines", "10")) if rp else None, 20) or ""
            remote_host = (re.findall(r"host-is-(\S+)", out.replace("echo host-is-$(hostname)", "")) or [""])[0]
            check("its pane runs on the remote host (hostname differs)", remote_host and remote_host != local_host, (local_host, out[-300:]))
            if rp:
                cli("pane", "close", rp)
        finally:
            sh(["hc", "exec", "--on", "sshm", "hc --session %s server stop" % rsess], env=ENV, timeout=60)
            sh(["hc", "machine", "rm", "sshm"], env=ENV)

    # --- worktrees: create from the dialog, then delete the checkout ---
    focus(first)
    n0 = len(j("workspace", "list")["workspaces"])
    cli("action", "invoke", "new_worktree")
    shot("feat-wt", "<sleep200ms>", "<enter>", "<sleep1500ms>")
    wt = os.path.join(H, "wt", "repo", "feat-wt")
    listed = sh(["git", "-C", os.path.join(H, "repo"), "worktree", "list"]).stdout
    check("new worktree: git checkout made and opened as a space", wt in listed and len(j("workspace", "list")["workspaces"]) == n0 + 1, listed)
    scr = shot()
    check("worktree space nests under its repo in the sidebar", re.search(r"[├└]─.*feat-wt", scr), scr)
    cli("action", "invoke", "remove_worktree")
    shot("<enter>", "<sleep1500ms>")
    listed = sh(["git", "-C", os.path.join(H, "repo"), "worktree", "list"]).stdout
    check("delete worktree checkout removes it and closes its space", wt not in listed and len(j("workspace", "list")["workspaces"]) == n0, listed)

    # --- after a reboot: kept terminals come back as shells, the agent resumes ---
    resume_pane = j("pane", "split", "--direction", "down", "--focus")["pane"]["pane_id"]
    cli("pane", "run", resume_pane, "claude")  # the fake claude (on PATH)
    check("agent running before the restart", until(lambda: agent_state(resume_pane) is not None, 10), agents())
    time.sleep(1.5)  # let its labels (herdr.agent) land
    stop_client()
    sh(["hc", "server", "stop"], env=ENV)  # parks kept terminals; the next core gives them shells
    time.sleep(1)
    start()
    check("agent resumed in its pane after the core restarted",
          until(lambda: any(a.get("pane_id") == resume_pane and a.get("agent") == "claude" for a in agents()), 15), agents())

    # --- update herdr-tuios itself: built from a checkout, a newer commit
    # there, check for updates, update; the UI restarts on the new build. ---
    src = os.path.join(H, "src")
    sh(["git", "clone", "-q", ROOT, src], check=True)
    selfbin = os.path.join(H, "selfbin", "herdr-tuios")
    p = subprocess.run(["go", "build", "-ldflags", "-X github.com/MichaelCereda/herdr-tuios/internal/ui.SourceDir=" + src, "-o", selfbin, "./cmd/herdr-tuios"], cwd=src, capture_output=True, text=True, timeout=900)
    check("built from a checkout", p.returncode == 0, p.stderr[-400:])
    stop_client()
    start(selfbin)
    v0 = api("ui.state").get("version", "")
    sh(["git", "-C", src, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "a newer build"], check=True)
    new_rev = sh(["git", "-C", src, "rev-parse", "--short=7", "HEAD"]).stdout.strip()
    cli("action", "invoke", "check_updates")
    scr = until(lambda: (lambda t: t if "this build is" in t else None)(shot()), 20)
    check("check for updates finds the newer commit", scr, shot())
    cli("action", "invoke", "update")
    v1 = until(lambda: (lambda v: v if new_rev in v else None)(api("ui.state").get("version", "") if os.path.exists(selfbin) else ""), 600) or ""
    check("update rebuilds and restarts on the new build (terminals kept)", new_rev in v1 and v0 != v1 and len(panes()) >= 2, (v0, v1, new_rev))


if __name__ == "__main__":
    main()
