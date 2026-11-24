#!/usr/bin/env python3
"""List distinct colour mismatches (with an example cell) across all steps."""
import glob, sys, collections
src = open(__file__.replace("style_where.py", "style_diff.py")).read().split("tot = same = 0")[0]
exec(src)
seen = collections.OrderedDict()
for f in sorted(glob.glob(sys.argv[1] + "/*-herdr.ansi")):
    a, b = cells(f), cells(f.replace("-herdr.", "-tuios."))
    step = f.split("/")[-1][:2]
    for y, (ra, rb) in enumerate(zip(a, b)):
        for x, (ca, cb) in enumerate(zip(ra, rb)):
            blank = ca[0] == " " and cb[0] == " "
            if (blank and ca[2] != cb[2]) or (not blank and (ca[1], ca[2]) != (cb[1], cb[2])):
                k = ((ca[1], ca[2]), (cb[1], cb[2]))
                if k not in seen:
                    seen[k] = [step, y, x, ca[0], 0]
                seen[k][4] += 1
for k, v in sorted(seen.items(), key=lambda kv: -kv[1][4])[: int(sys.argv[2]) if len(sys.argv) > 2 else 30]:
    print(f"{v[4]:6} cells  e.g. step {v[0]} row {v[1]:2} col {v[2]:2} {v[3]!r:6} herdr fg/bg {k[0]}  tuios {k[1]}")
