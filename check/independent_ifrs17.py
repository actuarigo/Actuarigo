"""Gating, raw-input IFRS 17 check (IF5 §3), on the IF fixture.

Runs the fixture's closes through the command line (period new, run and sign)
on a scratch copy, with the risk adjustment's mortality and longevity shocks
given (0.15 and 0.2, made up), and recomputes from the raw inputs only (the
in-force files, the assumption files, the mortality and improvement tables,
the market files' quoted curves and the actuals files):

- the payout case first (testdata/reporting/ifrs17/payout, its three closes
  2026-01-31, 2026-04-30 and 2026-07-31, every payment 20% lower for the same
  single premium so its group carries a CSM, as the Go acceptance test's
  chain): every record projected by check/_lib/payout_raw.py with the basis's
  maintenance expense added; each record's cohort (block, product type,
  annual issue year, profitability at initial recognition, entity); each cohort's present values
  by component (premiums, claims, expenses, acquisition, the fulfillment cash
  flows, the coverage units) at the current curve and at the locked-in curve
  (the initial recognition curve rolled on its own forward rates); the risk
  adjustment by stressed present value with the blank combination; the CSM or
  loss at initial recognition; at each later close the roll-forward
  (accretion at the opening locked-in curve, the experience item off the
  expected in-force, the prior close's survivors, and the actual one, the
  loss component's allocation, the release by the payment in force) and
  insurance revenue;
- then the mixed fixture's term and whole life groups, and the coinsured
  term deal's groups measured gross, at its first two closes:
  check/_lib/term_raw.py and whole_life_raw.py with no cash values (the close
  runs with no nonforfeiture basis): at the first close the groups, the
  present values by component at both curves, the risk adjustment and the CSM
  or loss at initial recognition; at the second (the same in-force files, no
  actuals file, and the lapse rates changed: LAPSE, written into the scratch
  copy's assumption files for the close and applied here to the original
  files) the same measurement, then the roll-forward: accretion, the
  experience item, the lapse change measured at the locked-in curve (its risk
  adjustment at the opening curve, as every step before the economic one),
  the loss component's allocation, the release by coverage units, and
  insurance revenue.

Relative tolerance 1e-9 (a cent floor through ebs_raw.compare's max(1, |x|));
insurance revenue, read from ifrs17_cohorts.csv, which has six decimals, is
allowed half its last decimal on top.

NOT recomputed (IF5 §3's exclusions): the mixed fixture's payout annuity line,
reinsurance held (the held groups and the held statement rows), the other comprehensive income
split, the loss-recovery component, and the stochastic mean (the fixture runs
one path). Outside §3's list, also not recomputed: the statements other than
revenue, the reconciliations and the disclosures; the cost-of-capital and
supplied risk adjustment methods are not exercised.

Run with --dated to select the raw ACT-216 contingent-dividend and dated
coinsurance cases. The ordinary gate runs those cases alongside these IF5
comparisons, with those of dated treaties limited to existing or new business.
Adding --scope selects the latter alone.

--perturb-curve-bp N shifts every quoted rate of the current curve by N basis
points in the raw recomputation only: the check must then FAIL.

Synthetic fixture; unvetted; not IFRS 17 financial statements. Raw numerical
expectations never read engine output; the engine's files are compared with.
"""
import csv
import datetime as dt
import math
import os
import shutil
import subprocess
import sys
from pathlib import Path

import yaml

from _lib import ifrs17_dated, payout_raw, term_raw, whole_life_raw
from _lib.ebs_raw import compare
from _lib.model import paths, engine
from _lib.paid import paid_months
from _lib.scratch import mkdtemp
from _lib import costitems as cost  # noqa: E402

SHOCKS = {"mortality_up": 0.15, "longevity": -0.2}
TAU = 0.5
PERTURB = 0.0


class Record(dict):
    """An in-force row read with "" for a column it does not have."""
    def __missing__(self, key):
        return ""


def rows(path):
    with open(path, newline="") as f:
        return [Record(r) for r in csv.DictReader(line for line in f if not line.startswith("#"))]


def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, 1)


# --- curves, by hand from the quoted points -----------------------------------
def quoted(market, name):
    data = yaml.safe_load(Path(market).read_text())
    for c in data["curves"]:
        if c["name"] == name:
            pts = []
            for tenor, r in c["values"].items():
                n = int(tenor[:-1]) * (12 if tenor[-1] == "y" else 1)
                if tenor[-1] not in "my":
                    raise ValueError(f"{market}: tenor {tenor}")
                pts.append((n, float(r)))
            return sorted(pts)
    raise ValueError(f"{market}: no curve {name}")


