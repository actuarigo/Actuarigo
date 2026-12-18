"""Largest relative difference between two output trees, over the numeric cells of every CSV that
differs. For telling floating-point noise (such as arm64 FMA choices) from a real change.

run_inputs.csv is left out, as tools/compare_outputs.sh leaves it out: it records the run's input
files, whose paths and times differ between any two runs, and its rows are no result.

Usage: python3 tools/max_reldiff.py BASE NEW"""
import csv, os, sys

base, new = sys.argv[1], sys.argv[2]
worst = (0.0, "")
text = {}  # (old, new) -> files it differs in
for d, _, files in os.walk(new):
    for f in files:
        if not f.endswith(".csv") or f == "run_inputs.csv":
            continue
        p = os.path.join(d, f)
        b = os.path.join(base, os.path.relpath(p, new))
        if not os.path.exists(b) or open(b).read() == open(p).read():
            continue
        for ra, rb in zip(csv.reader(open(b)), csv.reader(open(p))):
            for x, y in zip(ra, rb):
                if x == y:
                    continue
                try:
                    fx, fy = float(x), float(y)
                except ValueError:
                    text.setdefault((x, y), set()).add(os.path.relpath(p, new))
                    continue
                r = abs(fx - fy) / max(abs(fx), abs(fy), 1e-300)
                if r > worst[0]:
                    worst = (r, f"{os.path.relpath(p, new)}: {x} vs {y}")
for (x, y), files in sorted(text.items()):
    print(f"text {x!r} -> {y!r} in {len(files)} files")
print(f"largest relative difference {worst[0]:.3g}  {worst[1]}")
