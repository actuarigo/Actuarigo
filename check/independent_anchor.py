"""Independent check of reserve anchoring (internal/runner/anchor.go).

Runs the preneed line with its ledger (testdata/projection_ledger.yaml,
testdata/ledger_preneed.csv) three ways: unanchored (reserve_method:
pv_cash_flows), anchored (reserve_anchor: ledger, as the fixture has it), and
anchored on a ledger without MP5 with reserve_anchor_missing_groups: unscaled. From the
unanchored run's per-group outputs and the ledger it recomputes, by the
written method:
  - each group's factor = ledger reserve / projected opening reserve (1 for a
    group the ledger lacks, when unscaled);
  - each group's month-end reserves and opening reserve x its factor;
  - ALL's = the sum of the scaled groups;
and compares them with the anchored runs' aggregate_summary.csv,
aggregate_cashflows.csv and opening_reconciliation.csv. Everything else in
aggregate_cashflows.csv and policy_summary.csv must be unchanged, but for
reserve_net_of_all_reinsurance and reserve_net_of_coinsurance, which on this unreinsured line is the anchored reserve.
A horizon pair runs the unanchored and anchored projections again over 10
years with lapse_at_horizon: true added to the preneed basis (extended):
every policy left lapses at the end of the last month, so every group's
reserve there is 0, unanchored and anchored (a scale of 0), and the same
recomputation holds against that pair's own unanchored run.
Usage, from the repo root: python3 check/independent_anchor.py ."""
import csv, os, sys, subprocess
from _lib.scratch import mkdtemp  # noqa: E402
from collections import defaultdict
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths, with_reserve_method  # noqa: E402
root, MODEL = model_paths()
td = MODEL

def rows(path):
    return list(csv.DictReader(open(path)))

UNANCHORED = ("pv_cash_flows",)
ANCHORED = ("pv_cash_flows", "reserve_anchor: ledger")
UNSCALED = (*ANCHORED, "reserve_anchor_missing_groups: unscaled")


def run(tmp, name, reserve, ledger=None, horizon=False):
    """reserve: the line's reserve keys (with_reserve_method's method and extra keys), in place of
    the fixture's."""
    proj = open(f"{td}/projection_ledger.yaml").read()
    proj = "\n".join(l for l in proj.split("\n") if not l.strip().startswith(("reserve_method:", "reserve_anchor")))
    for f in ("modelpoints.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_ledger.yaml"):
        proj = proj.replace(f": {f}", f": {td}/{f}")
    if horizon:  # 10 years, every policy left lapsing at the end (the basis extended)
        open(f"{tmp}/horizon_basis.yaml", "w").write(f"format_version: 2\nextends: {td}/liability_assumptions_ledger.yaml\nlapse_at_horizon: true\n")
        assert proj.count("horizon_years: 50") == 1 and proj.count(f": {td}/liability_assumptions_ledger.yaml") == 1
        proj = proj.replace("horizon_years: 50", "horizon_years: 10").replace(f": {td}/liability_assumptions_ledger.yaml", f": {tmp}/horizon_basis.yaml")
    proj = proj.replace("ledger: ledger_preneed.csv", f"ledger: {ledger or td + '/ledger_preneed.csv'}")
    open(f"{tmp}/{name}.yaml", "w").write(with_reserve_method(proj, *reserve))
    out = f"{tmp}/{name}"
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/{name}.yaml",
                    "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-financials", f"{td}/financials.yaml",
                    "-workers", "1", "-out", out]), cwd=root, check=True, capture_output=True)
    return out

tmp = mkdtemp()
base = run(tmp, "unanchored", UNANCHORED)
ledger_full = {r["group"]: float(r["reserve"]) for r in rows(f"{td}/ledger_preneed.csv")}
open(f"{tmp}/ledger_no_mp5.csv", "w").write("".join(l for l in open(f"{td}/ledger_preneed.csv") if not l.startswith("MP5,")))
base_h = run(tmp, "unanchored_horizon", UNANCHORED, horizon=True)
cases = [("anchored", run(tmp, "anchored", ANCHORED), ledger_full, base),
         ("unscaled", run(tmp, "unscaled", UNSCALED, f"{tmp}/ledger_no_mp5.csv"),
          {g: v for g, v in ledger_full.items() if g != "MP5"}, base),
         ("horizon", run(tmp, "anchored_horizon", ANCHORED, horizon=True), ledger_full, base_h)]
worst, n, fails = 0.0, 0, []

def comp(what, want, got, tol):
    global worst, n
    n += 1
    d = abs(want - got) / max(1.0, abs(want))
    worst = max(worst, d)
    if d > tol:
        fails.append(f"{what}: Go {got}, recomputed {want}")