def spots(points, months, bump=0.0):
    """Annual effective spots by month 0..months: linear in the month between
    tenors, flat outside, the spot at 0 that of month 1."""
    out = [0.0] * (months + 1)
    for m in range(1, months + 1):
        if m <= points[0][0]:
            r = points[0][1]
        elif m >= points[-1][0]:
            r = points[-1][1]
        else:
            k = next(i for i, (n, _) in enumerate(points) if n >= m)
            (a, ra), (b, rb) = points[k - 1], points[k]
            r = ra + (rb - ra) * (m - a) / (b - a)
        out[m] = r + bump
    out[0] = out[1]
    return out


def flat(s):
    """D(m) = (1 + s(m))^(-m/12), the last spot held."""
    return lambda m: (1 + s[min(m, len(s) - 1)]) ** (-m / 12)


def rolled(s, n):
    """The curve n months on, on its own forwards: D(m + n) / D(n), beyond the
    last spot the last month's forward held."""
    last = len(s) - 1
    def D(m):
        if m <= last:
            return (1 + s[m]) ** (-m / 12)
        dl, dp = (1 + s[last]) ** (-last / 12), (1 + s[last - 1]) ** (-(last - 1) / 12)
        return dl * (dl / dp) ** (m - last)
    return lambda m: D(m + n) / D(n)


def at(D, t, tau):
    return D(t) * (D(t + 1) / D(t)) ** tau


# --- present values by component ------------------------------------------------
def pv(flows, D):
    """flows: per month dicts of premiums, claims, expenses, acquisition, units."""
    out = dict(premiums=0.0, claims=0.0, expenses=0.0, acquisition=0.0, cu_future=0.0)
    for t, f in enumerate(flows):
        d = at(D, t, TAU)
        out["premiums"] += f["premiums"] * d
        out["claims"] += f["claims"] * d
        out["expenses"] += f["expenses"] * d
        out["acquisition"] += f["acquisition"] * d
        out["cu_future"] += f["units"] * D(t)
    out["outflows"] = out["claims"] + out["expenses"] + out["acquisition"]
    out["fcf_pv"] = out["outflows"] - out["premiums"]
    return out


def add(a, b, w=1.0):
    n = max(len(a), len(b))
    out = []
    for t in range(n):
        x = a[t] if t < len(a) else dict.fromkeys(b[0], 0.0)
        y = b[t] if t < len(b) else dict.fromkeys(a[0], 0.0)
        out.append({k: x[k] + w * y[k] for k in x})
    return out


# --- the payout projection ------------------------------------------------------
def payout_basis(source, scratch, mult):
    """The basis file with its expenses taken out (payout_raw takes none: they
    are added here) and its mortality scalar times mult (a stress)."""
    basis = yaml.safe_load(Path(source).read_text())
    per_policy = float(cost.expense(basis, "maintenance", "per_policy"))
    upfront = float(cost.commission(basis, "premium", "first"))
    acq_pp = float(cost.expense(basis, "acquisition", "per_policy"))
    rest = cost.with_items(basis, [it for it in basis["expenses"]["items"] if (it.get("counts_as"), it.get("charged_on")) not in (("maintenance", "per_policy"), ("acquisition", "per_policy"))],
                           [it for it in basis["commissions"]["items"] if not (it.get("charged_on", "premium") == "premium" and it.get("to_policy_year") == 1)])
    if cost.expense_inflation(basis) or cost.any_cost(rest):
        raise ValueError("payout basis changed: extend the raw expenses")
    basis["expenses"]["items"] = []
    basis["commissions"]["items"] = []
    basis["mortality"]["scalar"] = float(basis["mortality"]["scalar"]) * mult
    path = Path(source).parent / f"_check_{os.getpid()}_{mult}.yaml"
    path.write_text(yaml.safe_dump(basis))
    scratch.append(path)
    return path, per_policy, upfront, acq_pp


