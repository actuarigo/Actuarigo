"""The reference of an audit workbook: the engine's own per-policy monthly detail on a starter line.

engine_detail(root, binary, line, ids) runs the engine (binary, a build of cmd/actuarigo) on a scratch
copy of the starter model and returns (detail, summary): detail maps each record id to its rows of the
engine's monthly detail file (<id>_cashflows.csv), each row a dict of column name to number; summary
maps each id to its row of the line's policy_summary.csv.

The copy differs from the starter in one thing: the line's reserves are the present value of future
cash flows at the line's discount rate (method pv_cash_flows), so the detail's month-end reserve is the
projection's own present-value reserve, the one an audit workbook computes, not the line's statutory
reserve. Nothing else changes: the cash flows, the account and cash values do not depend on the reserve
method. Every record is projected on its own (-seriatim).
"""
import csv
import os
import shutil
import subprocess
import tempfile

import yaml


# The starter's one projection, as its run file (relative to the model's config folder).
RUN_FILE = "projections/all_blocks.yaml"


def own_projection(cfg):
    """The path of the starter projection's own file under the config folder cfg: the file its run file's
    projection: names, which holds the projection's dates (a projection's dates are its own, never the
    model's) and extends the model's file."""
    run = os.path.join(cfg, RUN_FILE)
    return os.path.normpath(os.path.join(os.path.dirname(run), yaml.safe_load(open(run))["projection"]))


def own_dates(cfg):
    """The starter projection's dates, read from its own file alone (never from a file it extends)."""
    own = yaml.safe_load(open(own_projection(cfg)))
    return {k: own[k] for k in ("valuation_date", "horizon_years", "time_step", "cash_flow_timing") if k in own}


def build_engine(root, out_dir):
    """Builds cmd/actuarigo into out_dir and returns the binary's path."""
    exe = os.path.join(out_dir, "actuarigo")
    subprocess.run(["go", "build", "-o", exe, "./cmd/actuarigo"], cwd=root, check=True)
    return exe


def _num(v):
    try:
        return float(v)
    except ValueError:
        return v


def engine_detail(root, binary, line, ids, keep=None):
    """Runs the engine on line for the records ids; returns (detail, summary). keep: a folder to leave
    the run's output in, for a reader to inspect (default: a temporary folder, removed)."""
    root = os.path.abspath(root)
    starter = os.path.join(root, "examples", "starter")
    # the copy sits beside the model, at the same depth, so its relative paths to tables/ still resolve
    work = tempfile.mkdtemp(prefix=".audit.", dir=starter)
    try:
        model = work  # the copy is the model folder itself, at the model's depth
        shutil.copytree(os.path.join(starter, "model"), model, dirs_exist_ok=True,
                        ignore=shutil.ignore_patterns("closes", "store", "output"))
        cfg = os.path.join(model, "config")
        ppath = os.path.join(cfg, "projection.yaml")
        proj = yaml.safe_load(open(ppath))
        lob = next((x for x in proj["lines_of_business"] if x["name"] == line), None)
        assert lob, f"no line {line} in the starter's projection file"
        lob.pop("statutory_basis", None)
        lob["reserve_method"] = "pv_cash_flows"
        ipath = os.path.join(cfg, lob["inforce"])
        with open(ipath, newline="") as f:
            rows = list(csv.reader(f))
        col = rows[0].index("id")
        keep_rows = [r for r in rows[1:] if r[col] in set(ids)]
        assert len(keep_rows) == len(ids), f"the in-force file of {line} lacks some of {ids}"
        with open(ipath, "w", newline="") as f:
            csv.writer(f, lineterminator="\n").writerows([rows[0]] + keep_rows)
        with open(ppath, "w") as f:
            yaml.safe_dump(proj, f, sort_keys=False)
        out = keep or os.path.join(work, "output")
        cmd = [binary, "-projection", own_projection(cfg), "-lines", line, "-detail", ",".join(ids), "-seriatim", "-out", out,
               "-financials", "none", "-nonforfeiture", "none"]
        r = subprocess.run(cmd, cwd=model, capture_output=True, text=True)
        if r.returncode != 0:
            raise RuntimeError(f"the engine failed on line {line}:\n{r.stdout}\n{r.stderr}")
        ld = os.path.join(out, line)
        detail = {}
        for i in ids:
            with open(os.path.join(ld, f"{i}_cashflows.csv")) as f:
                detail[i] = [{k: _num(v) for k, v in row.items()} for row in csv.DictReader(f)]
        summary = {}
        with open(os.path.join(ld, "policy_summary.csv")) as f:
            for row in csv.DictReader(f):
                if row["id"] in ids:
                    summary[row["id"]] = {k: _num(v) for k, v in row.items()}
        missing = [i for i in ids if i not in summary]
        assert not missing, f"the engine's policy summary has no row for {missing}"
        return detail, summary
    finally:
        shutil.rmtree(work, ignore_errors=True)
