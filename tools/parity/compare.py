#!/usr/bin/env python3
"""Side-by-side parity check: the same scenario, through herdr's own CLI,
against a real herdr server and against herdr-tuios. Each side uses its own
ids (captured from its replies); the report compares, per step, whether
both succeeded and whether the result types match.

usage: compare.py --herdr-env K=V ... --tuios-env K=V ... --repo PATH --plugin PATH
"""
import argparse, json, os, re, subprocess, sys, time

ap = argparse.ArgumentParser()
ap.add_argument("--herdr-env", action="append", default=[])
ap.add_argument("--tuios-env", action="append", default=[])
ap.add_argument("--herdr-args", default="")
ap.add_argument("--tuios-cli", default="herdr", help="CLI for the herdr-tuios side (herdr's own by default)")
ap.add_argument("--repo", required=True)
ap.add_argument("--plugin", required=True)
a = ap.parse_args()


def side_env(pairs):
    env = dict(os.environ)
    for p in pairs:
        k, v = p.split("=", 1)
        env[k] = v
    return env


SIDES = {
    "herdr": (side_env(a.herdr_env), a.herdr_args.split(), "herdr"),
    "tuios": (side_env(a.tuios_env), [], a.tuios_cli),
}


def run(side, args):
    env, pre, cli = SIDES[side]
    p = subprocess.run([cli, *pre, *args], env=env, capture_output=True, text=True, timeout=60)
    out = p.stdout.strip().splitlines()
    doc = None
    for line in reversed(out):
        try:
            doc = json.loads(line)
            break
        except Exception:
            pass
    return p.returncode, doc, (p.stdout + p.stderr).strip()


def rtype(doc):
    if not isinstance(doc, dict):
        return None
    if "result" in doc and isinstance(doc["result"], dict):
        return doc["result"].get("type")
    if "error" in doc:
        return "error:" + str(doc["error"].get("code"))
    return None


def get(doc, *path):
    x = doc
    for k in path:
        if isinstance(x, dict):
            x = x.get(k)
        elif isinstance(x, list) and isinstance(k, int) and k < len(x):
            x = x[k]
        else:
            return None
    return x