def payout_flows(recs, source, val, months, mult, counts=None):
    """Each record's monthly flows (premiums, claims, expenses, acquisition,
    units) by id, at the valuation date, the mortality scalar times mult."""
    made = []
    try:
        path, per_policy, upfront, acq_pp = payout_basis(source, made, mult)
        payout_raw.configure(path, val, months)
        out = {}
        for r in recs:
            mp = Record(r)
            mp["single_premium"] = r["premiums_paid"]
            if counts is not None:
                mp["policy_count"] = repr(counts[r["id"]])
            flows, _, _ = payout_raw.project(mp)
            issued_in = paid_months(dt.date.fromisoformat(r["issue_date"]), dt.date.fromisoformat(val)) == 0
            out[r["id"]] = [dict(premiums=f["premiums"], claims=f["annuity_payments"] + f["death_benefits"],
                                 # the single premium's commission is policy year 1's: acquisition (IP1 §3)
                                 expenses=(f["inforce_bom"] + f["certain_inforce_bom"]) * per_policy / 12,
                                 acquisition=(f["inforce_bom"] * acq_pp if t == 0 and issued_in else 0.0) + upfront * f["premiums"],
                                 units=f["annuity_payments"], inforce=f["inforce_bom"]) for t, f in enumerate(flows)]
        return out
    finally:
        for p in made:
            p.unlink()


# --- term and whole life projections ----------------------------------------------
def life_flows(kind, recs, model, root, basis_path, months, mult, val="2026-01-31", lapse=None, counts=None):
    """Each record's monthly flows at the valuation date val, the mortality
    scalar times mult, the lapse rates by policy year replaced by lapse (an
    assumption change) and each record's policy count by counts (the
    expected in-force) where given."""
    basis = yaml.safe_load(Path(basis_path).read_text())
    basis["mortality"]["scalar"] = float(basis["mortality"]["scalar"]) * mult
    if lapse is not None:
        basis["lapse"]["rates_by_policy_year"] = list(lapse)
    nfpath = Path(model) / "nonforfeiture/preneed_us_snfl.yaml"
    nf = yaml.safe_load(nfpath.read_text())
    day = dt.date.fromisoformat(val)
    keep = term_raw.START, whole_life_raw.VAL
    term_raw.START, whole_life_raw.VAL = day + dt.timedelta(days=1), day
    try:
        out = {}
        for r in recs:
            if counts is not None:
                r = Record(r)
                r["policy_count"] = repr(counts[r["id"]])
            if kind == "term":
                # no nonforfeiture basis on the close: no cash values
                flows, _, _ = term_raw.project(r, basis, dict(nf, cash_values_from_policy_month=10 ** 9), root, model, months=months, tau=TAU)
            else:
                b = dict(basis)
                b.pop("rpu_election", None)
                b["cash_values"] = {"pct_of_face": {"interpolate": True, "by_policy_year": [0.0]}}
                flows, _ = whole_life_raw.project(r, b, Path(basis_path), nf, nfpath, months, TAU)
            out[r["id"]] = [dict(premiums=f["premiums"], claims=f["death_benefits"] + f["surrenders"],
                                 # policy year 1 commission is an acquisition cash flow (IP1 §3)
                                 expenses=f["maintenance_expenses"] + f["premium_expenses"] + f["commissions"] - f["_commissions_year1"],
                                 acquisition=f["acquisition_expenses"] + f["_commissions_year1"],
                                 # coverage units: the policies in force at the start of the
                                 # month times the death benefit a death that month pays, with
                                 # or without expected deaths; on these fixtures that is the
                                 # start-of-month face (_death_benefit_bom), as no benefit
                                 # moves within the month
                                 units=f["inforce_bom"] * f["_death_benefit_bom"], inforce=f["inforce_bom"])
                            for f in flows]
        return out
    finally:
        term_raw.START, whole_life_raw.VAL = keep


# --- the closes through the command line -------------------------------------------
def run_close(root, model, projection, date, prior):
    text = projection.read_text().splitlines()
    projection.write_text("\n".join("valuation_date: " + date if l.startswith("valuation_date:") else l for l in text) + "\n")
    common = ["go", "run", "./cmd/actuarigo", "period"]
    for verb, extra in (("new", ["-nonforfeiture", "none", "-financials", "none"] + (["-prior", prior] if prior else [])),
                        ("run", []), ("sign", ["-by", "Independent check"])):
        cmd = engine(model, common[:3] + ["period", verb, "-model", str(projection), "-date", date] + extra)
        res = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
        if res.returncode:
            raise ValueError(f"period {verb} {date} failed ({res.returncode}): {res.stderr[-1500:]} {res.stdout[-800:]}")
    folder = projection.parent / "valuations" / "closes" / date
    if not (folder / "SIGNED").exists():
        raise ValueError(f"{date}: not signed")
    return folder


def scalar(folder, node):
    path = folder / "results" / (node.replace("/", "__").replace("=", "-") + ".scalars.yaml")
    data = yaml.safe_load(path.read_text())
    if data.get("node") != node or len(data.get("scalars") or []) != 1:
        raise ValueError(f"{node}: missing or duplicate scalar")
    return float(data["scalars"][0]["value"])


