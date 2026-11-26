#!/usr/bin/env python3
"""The BM report's tables from tools/perf/starter/results/ (run_bench.sh's output).

    python3 tools/perf/starter/report.py [RESULTS_DIR] > tables.md

Best of the repeats for each measured command (the least wall time); the step
times inside a close are from that best run's node times (summarise.py).
The 8-core laptop estimate scales each close by Amdahl's law from its own
measured one-CPU and two-CPU wall times (the parallel share p from
T2 = T1 (1 - p + p/2), then T8 = T1 (1 - p + p/8)), at this machine's speed
per core, but never below the close's longest single node on one CPU (its
critical path: more cores cannot shorten one solve).
"""
import glob
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
RES = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "results")
SIZES = ["tenth", "third", "full"]
LINES = ["us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term", "bm_myga", "bm_fia", "bm_spia"]


def load(size):
    p = os.path.join(RES, size, "measure.jsonl")
    if not os.path.exists(p):
        return {}
    out = {}
    for line in open(p):
        r = json.loads(line)
        out[r["label"]] = r
    return out


def best(m, prefix):
    rs = [r for k, r in m.items() if re.fullmatch(prefix, k) and r["exit"] == 0]
    return min(rs, key=lambda r: r["wall_s"]) if rs else None


def close_json(size, label):
    p = os.path.join(RES, size, label.replace("/", "_") + ".json")
    return json.load(open(p)) if os.path.exists(p) else None


def gb(b):
    return f"{b / 1e9:.2f}"


def mb(b):
    return f"{b / 1e6:.0f}"


def amdahl(t1, t2, cores=8, floor=0.0):
    """Amdahl's law from the one-CPU and two-CPU times, but never below floor: the longest
    single node of the one-CPU close, which more cores cannot shorten (a node runs on one
    goroutine at a time but its engine's workers; the solves run their scenarios in turn)."""
    if not t1 or not t2:
        return None, None
    p = max(0.0, min(1.0, 2 * (1 - t2 / t1)))
    return max(t1 * (1 - p + p / cores), floor), p


def longest(size, label):
    """The longest single node's time in a close's runtime (s)."""
    import datetime as dt
    path = os.path.join(RES, size, label.replace("/", "_") + ".runtime.yaml")
    if not os.path.exists(path):
        return 0.0
    def ts(x):
        x = x.replace("Z", "")
        a, _, b = x.partition(".")
        return dt.datetime.fromisoformat(a + "." + (b or "0")[:6]).timestamp()
    best = 0.0
    for a, b in re.findall(r"  start: (\S+)\n  end: (\S+)\n", open(path).read()):
        best = max(best, ts(b) - ts(a))
    return best


def groups(size, line, mode):
    p = os.path.join(RES, size, f"lines_{line}_{mode}_1.log")
    if not os.path.exists(p):
        return ""
    m = re.search(r"grouped\s+(\d+) records into (\d+) model points", open(p).read())
    return f"{m.group(2)}" if m else ""


def row(cells):
    return "| " + " | ".join(str(c) for c in cells) + " |"


def lines_table():
    print("### Reading and projecting each line\n")
    print("Best of three, two CPUs; one CPU once. Each line on its own, `-reserves none` (a line's own")
    print("legacy reserve basis is still valued: preneed, whole life, the US deferred annuity).\n")
    print(row(["size", "line", "records", "groups", "grouped s", "cores", "peak MB", "written MB",
               "seriatim s", "one CPU grouped s", "one CPU seriatim s"]))
    print(row(["---"] * 11))
    for size in SIZES:
        m = load(size)
        if not m:
            continue
        counts = dict(re.findall(r"^\s+(\w+)\s+(\d+) records", open(os.path.join(RES, size, "model.txt")).read(), re.M))
        for line in LINES:
            g = best(m, f"lines/{line}/grouped/\\d+")
            s = best(m, f"lines/{line}/seriatim/\\d+")
            g1, s1 = m.get(f"lines/{line}/grouped/one"), m.get(f"lines/{line}/seriatim/one")
            if not g:
                continue
            print(row([size, line, counts.get(line, ""), groups(size, line, "grouped"), f"{g['wall_s']:.2f}",
                       f"{g['cores_used']:.2f}", mb(g["peak_rss_bytes"]), mb(g["write_bytes"]),
                       f"{s['wall_s']:.2f}" if s else "", f"{g1['wall_s']:.2f}" if g1 else "",
                       f"{s1['wall_s']:.2f}" if s1 else ""]))
    print()


