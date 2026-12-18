"""Independent check of payout annuities (SPIA).

Runs the Go engine on the SPIA test fixtures (testdata/modelpoints_spia.csv,
every record, seriatim) and recomputes every contract month by month from
the raw tables, the in-force file and the engine's method, the in-force date rule included
(pending note 39), with no code shared with the engine: the payment schedule (counted in whole policy months
from the effective issue date, the 1st of the issue month: an annuity
immediate's payments in policy months k, 2k, ..., an annuity due's in 0, k,
..., each paid at the start of its month to the contracts in force then; a
first payment date read as the 1st of its month; a payment in a policy month
that began on or before the valuation date already made), the certain period from the
first payment, COLA compound and simple, the installment refund period and
its remainder, the payments made before the valuation date, or those given
in payments_to_date; payment_basis current, annuity_payment the payment
being paid at the valuation date, rebuilt into the first payment), the mortality
of each life (2012 IAM Period with Scale G2 from 2012, generational, for that
life's sex and issue age), the five states (both alive, primary only,
secondary only, certain-only, refund) on independent lives, the payments to
each (with survivor and refund cohorts, each with its own payments made to
date, for a refund on a joint annuity with a reduced survivor payment), the deferral return of premium and cash refunds, the expiries, and the
PVs and end in-force in the policy summary. The single premium is projected
(month 1) only for a new sale, issued on the valuation date: any other was
paid before the projection start (_lib/paid.py). The aggregate payout annuity
columns are checked as the sum of the contracts'.

Two runs: base, the fixture basis as shipped; horizon, the same with
lapse_at_horizon: true: every contract still in force at the end of the last
month (every state and cohort) lapses then, paid nothing (a payout annuity
has no cash value), so the last month's lapses are the end in force of the
base run and the end in force is 0, nothing else moving. A third run,
spia_lump_sums, projects testdata/modelpoints_spia_lumps.csv: scheduled lump
sums (in-force lump_sums, USL01_4a), guaranteed or life-contingent.
Every shipped row also checks opening and each month-end direct prospective
reserve from raw scheduled payments, refunds and premiums. All output IDs
and months are checked for completeness and finite values.

F-14 remains the chosen chargeback trigger. These shipped bases have
zero commission chargeback rates, so both readings have the same reserve.

Assumes the fixture basis as written below. Usage, from the repo root:
python3 check/independent_spia.py ."""
import csv, sys, os, subprocess, datetime as dt, math
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
from _lib.payout_raw import prospective, compare, unique_rows, checked_ids, id_mutation_probes, complete_months, mutation_probes, fail_hook
sys.excepthook = fail_hook
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
N = 600
from _lib import payout_raw as raw
DISC = raw.configure(f"{td}/liability_assumptions_spia.yaml", VAL, N)
TAU = raw.TAU
project = raw.project