# The scenario. Each step: (label, argv template, capture dict var->path).
# Templates use {VAR} filled per side.
STEPS = [
    ("workspace list", "workspace list", {}),
    ("workspace create", "workspace create --cwd {REPO} --label cmp --no-focus",
     {"W": ("result", "workspace", "workspace_id"), "P1": ("result", "root_pane", "pane_id")}),
    ("workspace get", "workspace get {W}", {}),
    ("workspace focus", "workspace focus {W}", {}),
    ("workspace rename", "workspace rename {W} cmp2", {}),
    ("workspace report-metadata", "workspace report-metadata {W} --source cmp --token k=v", {}),
    ("tab create", "tab create --workspace {W} --label t2",
     {"T2": ("result", "tab", "tab_id"), "P2": ("result", "root_pane", "pane_id")}),
    ("tab get", "tab get {T2}", {}),
    ("tab rename", "tab rename {T2} tt", {}),
    ("tab list", "tab list --workspace {W}", {}),
    ("tab focus", "tab focus {T2}", {}),
    ("pane list", "pane list --workspace {W}", {}),
    ("pane get", "pane get {P2}", {}),
    ("pane current", "pane current --pane {P2}", {}),
    ("pane split right", "pane split {P2} --direction right", {"P3": ("result", "pane", "pane_id")}),
    ("pane split down", "pane split {P3} --direction down --no-focus", {"P4": ("result", "pane", "pane_id")}),
    ("pane layout", "pane layout --pane {P3}", {}),
    ("pane neighbor", "pane neighbor --direction left --pane {P3}", {}),
    ("pane edges", "pane edges --pane {P3}", {}),
    ("pane focus dir", "pane focus --direction left --pane {P3}", {}),
    ("pane resize", "pane resize --direction right --pane {P2}", {}),
    ("pane zoom on", "pane zoom {P2} --on", {}),
    ("pane zoom off", "pane zoom {P2} --off", {}),
    ("pane rename", "pane rename {P2} lbl", {}),
    ("pane rename clear", "pane rename {P2} --clear", {}),
    ("pane swap dir", "pane swap --direction right --pane {P2}", {}),
    ("pane swap ids", "pane swap --source-pane {P2} --target-pane {P3}", {}),
    ("pane input", "pane input {P2} --right-click pane", {}),
    ("pane send-text", "pane send-text {P2} echo-cmp", {}),
    ("pane send-keys", "pane send-keys {P2} Enter", {}),
    ("pane run", "pane run {P3} 'echo run-cmp'", {}),
    ("pane wait-output", "pane wait-output {P3} --match run-cmp --source recent --timeout 8000", {}),
    ("pane read", "pane read {P3} --source recent --lines 20", {}),
    ("pane process-info", "pane process-info --pane {P3}", {}),
    ("pane report-agent", "pane report-agent {P4} --source cmp --agent claude --state working", {}),
    ("agent list", "agent list", {}),
    ("agent get", "agent get {P4}", {}),
    ("agent read", "agent read {P4} --lines 5", {}),
    ("agent send-keys", "agent send-keys {P4} Enter", {}),
    ("agent rename", "agent rename {P4} bob", {}),
    ("agent focus", "agent focus {P4}", {}),
    ("agent wait", "agent wait {P4} --until working --timeout 3000", {}),
    ("pane release-agent", "pane release-agent {P4} --source cmp --agent claude", {}),
    ("pane report-metadata", "pane report-metadata {P2} --source cmp --token a=b", {}),
    ("pane move new-tab", "pane move {P4} --new-tab --workspace {W} --label moved", {}),
    ("pane move tab", "pane move {P4} --tab {T2} --split down", {}),
    ("notification show", "notification show hello --body cmp", {}),
    ("worktree list", "worktree list --workspace {W}", {}),
    ("worktree create", "worktree create --workspace {W} --branch cmp-{SIDE} --no-focus",
     {"WT": ("result", "workspace", "workspace_id")}),
    ("worktree open", "worktree open --workspace {W} --branch cmp-{SIDE} --no-focus", {}),
    ("worktree remove", "worktree remove --workspace {WT} --force", {}),
    ("plugin link", "plugin link {PLUGIN}", {}),
    ("plugin list", "plugin list --json", {}),
    ("plugin action list", "plugin action list --plugin hello", {}),
    ("plugin action invoke", "plugin action invoke greet --plugin hello", {}),
    ("plugin log list", "plugin log list --plugin hello", {}),
    ("plugin disable", "plugin disable hello", {}),
    ("plugin enable", "plugin enable hello", {}),
    ("plugin unlink", "plugin unlink hello", {}),
    ("server reload-config", "server reload-config", {}),
    ("server agent-manifests", "server agent-manifests --json", {}),
    ("terminal title set", "terminal title set cmp", {}),
    ("terminal title clear", "terminal title clear", {}),
    ("pane close", "pane close {P3}", {}),
    ("tab close", "tab close {T2}", {}),
    ("workspace close", "workspace close {W}", {}),
]

import shlex

vars_ = {s: {"REPO": a.repo, "PLUGIN": a.plugin, "SIDE": s} for s in SIDES}
rows = []
for label, tmpl, cap in STEPS:
    row = {"step": label}
    for s in SIDES:
        try:
            argv = shlex.split(tmpl.format(**vars_[s]))
        except KeyError as e:
            row[s] = ("skip", f"missing {e}", "", None)
            continue
        code, doc, text = run(s, argv)
        t = rtype(doc)
        if t is None:
            t = "exit0" if code == 0 else "exit%d" % code
        row[s] = (t, code, text[:160], doc)
        for k, path in cap.items():
            v = get(doc, *path)
            if v:
                vars_[s][k] = v
    rows.append(row)
    time.sleep(0.15)

def keys(x, depth=0, prefix=""):
    out = set()
    if isinstance(x, dict) and depth < 3:
        for k, v in x.items():
            out.add(prefix + k)
            out |= keys(v, depth + 1, prefix + k + ".")
    elif isinstance(x, list) and x and depth < 3:
        out |= keys(x[0], depth, prefix)
    return out

ok = 0
missing_total = 0
for r in rows:
    h, t = r["herdr"], r["tuios"]
    same = h[0] == t[0]
    ok += same
    mark = "OK " if same else "DIFF"
    print(f"{mark} {r['step']:28} herdr={h[0]!s:28} tuios={t[0]!s:28}")
    if not same:
        print(f"      herdr: {h[2]}")
        print(f"      tuios: {t[2]}")
    elif isinstance(h[3], dict) and isinstance(t[3], dict):
        miss = sorted(keys(h[3].get("result")) - keys(t[3].get("result")))
        if miss:
            missing_total += 1
            print(f"      fields herdr has, tuios lacks: {', '.join(miss)}")
print(f"\n{ok}/{len(rows)} steps match; {missing_total} with missing fields")