STEP_ORDER = [
    "EBS base liability cash flows", "EBS nine-scenario SBA solves", "EBS lapse stress liability cash flows",
    "EBS lapse stress solves", "EBS risk margin", "US legacy line projections", "US legacy formula reserves",
    "VM-20 net premium reserves", "VM-20 liability runs (other)", "VM-20 liability runs (other) (pre-reinsurance)",
    "VM-20 deterministic reserve liability runs", "VM-20 deterministic reserve", "VM-20 deterministic reserve (pre-reinsurance)",
    "VM-20 exclusion test liability runs", "VM-20 exclusion ratio test (16 scenarios)",
    "VM-20 exclusion ratio test (16 scenarios) (pre-reinsurance)", "VM-20 stochastic reserve liability runs",
    "VM-20 stochastic reserve", "VM-20 stochastic reserve (pre-reinsurance)",
]


def closes_table():
    print("### Each close, and its steps\n")
    print("A close's own row: `period run`, cold (no stored results), best of three on two CPUs; one CPU once;")
    print("the 8-core estimate by Amdahl's law from the two. Memory and disk are the whole command's: a close")
    print("runs its steps in one process. A step's row: its nodes' wall time in the best run (the union of")
    print("their intervals) and the sum of their times (on two CPUs, so up to twice the wall); the one-CPU")
    print("column is the same step's sum in the one-CPU close, its time on one core.\n")
    print(row(["size", "close / step", "block", "wall s", "sum s", "one CPU s", "cores", "peak GB", "written MB", "8-core est. s"]))
    print(row(["---"] * 10))
    for size in SIZES:
        m = load(size)
        for val, lab, one in (("bermuda_ebs", "ebs", "one/ebs"), ("us_stat", "us", "one/us")):
            b = best(m, f"{lab}/cold/\\d+")
            if not b:
                continue
            o = m.get(one)
            est, p = amdahl(o["wall_s"] if o else None, b["wall_s"], floor=longest(size, one))
            print(row([size, f"**{val} close**", "", f"{b['wall_s']:.1f}", "", f"{o['wall_s']:.1f}" if o else "",
                       f"{b['cores_used']:.2f}", gb(b["peak_rss_bytes"]), mb(b["write_bytes"]),
                       f"{est:.1f} (p={p:.2f})" if est else ""]))
            cj = close_json(size, b["label"])
            oj = close_json(size, one) if o else None
            if not cj:
                continue
            one_sum = {(s["step"], s["block"]): s["sum_s"] for s in (oj or {}).get("steps", [])}
            for step in STEP_ORDER:
                for s in cj["steps"]:
                    if s["step"] == step and s["block"] == "ALL" and s["nodes"]:
                        print(row([size, step, "all", f"{s['wall_s']:.1f}", f"{s['sum_s']:.1f}",
                                   f"{one_sum.get((step, 'ALL'), 0):.1f}", "", "", "", ""]))
                for s in cj["steps"]:
                    if s["step"] == step and s["block"] not in ("ALL", "") and s["sum_s"] >= 0.5:
                        print(row([size, step, s["block"], f"{s['wall_s']:.1f}", f"{s['sum_s']:.1f}",
                                   f"{one_sum.get((step, s['block']), 0):.1f}", "", "", "", ""]))
    print()


