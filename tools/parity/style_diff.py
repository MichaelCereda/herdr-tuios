#!/usr/bin/env python3
"""Compare the colours of two styled screen captures cell by cell."""
import glob, re, sys
SGR = re.compile(r"\x1b\[([0-9;:]*)m")
def cells(path):
    out = []
    for line in open(path, encoding="utf-8", errors="replace").read().split("\n"):
        fg = bg = None; row = []
        i = 0
        while i < len(line):
            m = SGR.match(line, i)
            if m:
                ps = [p for p in re.split("[;:]", m.group(1)) if p != ""] or ["0"]
                j = 0
                while j < len(ps):
                    p = ps[j]
                    if p == "0": fg = bg = None
                    elif p in ("38", "48") and j + 4 < len(ps) + 1 and ps[j+1] == "2":
                        v = tuple(int(x) for x in ps[j+2:j+5])
                        if p == "38": fg = v
                        else: bg = v
                        j += 4
                    elif p == "39": fg = None
                    elif p == "49": bg = None
                    j += 1
                i = m.end(); continue
            if line[i] == "\x1b":
                k = line.find("\x1b\\", i)
                i = k + 2 if k > 0 else i + 1; continue
            row.append((line[i], fg, bg)); i += 1
        out.append(row)
    return out
tot = same = 0
for f in sorted(glob.glob(sys.argv[1] + "/*-herdr.ansi")):
    a, b = cells(f), cells(f.replace("-herdr.", "-tuios."))
    n = s = 0
    for ra, rb in zip(a, b):
        for ca, cb in zip(ra, rb):
            n += 1
            if ca[0] == " " and cb[0] == " ":
                s += ca[2] == cb[2]  # a blank shows only its background
            else:
                s += (ca[1], ca[2]) == (cb[1], cb[2])
    tot += n; same += s
    print(f"{f.split('/')[-1][:2]} {s}/{n} cells same colour")
print(f"\n{same}/{tot} cells look the same (blank cells: background only)")
