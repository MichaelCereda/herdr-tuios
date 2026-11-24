#!/usr/bin/env python3
"""Compare the requests two CLIs sent for the same command lines."""
import json, sys
a, b = json.load(open(sys.argv[1])), json.load(open(sys.argv[2]))
same = diff = 0
for k in a:
    x, y = a[k], b.get(k)
    if x is None:
        continue  # herdr answers it locally (no socket request)
    if x == y:
        same += 1
    else:
        diff += 1
        print("DIFF", k)
        print("   herdr:", json.dumps(x, sort_keys=True))
        print("   tuios:", json.dumps(y, sort_keys=True))
print(f"{same} identical, {diff} different")
sys.exit(1 if diff else 0)
