#!/usr/bin/env python3
"""Show the lines that differ between herdr-tui's and herdr-tuios's screens
for each captured step (tools/parity/ui_compare.sh output in .dev/ui)."""
import glob, re, sys

# herdr suggests a random branch in the new-worktree dialog
# (worktree/<adjective>-<noun>-<hex>, generated_branch_slug); herdr-tuios
# uses the same generator with its own seed. Both sides are masked, name
# and padding, so anything else on those lines still has to match.
GENERATED = re.compile(r"worktree([/-])(brave|calm|clear|green|lucky|quiet|rapid|silver)-(river|cloud|field|forest|harbor|meadow|stone|valley)-[0-9a-f]{4} *")
def norm(line):
    return GENERATED.sub(r"worktree\1<generated> ", line).rstrip()
total = same = 0
for n in sorted(glob.glob(sys.argv[1] + "/*-name.txt")):
    f = n[:-9]
    A = open(f + "-herdr.txt", encoding="utf-8", errors="replace").read().rstrip("\n").split("\n")
    B = open(f + "-tuios.txt", encoding="utf-8", errors="replace").read().rstrip("\n").split("\n")
    diffs = [(i, a, b) for i, (a, b) in enumerate(zip(A, B)) if norm(a) != norm(b)]
    total += len(A)
    same += len(A) - len(diffs)
    print(f"== {open(n).read().strip()}: {len(A) - len(diffs)}/{len(A)} lines identical")
    for i, a, b in diffs[: int(sys.argv[2]) if len(sys.argv) > 2 else 99]:
        print(f"  {i:2} herdr |{a.rstrip()}")
        print(f"     tuios |{b.rstrip()}")
print(f"\n{same}/{total} screen lines identical")
