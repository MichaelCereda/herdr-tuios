#!/usr/bin/env python3
"""Record the request a CLI sends for each command line.

usage: record.py <cli-binary> <cases-file> <out.json>
cases-file: one command per line (shell words). The CLI is pointed at a
socket here (HERDR_SOCKET_PATH) that records the first request line and
answers with a generic error, so nothing runs anywhere.
"""
import json, os, shlex, socket, subprocess, sys, tempfile, threading

cli, cases_file, out_path = sys.argv[1:4]
d = tempfile.mkdtemp(prefix="hrec")
path = os.path.join(d, "s.sock")
srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
srv.bind(path)
srv.listen(16)
got = []


def serve():
    while True:
        try:
            c, _ = srv.accept()
        except OSError:
            return
        f = c.makefile("rwb")
        while True:
            line = f.readline()
            if not line:
                break
            req = json.loads(line)
            if req.get("method") == "ping":  # the CLI's protocol check
                reply = {"id": req.get("id", ""), "result": {"type": "pong", "version": "0.9.5", "protocol": 22}}
            else:
                got.append(req)
                reply = {"id": req.get("id", ""), "error": {"code": "recorded", "message": "recorded"}}
            try:
                f.write((json.dumps(reply) + "\n").encode())
                f.flush()
            except OSError:
                break
        c.close()


threading.Thread(target=serve, daemon=True).start()
results = {}
for raw in open(cases_file):
    raw = raw.strip()
    if not raw or raw.startswith("#"):
        continue
    got.clear()
    env = dict(os.environ, HERDR_SOCKET_PATH=path, HERDR_PANE_ID="", HERDR_ENV="")
    try:
        subprocess.run([cli, *shlex.split(raw)], env=env, capture_output=True, timeout=10)
    except subprocess.TimeoutExpired:
        pass
    reqs = [r for r in got if r.get("method") != "ping"]
    results[raw] = reqs[0] if reqs else None
json.dump(results, open(out_path, "w"), indent=1, sort_keys=True)
srv.close()