for case, out, ledger, base in cases:
    summ0 = {r["group"]: r for r in rows(f"{base}/preneed/aggregate_summary.csv")}
    cf0 = rows(f"{base}/preneed/aggregate_cashflows.csv")
    groups = [g for g in summ0 if g != "ALL"]
    summ = {r["group"]: r for r in rows(f"{out}/preneed/aggregate_summary.csv")}
    factor = {}
    for g in groups:
        proj = float(summ0[g]["opening_reserve"])
        factor[g] = ledger[g] / proj if g in ledger else 1.0
        # The factor and the opening reserve, from the unanchored run's
        # opening (6 decimals) and the ledger.
        got = float(summ[g]["reserve_factor"]) if summ[g]["reserve_factor"] else 1.0
        comp(f"{case} {g} factor", factor[g], got, 1e-8)
        comp(f"{case} {g} opening", factor[g] * proj, float(summ[g]["opening_reserve"]), 1e-9)
        comp(f"{case} {g} unanchored opening", proj, float(summ[g]["opening_reserve_unanchored"]), 0)
        if (summ[g]["reserve_anchor"] == "ledger") != (g in ledger):
            fails.append(f"{case} {g}: reserve_anchor {summ[g]['reserve_anchor']!r}")
    comp(f"{case} ALL opening", sum(factor[g] * float(summ0[g]["opening_reserve"]) for g in groups), float(summ["ALL"]["opening_reserve"]), 1e-9)

    # Month-end reserves: each group's x its factor; ALL the sum of the
    # scaled groups. Every other column unchanged.
    cf = rows(f"{out}/preneed/aggregate_cashflows.csv")
    scaled = defaultdict(float)
    for r0, r in zip(cf0, cf):
        g, t = r0["group"], r0["month"]
        if (r["group"], r["month"]) != (g, t):
            sys.exit(f"{case}: aggregate_cashflows.csv rows are out of step")
        for k in r0:
            if k not in ("reserve_eom", "reserve_net_of_all_reinsurance", "reserve_net_of_coinsurance") and r0[k] != r[k]:
                fails.append(f"{case} {g} month {t} {k}: {r[k]}, unanchored {r0[k]}")
        # The line has no reinsurance, so its reserve net of ceded is its
        # (anchored) reserve.
        for k in ("reserve_net_of_all_reinsurance", "reserve_net_of_coinsurance"):
            if r[k] != r["reserve_eom"]:
                fails.append(f"{case} {g} month {t} {k}: {r[k]}, reserve_eom {r['reserve_eom']}")
        if g == "ALL":
            # Recomputed from the unanchored file's rounded values: allow the
            # rounding of each group's value times its factor.
            got, want = float(r["reserve_eom"]), scaled[t]
            if abs(got - want) > 1e-6 * len(groups) * (1 + max(factor.values())) + 1e-8 * abs(want):
                fails.append(f"{case} ALL month {t}: Go {got}, sum of scaled groups {want}")
            n += 1
            continue
        want = factor[g] * float(r0["reserve_eom"])
        scaled[t] += want
        # To the files' 6 decimals, and the factor recomputed from a rounded
        # opening reserve (to about 1e-9 relative).
        if abs(float(r["reserve_eom"]) - want) > 1e-6 * (1 + factor[g]) + 1e-8 * abs(want):
            fails.append(f"{case} {g} month {t}: Go {r['reserve_eom']}, recomputed {want}")
        n += 1

    if case == "horizon":  # nothing is held at the horizon, unanchored or anchored
        last = max(int(r["month"]) for r in cf)
        for r0, r in zip(cf0, cf):
            if int(r["month"]) == last:
                comp(f"{case} {r['group']} unanchored reserve at the horizon", 0.0, float(r0["reserve_eom"]), 0)
                comp(f"{case} {r['group']} anchored reserve at the horizon", 0.0, float(r["reserve_eom"]), 0)
        if not float(summ["ALL"]["horizon_inforce"]) > 0:
            fails.append(f"{case}: nothing in force at the horizon, so the case tests nothing")

    # Per-policy outputs are the projection's own.
    if open(f"{out}/preneed/policy_summary.csv").read() != open(f"{base}/preneed/policy_summary.csv").read():
        fails.append(f"{case}: policy_summary.csv differs from the unanchored run's")

    # The reconciliation shows the reserve before and after.
    rec = {r["group"]: r for r in rows(f"{out}/preneed/opening_reconciliation.csv")}
    for g in groups:
        comp(f"{case} {g} reconciliation projected", float(summ0[g]["opening_reserve"]), float(rec[g]["reserve_projected"]), 0)
        comp(f"{case} {g} reconciliation anchored", float(summ[g]["opening_reserve"]), float(rec[g]["reserve_anchored"]), 0)
        if g in ledger:
            comp(f"{case} {g} reconciliation diff", float(summ0[g]["opening_reserve"]) - ledger[g], float(rec[g]["reserve_diff"]), 1e-9)
    print(f"{case:9} factors " + ", ".join(f"{g} {factor[g]:.10f}" for g in groups) +
          f"  ALL opening {float(summ['ALL']['opening_reserve']):.2f} (unanchored {float(summ0['ALL']['opening_reserve']):.2f})")

for f in fails[:20]:
    print("MISMATCH", f)
print(f"{n} values compared, worst relative difference {worst:.2e}")
if fails:
    sys.exit(f"{len(fails)} mismatches")
print("all agree")
