#!/usr/bin/env python3
"""Show the lines that differ between herdr-tui's and herdr-tuios's screens
for each captured step (tools/parity/ui_compare.sh output in .dev/ui)."""
import glob, sys
total = same = 0
for n in sorted(glob.glob(sys.argv[1] + "/*-name.txt")):
    f = n[:-9]
    A = open(f + "-herdr.txt", encoding="utf-8", errors="replace").read().rstrip("\n").split("\n")
    B = open(f + "-tuios.txt", encoding="utf-8", errors="replace").read().rstrip("\n").split("\n")
    diffs = [(i, a, b) for i, (a, b) in enumerate(zip(A, B)) if a.rstrip() != b.rstrip()]
    total += len(A)
    same += len(A) - len(diffs)
    print(f"== {open(n).read().strip()}: {len(A) - len(diffs)}/{len(A)} lines identical")
    for i, a, b in diffs[: int(sys.argv[2]) if len(sys.argv) > 2 else 99]:
        print(f"  {i:2} herdr |{a.rstrip()}")
        print(f"     tuios |{b.rstrip()}")
print(f"\n{same}/{total} screen lines identical")
