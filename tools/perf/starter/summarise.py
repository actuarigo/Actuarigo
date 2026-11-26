#!/usr/bin/env python3
"""Group a close's node times into the BM brief's steps (tools/perf/starter).

    summarise.py CLOSE_DIR [OUT.json]

Reads CLOSE_DIR/_runtime.yaml (each node's state, start and end) and the solve
read-backs in CLOSE_DIR/results/*.scalars.yaml (solver iterations, passes,
coupled re-projections, scenarios), and prints, per step and block: the nodes,
how many ran and how many were cached, the step's wall time (the union of its
nodes' intervals: what it adds to the run when nothing else overlaps it) and
the sum of its nodes' times (on one worker, its CPU time).
"""
import collections
import datetime as dt
import glob
import json
import os
import re
import sys


def ts(s):
    s = s.replace("Z", "")
    if "." in s:
        a, b = s.split(".")
        s = a + "." + b[:6]
    return dt.datetime.fromisoformat(s).timestamp()


def step_of(node):
    """The brief's step for a node id, and its block (or line)."""
    m = re.search(r"block=([^/]+)", node)
    block = m.group(1) if m else ""
    gross = "_gross" in node or "/gross" in node
    g = " (pre-reinsurance)" if gross else ""
    if node.startswith("lcf/"):
        line = node.split("/")[1]
        if "/overlay=" in node and node.startswith("lcf/bm_"):
            return "EBS lapse stress liability cash flows", line
        if node.startswith("lcf/bm_"):
            return "EBS base liability cash flows", line
        if "/scope=" in node:
            return "US legacy line projections", line
        if "set=market.vm20_stochastic" in node:
            return "VM-20 stochastic reserve liability runs" + g, line
        if "set=market.vm20_exclusion" in node:
            return "VM-20 exclusion test liability runs" + g, line
        if "set=market.vm20_deterministic" in node:
            return "VM-20 deterministic reserve liability runs" + g, line
        return "VM-20 liability runs (other)" + g, line
    if node.startswith("ebs/"):
        if node.startswith("ebs/bel_sba/"):
            return "EBS nine-scenario SBA solves", block
        if node.startswith("ebs/lapse/"):
            return "EBS lapse stress solves", block
        if node.startswith("ebs/rm"):
            return "EBS risk margin", block
        return "EBS other", block
    if node.startswith("us_stat/"):
        n = node[len("us_stat/"):]
        if n.startswith("legacy"):
            return "US legacy formula reserves", block
        if n.startswith("vm20.npr"):
            return "VM-20 net premium reserves", block
        if n.startswith("vm20.sert"):
            return "VM-20 exclusion ratio test (16 scenarios)" + g, block
        if n.startswith("vm20.sr"):
            return "VM-20 stochastic reserve" + g, block
        if n.startswith("vm20.dr"):
            return "VM-20 deterministic reserve" + g, block
        return "US other", block
    return "other", block


def union(iv):
    tot, end = 0.0, None
    for a, b in sorted(iv):
        if end is None or a > end:
            tot += b - a
            end = b
        elif b > end:
            tot += b - end
            end = b
    return tot


def solves(close):
    out = []
    for f in sorted(glob.glob(os.path.join(close, "results", "*.scalars.yaml"))):
        txt = open(f).read()
        m = re.search(r"solver:\n((?:  .*\n)+)", txt)
        if not m:
            continue
        d = dict(re.findall(r"  (\w+): (\S+)", m.group(1)))
        d["node"] = os.path.basename(f)[: -len(".scalars.yaml")]
        d["scenarios"] = len(set(re.findall(r"^scenario[_ ]?(\d+)", txt, re.M))) or None
        out.append(d)
    return out


def main():
    close = sys.argv[1]
    txt = open(os.path.join(close, "_runtime.yaml")).read()
    nodes = re.findall(r"- id: (\S+)\n  state: (\S+)\n(?:  start: (\S+)\n  end: (\S+)\n)?", txt)
    steps = collections.defaultdict(lambda: {"nodes": 0, "done": 0, "cached": 0, "other": 0, "iv": [], "sum_s": 0.0})
    first, last = None, None
    for nid, state, a, b in nodes:
        for key in (step_of(nid), (step_of(nid)[0], "ALL")):
            s = steps[key]
            s["nodes"] += 1
            s[state if state in ("done", "cached") else "other"] += 1
            if a and b:
                ta, tb = ts(a), ts(b)
                s["iv"].append((ta, tb))
                s["sum_s"] += tb - ta
        if a and b:
            first = min(first or ts(a), ts(a))
            last = max(last or ts(b), ts(b))
    rows = []
    for (step, block), s in sorted(steps.items()):
        rows.append({"step": step, "block": block, "nodes": s["nodes"], "done": s["done"], "cached": s["cached"],
                     "other": s["other"], "wall_s": round(union(s["iv"]), 3), "sum_s": round(s["sum_s"], 3)})
    res = {"close": close, "graph_wall_s": round((last or 0) - (first or 0), 3), "steps": rows, "solves": solves(close)}
    if len(sys.argv) > 2:
        with open(sys.argv[2], "w") as f:
            json.dump(res, f, indent=1)
    print(f"graph wall {res['graph_wall_s']:.1f} s")
    print(f"{'step':52s} {'block':12s} {'nodes':>5s} {'done':>5s} {'cached':>6s} {'wall s':>8s} {'sum s':>8s}")
    for r in rows:
        print(f"{r['step']:52s} {r['block']:12s} {r['nodes']:5d} {r['done']:5d} {r['cached']:6d} {r['wall_s']:8.2f} {r['sum_s']:8.2f}")
    for s in res["solves"]:
        print("solve", s["node"], "iterations", s.get("iterations"), "passes", s.get("passes"),
              "coupled re-projections", s.get("coupled_projections"))


main()