def held_unit(unit):
    """Whether a group's label is a cohort of reinsurance held's, by its shape as the
    engine reads it: held/<treaty>/<issue year>/<entity>, four parts, where an issued
    cohort has five (<block>/<product>/<issue year>/<profitability>/<entity>), its block
    possibly named held. The groups file's labels always carry the entity."""
    parts = unit.split("/")
    return parts[0] == "held" and len(parts) in (3, 4)


def groups_of(folder, lines):
    out = {}
    for r in rows(folder / "groups.csv"):
        # A ceding line's records are in a group of reinsurance contracts
        # held too: not recomputed here.
        if r["line"] in lines and not held_unit(r["unit"]):
            out[r["id"]] = r["unit"]
    return out


# --- the hand pieces ---------------------------------------------------------------
def fiscal_year(issue, year_end_month):
    d = dt.date.fromisoformat(issue)
    return d.year + (1 if d.month > year_end_month else 0)


def group_flows(ids, flows):
    total = []
    for i in ids:
        total = add(total, flows[i]) if total else [dict(f) for f in flows[i]]
    return total


def assign_groups(recs, flows, D, paid_from, prefix, entity, year_end):
    """Each record's cohort (prefix: its block and product type, IP1 §4.1): the outflows less the inflows (the premiums paid
    since paid_from received), as a share of the premiums, at the current
    curve; onerous above 0, otherwise the remaining group (no margin given, no
    onerous test load given). A record issued before paid_from at the first
    close starts fresh: other, not tested (IP1 §1)."""
    out = {}
    for r in recs:
        if r["issue_date"] < paid_from:
            out[r["id"]] = f"{prefix}/{fiscal_year(r['issue_date'], year_end)}/other/{entity}"
            continue
        v = pv(flows[r["id"]], D)
        paid = record_paid(r) if r["issue_date"] >= paid_from else 0.0
        den = v["premiums"] + paid or v["outflows"]
        ratio = (v["fcf_pv"] - paid) / den if den else 0.0
        prof = "onerous" if ratio > 0 else "other"
        out[r["id"]] = f"{prefix}/{fiscal_year(r['issue_date'], year_end)}/{prof}/{entity}"
    return out


def fresh(recs, ids, start):
    """A cohort whose records were all issued before start at a fresh start:
    no loss component, a CSM only where it is an asset (IP1 §1)."""
    return all(r["issue_date"] < start for r in recs if r["id"] in ids)


def record_paid(r):
    """Premiums paid before the close: the in-force file's, else one annual premium."""
    if r["premiums_paid"] != "":
        return float(r["premiums_paid"]) * float(r["policy_count"])
    if r["premium_mode"] != "annual":
        raise ValueError(f"{r['id']}: the check takes annual premiums")
    return float(r["modal_premium"]) * float(r["policy_count"])


def ra_of(base, stressed):
    loss = {s: max(0.0, stressed[s]["fcf_pv"] - base["fcf_pv"]) for s in stressed}
    # the blank combination: the larger lapse loss (not run), plus the
    # larger of mortality and longevity, plus the expense loss (not run)
    return max(loss["mortality_up"], loss["longevity"])


class Gate:
    def __init__(self):
        self.n, self.worst, self.revenue, self.csm, self.changes, self.alloc = 0, 0.0, 0, 0, 0, 0

    def __call__(self, want, got, label, written=False):
        """written: got is read from a CSV file the close writes with six
        decimals, so half its last decimal is allowed on top."""
        if written and abs(want - got) <= 5e-7:
            got = want
        self.worst = max(self.worst, compare(want, got, label, 1e-9))
        self.n += 1


