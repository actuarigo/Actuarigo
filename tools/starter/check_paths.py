"""Every path in every YAML file of a model folder stays inside the folder, or points into a
tables folder, and names a file or folder that exists:

    python3 tools/starter/check_paths.py MODEL TABLES

MODEL is the model folder (it holds config/), TABLES the tables folder its paths may read. What a
run writes into the folder (closes, the result store, output) is passed over. Prints a FAIL line
for each path that does not, and exits 1 if any; nothing and 0 otherwise. Used by
tools/starter/check_starter.sh (the starter in the repository) and tools/package_beta.sh (the
starter in a package). Needs PyYAML.
"""
import os
import re
import sys

import yaml

model, tables = (os.path.realpath(p) for p in sys.argv[1:3])
bad = 0
ext = re.compile(r"\.(ya?ml|csv|txt|parquet)$", re.I)


def strings(v):
    if isinstance(v, dict):
        for x in v.values():
            yield from strings(x)
    elif isinstance(v, list):
        for x in v:
            yield from strings(x)
    elif isinstance(v, str):
        yield v


def inside(p, d):
    return p == d or p.startswith(d + os.sep)


for d, dirs, files in os.walk(model):
    dirs[:] = [x for x in dirs if x not in ("closes", "store", "output")]
    for name in files:
        if not name.endswith((".yaml", ".yml")):
            continue
        f = os.path.join(d, name)
        with open(f) as fh:
            doc = yaml.safe_load(fh)
        for s in strings(doc):
            if "/" not in s and not ext.search(s):
                continue
            p = os.path.realpath(os.path.join(d, s))
            rel = os.path.relpath(f, model)
            if not (inside(p, model) or inside(p, tables)):
                print(f"FAIL {rel}: {s} leaves the model folder")
                bad = 1
            elif ext.search(s) and not os.path.exists(p):
                print(f"FAIL {rel}: {s} does not exist")
                bad = 1
sys.exit(bad)