# --- run and compare -------------------------------------------------------------
def run(name, horizon, mps=f"{td}/modelpoints_spia.csv", layout=f"{td}/inforce/actuarigo_spia.yaml"):
    tmp = mkdtemp()
    basis = f"{td}/liability_assumptions_spia.yaml"
    if horizon:
        basis = f"{tmp}/basis.yaml"
        open(basis, "w").write(f"extends: {td}/liability_assumptions_spia.yaml\nlapse_at_horizon: true\n")
    open(f"{tmp}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\ncash_flow_timing: {TAU}\nlines_of_business:\n"
        f"  - {{name: spia, product: spia, inforce: {mps}, inforce_layout: {layout}, "
        f"assumptions: {basis}}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(f"{tmp}/projection.yaml"), "-financials", "none", "-nonforfeiture", "none",
                        "-seriatim", "-detail", "all", "-workers", "1", "-out", f"{tmp}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"the engine failed:\n{p.stderr}")
    out = f"{tmp}/out/spia"
    points = list(csv.DictReader(open(mps)))
    checked_ids(points, f"{name} raw records")
    summary = unique_rows(f"{out}/policy_summary.csv", [mp["id"] for mp in points])
    id_mutation_probes(points, f"{out}/policy_summary.csv")
    worst, n, bad = 0.0, 0, []
    agg, total_lapsed = {}, 0.0
    def cmp(what, want, got, tol):
        nonlocal worst, n
        compare(want, got, what, tol)
        n += 1
        d = abs(want - got) / max(1.0, abs(want))
        worst = max(worst, d)
    reserve_checks = 0
    negative_reserves = 0
    for mp in points:
        rows, s, labels = project(mp)
        opening, reserves = prospective(rows, DISC, TAU,
            lambda r: r["annuity_payments"] + r["death_benefits"] - r["premiums"])
        negative_reserves += int(opening < -1) + sum(x < -1 for x in reserves)
        s["opening_reserve"] = opening
        for row, reserve in zip(rows, reserves):
            row["reserve_eom"] = reserve
        lapsed = 0.0
        if horizon:  # the lapse at the horizon: every contract left lapses at the end of the last month, paid nothing
            lapsed, s["end_inforce"] = s["end_inforce"], 0.0
            total_lapsed += lapsed
        got = list(csv.DictReader(open(f"{out}/{mp['id']}_cashflows.csv")))
        complete_months(got, N)
        if mp is points[0]:
            mutation_probes(got, reserves[0])
        for t, (r, g) in enumerate(zip(rows, got)):
            for k, want in r.items():
                if not k.startswith("_"):
                    cmp(f"{mp['id']} month {t + 1} {k}", want, float(g[k]), 1e-9)  # the detail has 10 decimals
                    reserve_checks += k == "reserve_eom"
            for k in ("expenses", "commissions", "surrenders", "lapses"):
                want = lapsed if k == "lapses" and t == N - 1 else 0.0
                cmp(f"{mp['id']} month {t + 1} {k}", want, float(g[k]), 1e-9)
            a = agg.setdefault(t, dict.fromkeys(["both_alive_bom", "survivor_inforce_bom", "refund_inforce_bom", "primary_deaths",
                                                 "secondary_deaths", "survivor_payments", "refund_payments", "annuity_death_benefits"], 0.0))
            if r["_joint"]:
                a["both_alive_bom"] += r["both_alive_bom"]
                a["survivor_inforce_bom"] += r["primary_only_bom"] + r["secondary_only_bom"]
            for k in ("refund_inforce_bom", "primary_deaths", "secondary_deaths", "survivor_payments", "refund_payments"):
                a[k] += r[k]
            a["annuity_death_benefits"] += r["death_benefits"]
        row = summary[mp["id"]]
        for k, want in s.items():
            cmp(f"{mp['id']} {k}", want, float(row[k]), 1e-6)  # the summary has 6 decimals
            reserve_checks += k == "opening_reserve"
        for k, want in labels.items():
            if row[k] != want:
                bad.append(f"{mp['id']} {k}: want {want}, engine {row[k]}")
    aggregate = [g for g in csv.DictReader(open(f"{out}/aggregate_cashflows.csv")) if g["group"] == "ALL"]
    complete_months(aggregate, N)
    for g in aggregate:
        for k, want in agg[int(g["month"]) - 1].items():
            cmp(f"ALL month {g['month']} {k}", want, float(g[k]), 1e-6)
    print(f"{name}: {len(points)} records, {n} values compared ({reserve_checks} reserves, {negative_reserves} negative), worst relative difference {worst:.2e}" + (f"; {total_lapsed:.6f} lapsed at the horizon" if horizon else ""))
    if bad:
        print("\n".join(bad[:20]))
    return not bad

ok = run("spia", False)
ok &= run("spia_horizon", True)
# Lump sums (USL01_4a), on their own fixture: the shipped SPIA line is unchanged.
ok &= run("spia_lump_sums", False, f"{td}/modelpoints_spia_lumps.csv", f"{td}/inforce/actuarigo_spia_lumps.yaml")
if not ok:
    print("FAIL values disagree")
    sys.exit(1)
print("all agree")