def main():
    global PERTURB
    if sys.argv[1:2] == ["--dated"]:
        ifrs17_dated.main(sys.argv[2:], run_close)
        return
    args = [a for a in sys.argv[1:]]
    if "--perturb-curve-bp" in args:
        i = args.index("--perturb-curve-bp")
        PERTURB = float(args[i + 1]) / 10000
        del args[i:i + 2]
    root, model = paths([sys.argv[0]] + args)
    source = Path(model) / "reporting/ifrs17"
    if not (source / "payout/projection.yaml").exists():
        raise ValueError(f"IFRS 17 fixture unavailable: {source}")
    temp = Path(mkdtemp(prefix="if5_ifrs17_"))
    fixture = temp / "testdata/reporting/ifrs17"
    shutil.copytree(source, fixture, ignore=shutil.ignore_patterns("expected", "store", "closes"))
    for f in ("interest_scenarios.yaml", "interest_scenarios.csv"):
        shutil.copy2(Path(model) / f, temp / "testdata" / f)
    os.symlink(Path(root) / "tables", temp / "tables")
    for val in (fixture / "valuations/ifrs17.yaml", fixture / "payout/valuations/ifrs17.yaml"):
        text = val.read_text()
        val.write_text(text.replace("settings:\n", "settings:\n  ra_mortality_shock: 0.15\n  ra_longevity_shock: 0.2\n", 1))
    gate = Gate()
    payout(root, model, source, fixture, gate)
    if gate.csm == 0:
        raise ValueError("no payout cohort carries a CSM into a later close: the roll-forward is not exercised")
    mixed(root, model, source, fixture, gate)
    if gate.changes == 0:
        raise ValueError("the lapse change moved no cohort: the assumption change is not exercised")
    ifrs17_dated.check(root, model, run_close)
    print(f"PASS IFRS 17 raw-input gate: {gate.n} comparisons at 1e-9 relative; worst {gate.worst:.3g}. "
          "Payout case at its three closes: cohorts, PVs by component at both curves, risk adjustment, CSM at "
          "initial recognition, then at each later close accretion, experience, release, the loss component's "
          "allocation and insurance revenue; the mixed fixture's term, whole life and coinsured term (gross) "
          "cohorts at its first close and at its second, with the lapse change measured at the locked-in curve. "
          f"{gate.revenue} later-close roll-forwards ({gate.csm} with a CSM, {gate.alloc} with a loss component "
          f"allocation, {gate.changes} moved by the lapse change). Not recomputed: see the docstring.")


def payout(root, model, source, fixture, gate):
    proj = fixture / "payout/projection.yaml"
    # Every payment 20% lower for the same single premium (made up, as the
    # Go acceptance test's chain), so the group carries a CSM to roll
    # forward; the raw recomputation reads the same scratch file.
    spia = fixture / "payout/inforce/spia.csv"
    lines = spia.read_text().splitlines()
    head = lines[0].split(",")
    k = head.index("annuity_payment")
    out = [lines[0]]
    for line in lines[1:]:
        cells = line.split(",")
        cells[k] = f"{float(cells[k]) * 0.8:.2f}"
        out.append(",".join(cells))
    spia.write_text("\n".join(out) + "\n")
    recs = rows(spia)
    basis = fixture / "assumptions/spia.yaml"  # the scratch copy: the stressed bases are written beside it
    N = 45 * 12
    d1, d2, d3 = "2026-01-31", "2026-04-30", "2026-07-31"
    f1 = run_close(root, model, proj, d1, None)
    f2 = run_close(root, model, proj, d2, d1)
    f3 = run_close(root, model, proj, d3, d2)
    cur = {d: spots(quoted(source / "market" / f"{d}.yaml", "ifrs_rf"), 46 * 12, PERTURB) for d in (d1, d2, d3)}
    # The first close: projections, groups, measurement.
    base1 = payout_flows(recs, basis, d1, N, 1.0)
    st1 = {s: payout_flows(recs, basis, d1, N, 1 + x) for s, x in SHOCKS.items()}
    hand = assign_groups(recs, base1, flat(cur[d1]), "2026-01-01", "payout/spia", "payout_co", 12)
    eng = groups_of(f1, {"spia"})
    if hand != eng:
        raise ValueError(f"payout cohorts: by hand {sorted(set(hand.values()))}, the close's {sorted(set(eng.values()))}; differ on {[i for i in hand if hand[i] != eng.get(i)]}")
    acts = {r["item"]: float(r["amount"]) for r in rows(fixture / "payout/actuals/2026-01-31.csv")}
    linepaid = sum(record_paid(r) for r in recs if r["issue_date"] >= "2026-01-01")
    units = sorted(set(hand.values()))
    m1 = {}
    for u in units:
        ids = [i for i in hand if hand[i] == u]
        g = group_flows(ids, base1)
        v = pv(g, flat(cur[d1]))  # locked = current at initial recognition
        ra = ra_of(v, {s: pv(group_flows(ids, st1[s]), flat(cur[d1])) for s in SHOCKS})
        for part in ("premiums", "claims", "expenses", "acquisition", "fcf_pv", "cu_future"):
            gate(v[part], scalar(f1, f"ifrs17/fcf_current/unit={u}/{part}"), f"payout {d1} {u} {part} (current)")
            gate(v[part], scalar(f1, f"ifrs17/fcf_locked/unit={u}/{part}"), f"payout {d1} {u} {part} (locked)")
        gate(ra, scalar(f1, f"ifrs17/ra/unit={u}"), f"payout {d1} {u} risk adjustment")
        paid = sum(record_paid(r) for r in recs if r["id"] in ids and r["issue_date"] >= "2026-01-01")
        cash = {k: acts.get(k, 0.0) for k in ("premiums", "acquisition", "claims", "expenses")}
        share = paid / max(cash["premiums"], linepaid)
        p0 = share * (cash["premiums"] - cash["acquisition"] - cash["claims"] - cash["expenses"])
        x = v["fcf_pv"] + ra - p0
        lc = 0.0 if fresh(recs, ids, "2026-01-01") else max(0.0, x)
        gate(max(0.0, -x), scalar(f1, f"ifrs17/csm/unit={u}"), f"payout {d1} {u} CSM at initial recognition")
        gate(lc, scalar(f1, f"ifrs17/csm/unit={u}/loss_component"), f"payout {d1} {u} loss at initial recognition")
        m1[u] = dict(ids=ids, flows=g, ra=ra, csm=max(0.0, -x), lc=lc, acq=share * cash["acquisition"] + v["acquisition"],
                     ce_locked=v["claims"] + v["expenses"])
    # The later closes: each close's in-force file is the same records at
    # the same counts, so the expected in-force (the prior close's survivors)
    # differs from it and gives an experience item.
    later(gate, "payout", m1, units, recs, base1, cur, [d1, d2, d3], [f1, f2, f3],
          lambda d, mult, counts=None: payout_flows(recs, basis, d, N, mult, counts), "spia")
    eng3 = groups_of(f3, {"spia"})
    if eng3 != hand:
        raise ValueError("payout cohorts moved at the third close")