def solves_table():
    print("### Solver iterations (best EBS close at each size)\n")
    print("Iterations: the engine's count over the solve (every scenario, every earned-rate repeat). Per")
    print("scenario solve: that over 9 scenarios × repeats; each also makes 2 trials the count leaves out.\n")
    print(row(["size", "solve", "iterations", "earned-rate repeats", "scenario solves", "iterations per scenario solve"]))
    print(row(["---"] * 6))
    for size in SIZES:
        m = load(size)
        b = best(m, "ebs/cold/\\d+")
        cj = close_json(size, b["label"]) if b else None
        if not cj:
            continue
        for s in cj["solves"]:
            it = int(s.get("iterations", 0))
            passes = int(s.get("passes") or 1)
            print(row([size, s["node"].replace("ebs__", ""), it, passes, 9 * passes, f"{it / (9 * passes):.1f}"]))
    print()


def stochastic_table():
    print("### The stochastic reserve\n")
    print("Warm: a new close on the store the 50-scenario close left, so only the nodes that read the")
    print("stochastic set run. Cold: the whole close at that count. SR: the sum of the stochastic reserve's")
    print("nodes (its liability runs and its solves, net and pre-reinsurance, both strategies).\n")
    print(row(["size", "scenarios", "warm close s", "cores", "peak GB", "SR nodes sum s", "SR nodes wall s", "cold close s", "cold peak GB"]))
    print(row(["---"] * 9))
    for size in SIZES:
        m = load(size)
        for n in (50, 200, 1000):
            w = m.get(f"stoch/warm/{n}")
            c = m.get(f"stoch/cold/{n}") if n != 50 else best(m, "us/cold/\\d+")
            if not w:
                continue
            cj = close_json(size, f"stoch/warm/{n}")
            ssum = swall = 0.0
            for s in (cj or {}).get("steps", []):
                if s["block"] == "ALL" and "stochastic" in s["step"]:
                    ssum += s["sum_s"]
                    swall = max(swall, s["wall_s"])
            print(row([size, n, f"{w['wall_s']:.1f}" + ("" if w["exit"] == 0 else " (failed)"), f"{w['cores_used']:.2f}",
                       gb(w["peak_rss_bytes"]), f"{ssum:.1f}", f"{swall:.1f}",
                       f"{c['wall_s']:.1f}" if c else "", gb(c["peak_rss_bytes"]) if c else ""]))
    print()


def rerun_table():
    print("### Running again\n")
    print(row(["size", "valuation", "first close s", "same close again s", "nodes cached", "new close, same inputs s",
               "nodes cached", "one line changed s", "nodes cached", "nodes run"]))
    print(row(["---"] * 10))
    for size in SIZES:
        m = load(size)
        for val in ("bermuda_ebs", "us_stat"):
            f, s, n = m.get(f"rerun/{val}/first"), m.get(f"rerun/{val}/same_close"), m.get(f"rerun/{val}/new_close")
            c = m.get(f"change/{val}/changed")
            if not f:
                continue

            def cached(label):
                cj = close_json(size, label)
                if not cj:
                    return "", ""
                tot = [x for x in cj["steps"] if x["block"] == "ALL"]
                return sum(x["cached"] for x in tot), sum(x["done"] for x in tot)
            sc, nc, cc = cached(f"rerun/{val}/same_close"), cached(f"rerun/{val}/new_close"), cached(f"change/{val}/changed")
            print(row([size, val, f"{f['wall_s']:.1f}", f"{s['wall_s']:.1f}" if s else "", sc[0],
                       f"{n['wall_s']:.1f}" if n else "", nc[0], f"{c['wall_s']:.1f}" if c else "", cc[0], cc[1]]))
    print()