def later(gate, tag, state, units, recs, flows1, cur, dates, folders, project, line, change=None):
    """The later closes of each group, closing after closing: the opening is
    the prior close's (state, by hand), the expected in-force the prior
    close's survivors. project(date, mult, counts) projects the records
    (counts: the policy count by id; mult: the mortality scalar's
    multiplier); change = (date, changed): changed(mult) projects the records
    after the assumption change made at that close (none: no change)."""
    prev = flows1
    for k in range(1, len(dates)):
        dp, d, fp, f = dates[k - 1], dates[k], folders[k - 1], folders[k]
        n = (dt.date.fromisoformat(d).year - dt.date.fromisoformat(dp).year) * 12 + dt.date.fromisoformat(d).month - dt.date.fromisoformat(dp).month
        if groups_of(f, {line}) != groups_of(fp, {line}):
            raise ValueError(f"{tag} cohorts moved at {d}")
        # The locked-in curve: the first close's, rolled on its own
        # forwards to the opening and to the close.
        gone = (dt.date.fromisoformat(dp).year - dt.date.fromisoformat(dates[0]).year) * 12 + dt.date.fromisoformat(dp).month - dt.date.fromisoformat(dates[0]).month
        lock_open, lock = rolled(cur[dates[0]], gone), rolled(cur[dates[0]], gone + n)
        surv = {r["id"]: prev[r["id"]][n]["inforce"] for r in recs}
        exp = project(d, 1.0, surv)
        expst = {s: project(d, 1 + x, surv) for s, x in SHOCKS.items()}
        act = project(d, 1.0)
        actst = {s: project(d, 1 + x) for s, x in SHOCKS.items()}
        new, newst = act, actst
        if change and change[0] == d:
            new, newst = change[1](1.0), {s: change[1](1 + x) for s, x in SHOCKS.items()}
        before = flat(cur[dp])  # the steps before the economic one: the opening curve as quoted
        for u in units:
            o = state[u]
            ids = o["ids"]
            def meas(fl, sts, D):
                v = pv(group_flows(ids, fl), D)
                return v, ra_of(v, {s: pv(group_flows(ids, sts[s]), D) for s in SHOCKS})
            vc, rac = meas(new, newst, flat(cur[d]))
            vl = pv(group_flows(ids, new), lock)
            for part in ("premiums", "claims", "expenses", "acquisition", "fcf_pv", "cu_future"):
                gate(vc[part], scalar(f, f"ifrs17/fcf_current/unit={u}/{part}"), f"{tag} {d} {u} {part} (current)")
                gate(vl[part], scalar(f, f"ifrs17/fcf_locked/unit={u}/{part}"), f"{tag} {d} {u} {part} (locked)")
            gate(rac, scalar(f, f"ifrs17/ra/unit={u}"), f"{tag} {d} {u} risk adjustment")
            # Future service at the locked-in curve, the risk adjustment at
            # the opening curve: the expected step, the experience of the
            # in-force (old assumptions), the assumption change.
            _, re = meas(exp, expst, before)
            fe = pv(group_flows(ids, exp), lock)["fcf_pv"]
            _, rx = meas(act, actst, before)
            fx = pv(group_flows(ids, act), lock)["fcf_pv"]
            _, rn = meas(new, newst, before)
            fn = vl["fcf_pv"]
            experience = -((fx + rx) - (fe + re))
            non_economic = -((fn + rn) - (fx + rx))
            acc = o["csm"] * (1 / lock_open(n) - 1)  # at the opening locked-in curve
            csm, lc, chg = o["csm"] + acc, o["lc"], experience + non_economic
            if chg >= 0:
                back = min(lc, chg); lc -= back; csm += chg - back
            else:
                drop = min(csm, -chg); csm -= drop; lc += -chg - drop
            future = vl["cu_future"]
            provided = sum(x["units"] for x in o["flows"][:n])  # the prior close's path, undiscounted
            Ece = sum(x["claims"] + x["expenses"] for x in o["flows"][:n])
            alloc = 0.0
            if lc > 0 and (o["lc"] > 0 or future == 0):
                alloc = lc
                if future:
                    alloc = min(lc, max(0.0, o["lc"] / (o["ce_locked"] + o["ra"]) * (Ece + o["ra"] - re)))
                lc -= alloc
            share = provided / (provided + future) if provided + future else 1.0
            release = csm * share
            rec = o["acq"] * share  # acquisition cash flows recovered by coverage units
            # Insurance revenue: the period's expected claims and expenses,
            # the risk adjustment expired (opening less the expected step's)
            # less its economic change, less the loss component's
            # allocation, the CSM release and the acquisition recovered.
            revenue = Ece + (o["ra"] - re) - (rac - rn) - alloc + release + rec
            for part, want in (("accretion", acc), ("experience", experience), ("non_economic", non_economic),
                               ("lc_allocation", alloc), ("release", release), ("", csm - release), ("loss_component", lc)):
                node = f"ifrs17/csm/unit={u}" + (f"/{part}" if part else "")
                gate(want, scalar(f, node), f"{tag} {d} {u} {part or 'closing CSM'}")
            gate(revenue, groups_row(f, u)["insurance_revenue"], f"{tag} {d} {u} insurance revenue", written=True)
            gate.revenue += 1
            gate.csm += o["csm"] > 0
            state[u] = dict(ids=ids, csm=csm - release, lc=lc, ra=rac, acq=o["acq"] - rec,
                            ce_locked=vl["claims"] + vl["expenses"], flows=group_flows(ids, new))
            gate.changes += non_economic != 0
            gate.alloc += alloc > 0
        prev = new


# The cohorts file's product and profitability columns are in words (the
# product pages' names); its cohort column is the label in words.
PRODUCT_WORDS = {"Term life": "term", "Whole life": "whole_life", "Payout annuity (SPIA / DIA)": "spia"}
PROFITABILITY_WORDS = {"Onerous": "onerous", "Other": "other", "No significant possibility of becoming onerous": "no_significant_risk"}


def groups_row(folder, unit):
    for r in rows(folder / "ifrs17_cohorts.csv"):
        product = PRODUCT_WORDS.get(r["product"], r["product"]) or "whole_block"
        key = "/".join((r["block"], product, r["issue_year"], PROFITABILITY_WORDS.get(r["profitability"], r["profitability"]), r["entity"]))
        if key == unit:
            label = (r["product"] + " " if r["product"] else "") + r["issue_year"] + " · " + r["profitability"]
            if r["cohort"] != label:
                raise ValueError(f"ifrs17_cohorts.csv: the cohort {unit}'s label {r['cohort']!r}, from its place columns {label!r}")
            return {k: float(v) for k, v in r.items() if k not in ("cohort", "entity", "block", "product", "issue_year", "profitability", "locked_in_curve", "held") and v != ""}
    raise ValueError(f"{folder.name}: no row for {unit}")


# The lapse change made at the mixed fixture's second close (made up): every
# policy year's rate a fifth higher for whole life, a tenth lower for term.
LAPSE = {"wl": [0.096, 0.072, 0.06, 0.048, 0.036], "term": [0.072, 0.054, 0.045, 0.036]}