def first_run_table():
    print("### The whole first run\n")
    print("`period new` and `period run` of each valuation on a cold store, best of three; both: EBS then US")
    print("statutory on one store, once.\n")
    print(row(["size", "EBS s", "US statutory s", "both s (measured)", "both peak GB", "EBS 8-core est. s", "US 8-core est. s"]))
    print(row(["---"] * 7))
    for size in SIZES:
        m = load(size)
        e, u = best(m, "ebs/cold/\\d+"), best(m, "us/cold/\\d+")
        if not e or not u:
            continue
        en, un = m.get(e["label"] + ".new"), m.get(u["label"] + ".new")
        bt = [m.get(k) for k in ("both/1/ebs.new", "both/1/ebs", "both/1/us.new", "both/1/us")]
        both = sum(x["wall_s"] for x in bt) if all(bt) else None
        bpk = max(x["peak_rss_bytes"] for x in bt) if all(bt) else None
        oe, ou = m.get("one/ebs"), m.get("one/us")
        ee, _ = amdahl(oe["wall_s"] if oe else None, e["wall_s"], floor=longest(size, "one/ebs"))
        ue, _ = amdahl(ou["wall_s"] if ou else None, u["wall_s"], floor=longest(size, "one/us"))
        print(row([size, f"{e['wall_s'] + en['wall_s']:.1f}", f"{u['wall_s'] + un['wall_s']:.1f}",
                   f"{both:.1f}" if both else "", gb(bpk) if bpk else "",
                   f"{ee:.1f}" if ee else "", f"{ue:.1f}" if ue else ""]))
    h = load("full")
    b = best(h, "h1000/ebs/\\d+")
    if b:
        o = h.get("h1000/one")
        est, _ = amdahl(o["wall_s"] if o else None, b["wall_s"], floor=longest("full", "h1000/one"))
        print(f"\nFull size, Bermuda with 1,000 holdings a block: EBS close {b['wall_s']:.1f} s, "
              f"{b['cores_used']:.2f} cores, peak {gb(b['peak_rss_bytes'])} GB; one CPU "
              f"{o['wall_s']:.1f} s; 8-core estimate {est:.1f} s." if o else "")
    print()


def compact_table():
    print("### Every step at every size\n")
    print("Two CPUs, best of three, cold. Each step: its wall time in the close (s; the union of its nodes'")
    print("intervals) / its time on one core (s; the same step in the one-CPU close). A close's row: wall s,")
    print("cores used, peak memory GB, MB written. The stochastic reserve here is on 50 scenarios.\n")
    head = ["step"] + SIZES
    print(row(head))
    print(row(["---"] * len(head)))
    for val, lab, one in (("EBS (bermuda_ebs)", "ebs", "one/ebs"), ("US statutory (us_stat)", "us", "one/us")):
        cells, steps = [f"**{val} close**"], {}
        for size in SIZES:
            m = load(size)
            b = best(m, f"{lab}/cold/\\d+")
            o = m.get(one)
            if not b:
                cells.append("")
                continue
            cells.append(f"{b['wall_s']:.0f} s, {b['cores_used']:.2f} cores, {gb(b['peak_rss_bytes'])} GB, {mb(b['write_bytes'])} MB")
            cj = close_json(size, b["label"])
            oj = close_json(size, one) if o else None
            one_sum = {s_["step"]: s_["sum_s"] for s_ in (oj or {}).get("steps", []) if s_["block"] == "ALL"}
            for s_ in (cj or {}).get("steps", []):
                if s_["block"] == "ALL" and s_["step"] in STEP_ORDER:
                    steps.setdefault(s_["step"], {})[size] = f"{s_['wall_s']:.1f} / {one_sum.get(s_['step'], 0):.1f}"
        print(row(cells))
        for st in STEP_ORDER:
            if st in steps:
                print(row([st] + [steps[st].get(sz, "") for sz in SIZES]))
    print()


for s in SIZES:
    p = os.path.join(RES, s, "machine.txt")
    if os.path.exists(p):
        print(f"Machine ({s}): " + "; ".join(open(p).read().strip().splitlines()) + "\n")
        break
first_run_table()
compact_table()
lines_table()
closes_table()
solves_table()
stochastic_table()
rerun_table()