def mixed(root, model, source, fixture, gate):
    proj = fixture / "projection.yaml"
    d1, d2 = "2026-01-31", "2026-04-30"
    f1 = run_close(root, model, proj, d1, None)
    # The second close: the same in-force files (no new contracts, the
    # expected in-force differs from them), no actuals file, and the lapse
    # change written into the scratch copy's assumption files; the raw
    # recomputation applies LAPSE itself to the original files.
    for line, rates in LAPSE.items():
        path = fixture / "assumptions" / f"{line}.yaml"
        basis = yaml.safe_load(path.read_text())
        old = "lapse:\n  rates_by_policy_year: " + yaml.safe_dump(basis["lapse"]["rates_by_policy_year"], default_flow_style=True).strip()
        text = path.read_text()
        if text.count(old) != 1:
            raise ValueError(f"{path.name}: the lapse rates are not where the check expects them")
        path.write_text(text.replace(old, "lapse:\n  rates_by_policy_year: [" + ", ".join(repr(r) for r in rates) + "]"))
    f2 = run_close(root, model, proj, d2, d1)
    cur = {d: spots(quoted(source / "market" / f"{d}.yaml", "ifrs_rf"), 16 * 12, PERTURB) for d in (d1, d2)}
    D = flat(cur[d1])
    N = 15 * 12
    # The coinsured term deal is measured gross (no reinsurance held): its
    # own cohorts, on term's basis, in its own block (IP1 §4.1).
    for line, kind, prefix in (("term", "term", "general/term"), ("wl", "wl", "general/whole_life"), ("term_coins", "term", "deal_t/term")):
        recs = rows(source / "inforce" / f"{line}.csv")
        bp = source / "assumptions" / f"{kind}.yaml"
        base = life_flows(kind, recs, model, root, bp, N, 1.0)
        st = {s: life_flows(kind, recs, model, root, bp, N, 1 + x) for s, x in SHOCKS.items()}
        hand = assign_groups(recs, base, D, "2026-01-01", prefix, "ifrs_co", 12)
        eng = groups_of(f1, {line})
        if hand != eng:
            raise ValueError(f"mixed {line} cohorts: differ on {[(i, hand[i], eng.get(i)) for i in hand if hand[i] != eng.get(i)]}")
        units = sorted(set(hand.values()))
        state = {}
        for u in units:
            ids = [i for i in hand if hand[i] == u]
            g = group_flows(ids, base)
            v = pv(g, D)
            ra = ra_of(v, {s: pv(group_flows(ids, st[s]), D) for s in SHOCKS})
            for part in ("premiums", "claims", "expenses", "acquisition", "fcf_pv", "cu_future"):
                gate(v[part], scalar(f1, f"ifrs17/fcf_current/unit={u}/{part}"), f"mixed {d1} {u} {part} (current)")
                gate(v[part], scalar(f1, f"ifrs17/fcf_locked/unit={u}/{part}"), f"mixed {d1} {u} {part} (locked)")
            gate(ra, scalar(f1, f"ifrs17/ra/unit={u}"), f"mixed {d1} {u} risk adjustment")
            p0 = sum(record_paid(r) for r in recs if r["id"] in ids and r["issue_date"] >= "2026-01-01")
            x = v["fcf_pv"] + ra - p0
            lc = 0.0 if fresh(recs, ids, "2026-01-01") else max(0.0, x)
            gate(max(0.0, -x), scalar(f1, f"ifrs17/csm/unit={u}"), f"mixed {d1} {u} CSM at initial recognition")
            gate(lc, scalar(f1, f"ifrs17/csm/unit={u}/loss_component"), f"mixed {d1} {u} loss at initial recognition")
            # No actuals file at the first close: no acquisition cash before it.
            state[u] = dict(ids=ids, flows=g, ra=ra, csm=max(0.0, -x), lc=lc, acq=v["acquisition"],
                            ce_locked=v["claims"] + v["expenses"])
        project = lambda d, mult, counts=None, kind=kind, recs=recs, bp=bp: life_flows(kind, recs, model, root, bp, N, mult, d, None, counts)
        changed = lambda mult, kind=kind, recs=recs, bp=bp: life_flows(kind, recs, model, root, bp, N, mult, d2, LAPSE[kind])
        later(gate, "mixed", state, units, recs, base, cur, [d1, d2], [f1, f2], project, line, (d2, changed))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, AssertionError, KeyError, OSError, TypeError, subprocess.CalledProcessError) as e:
        print(f"FAIL: {e}")
        sys.exit(1)
