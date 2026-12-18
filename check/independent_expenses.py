"""Independent check of the expense and commission items (every base, the period, inflation,
heaped, charged back, the scale).

Written from the specification alone, not from the engine's code. Runs the engine on two
fixture lines and their sales plans (testdata/, every value made up):

- ec_fia: an FIA (ec_expenses_fia.yaml over fia_flex.yaml; modelpoints_ec_fia.csv, flexible premium
  records, one in policy year 1 at the start) with items on every base an FIA takes: per policy,
  premium, premiums paid to date, account value, indexed account value and fixed account value; and
  its sales plan ec_fia_nb (nb_ec_fia.yaml), whose issues are charged the acquisition items.
- ec_ul: a UL with a target premium (ec_expenses_ul.yaml over liability_assumptions_ul.yaml;
  modelpoints_ec_ul.csv, two records in policy year 1 at the start) with items on every base a UL
  takes: per policy, per 1,000 of face, premium, premium up to and in excess of target, premiums paid
  to date and account value; and its sales plan ec_ul_nb (nb_ec_ul.yaml).

Both use a period (from and to policy year, a rate by policy year starting at From), inflation on
items that are not per policy (commissions too), heaped yes and no, an item not charged back with
chargebacks on (base upfront on the FIA, all on the UL) and expenses.scale other than 1.

From each policy's monthly detail it takes only what the items do not set: the policy year, the
policies in force at the start, deaths, lapses, premium due, premiums, face, the account value at the
start and each strategy's account value at the end of the month (the start of the next; month 1's is
the record's strategy values). It rebuilds, month by month, from the basis files:

- every item's column (P7's name: expense_<name>, commission_<name>), by the overview's formulas:
  per policy N x rate / 12 (N the policies in force; an acquisition item at issue N x rate), per
  1,000 of face N x face / 1,000 x rate / 12 (acquisition: at issue), premium P x rate, premium up to
  and in excess of target (each payer's premium due split at the target less the premiums already
  due in the policy year, the month's premiums in that proportion), premiums paid to date N x PTD x
  rate / 12 (PTD per policy at the start of the month: the premiums due since issue at the valuation
  date, then each month's premiums over the policies in force), account value AV x rate / 12, indexed
  and fixed account value (the strategies by method: fixed is fixed, every other method indexed) x
  rate / 12; an acquisition item on any other base in policy year 1 (P5); a maintenance or commission
  item from its From to its To policy year, rate_by_policy_year indexed from From with the last
  repeating; inflation (1 + i)^((t - 1) / 12) in projection month t; every expense item times
  expenses.scale (not premium tax, not commissions);
- the totals: acquisition_expenses, maintenance_expenses (maintenance items not on premium),
  premium_expenses (maintenance items on premium, premium up to and in excess of target),
  premium_tax (premiums x rate, not scaled), expenses (their sum), commissions_upfront (heaped: an
  item's amounts in policy year 1 when heaped is blank, every amount when yes, none when no),
  commissions_trail (the rest), commissions;
- the chargebacks: the base per policy (commission_base_per_policy) and commission_chargebacks, as
  check/independent_chargebacks.py rebuilds them, counting only the items charged back (P3) and, on
  base upfront, only their heaped amounts; the base at the start rebuilt from the items on premium
  and the target splits only (as built);
- each line's aggregate_cashflows.csv (group ALL): every item column and the totals as the sum of
  the policies';
- IFRS 17's policy year 1 commissions (P9: the heaped commissions, in whatever policy year paid,
  less the chargebacks made while the policies are in policy year 1): the UL line's IFRS 17 close
  (period new and run on a scratch copy) gives each cohort's monthly acquisition cash flows for its
  first 12 months; each must be the cohort's acquisition expenses plus its policy year 1
  commissions. (The FIA line is not closed: a valuation names its own index scenarios, never the
  projection's, and P9 is exercised on the UL line.)

Tolerance: 1e-9 relative (to 1) beyond the outputs' rounding (10 decimals in the detail, 6 in the
aggregates). Usage, from the repo root: python3 check/independent_expenses.py . [MODEL]
--perturb NAME=FACTOR multiplies the expected rate of the item NAME (a column name) by FACTOR in the
recomputation only: the check must then FAIL."""
import csv
import datetime as dt
import os
import shutil
import subprocess
import sys
from pathlib import Path

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.paid import paid_months  # noqa: E402
from _lib.scratch import mkdtemp  # noqa: E402

VAL = dt.date(2026, 1, 31)
PERTURB = {}
argv = list(sys.argv)
if "--perturb" in argv:
    i = argv.index("--perturb")
    k, v = argv[i + 1].split("=")
    PERTURB[k] = float(v)
    del argv[i:i + 2]
root, MODEL = model_paths(argv)
td = MODEL

E = 5e-11   # the detail files' rounding (10 decimals)
E6 = 5e-7   # the aggregate files' rounding (6 decimals)
TOL = 1e-9
TINY = 1e-4  # policies in force below which the chargeback base per policy is not rebuilt


def rows(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


# --- the basis: a file and the files it extends, maps merged, lists replaced --------------------
def merge(base, over):
    out = dict(base)
    for k, v in over.items():
        out[k] = merge(out[k], v) if isinstance(v, dict) and isinstance(out.get(k), dict) else v
    return out


def load_basis(path):
    path = Path(path)
    data = yaml.safe_load(path.read_text()) or {}
    ext = data.pop("extends", None)
    if ext:
        data = merge(load_basis(path.parent / ext), data)
    return data


def column(prefix, name):
    """P7: the name lowercased, each run of characters other than letters and digits one _, trimmed."""
    out, run = [], False
    for ch in name.lower():
        if ch.isalnum() and ch.isascii():
            out.append(ch)
            run = False
        elif not run:
            out.append("_")
            run = True
    return prefix + "".join(out).strip("_")


def flag(v):
    """heaped / charged_back: blank None, yes True, no False (YAML reads yes and no as booleans)."""
    if v is None or v == "":
        return None
    if isinstance(v, bool):
        return v
    return {"yes": True, "no": False}[str(v).lower()]


class Item:
    def __init__(self, it, kind, place):
        self.kind = kind  # "expense" or "commission"
        self.name = it.get("name") or f"{kind.capitalize()} {place}"
        self.col = column(f"{kind}_", self.name)
        self.on = it.get("charged_on") or ("per_policy" if kind == "expense" else "premium")
        self.acq = kind == "expense" and (it.get("counts_as") or "maintenance") == "acquisition"
        self.frm = int(it.get("from_policy_year") or 1)
        self.to = it.get("to_policy_year")
        self.by_year = it.get("rate_by_policy_year")
        self.rate = float(it.get("rate") or 0)
        self.infl = float(it.get("inflation") or 0)
        self.heaped = flag(it.get("heaped"))
        cb = flag(it.get("charged_back"))
        self.charged_back = True if cb is None else cb
        f = PERTURB.get(self.col)
        if f is not None:
            self.rate *= f
            self.by_year = [x * f for x in self.by_year] if self.by_year else self.by_year

    def rate_in(self, py):
        """The item's rate in policy year py, 0 outside its period (acquisition: no period, P5)."""
        if not self.acq and (py < self.frm or (self.to is not None and py > int(self.to))):
            return 0.0
        if self.by_year is not None:
            v = self.by_year
            return float(v[min(py - self.frm, len(v) - 1)]) if v else 0.0
        return self.rate

    def index(self, t):
        """The inflation index in projection month t (from 1): compounded monthly from the start."""
        return (1 + self.infl) ** ((t - 1) / 12)


def until_end(v, py):
    return float(v[py - 1]) if 1 <= py <= len(v) else 0.0


def payments_per_year(mode):
    return {"single": 0, "annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}[mode]


def due(rec, m):
    """Whether a premium is due in policy month m (0 = the issue month)."""
    mode = rec["premium_mode"]
    if mode == "single":
        return m == 0
    if m >= int(rec["pay_years"]) * 12:
        return False
    return m % (12 // payments_per_year(mode)) == 0


where = ""


# --- the fixture run ----------------------------------------------------------------------------
LINES = {
    "ec_fia": dict(product="fia", inforce="modelpoints_ec_fia.csv", layout="actuarigo_fia.yaml",
                   basis="ec_expenses_fia.yaml", nb="nb_ec_fia.yaml", cells="nb_cells_ec_fia.csv"),
    "ec_ul": dict(product="ul", inforce="modelpoints_ec_ul.csv", layout="actuarigo_ul.yaml",
                  basis="ec_expenses_ul.yaml", nb="nb_ec_ul.yaml", cells="nb_cells_ec_ul.csv"),
}
tmp = mkdtemp(prefix="ec3_expenses_")
with open(f"{tmp}/projection.yaml", "w") as f:
    f.write("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"
            f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, index: {td}/index_scenarios.yaml, run: 1}}\n"
            "lines_of_business:\n")
    for name, l in LINES.items():
        f.write(f"  - {{name: {name}, product: {l['product']}, inforce: {td}/{l['inforce']}, inforce_layout: {td}/inforce/{l['layout']}, "
                f"assumptions: {td}/{l['basis']}, reserve_method: account_value, new_business: {td}/{l['nb']}}}\n")
out = f"{tmp}/out"
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-financials", "none",
                                  "-seriatim", "-detail", "all", "-out", out]), cwd=root, check=True, stdout=subprocess.DEVNULL)

worst = {}


def check(what, got, want, rounding=0.0):
    d = max(abs(got - want) - rounding, 0.0) / max(1.0, abs(want))
    worst[what] = max(worst.get(what, 0.0), d)
    if not d <= TOL:
        print(f"FAIL {what} ({where}): {got} vs {want} (relative difference {d:.2e}, tolerance {TOL:g})")
        sys.exit(1)


PREMIUM_BASES = ("premium", "premium_up_to_target", "premium_excess_of_target")
AT_ISSUE = ("per_policy", "per_1000_face")


def project(rec, d, items, basis, strategies, scale, tax, cb_rates, nb):
    """One policy's expected item columns, totals, chargebacks and policy year 1 commissions, by month."""
    fixed = {s["name"] for s in strategies if s.get("method") == "fixed"}
    target = float(rec.get("target_premium") or 0)
    modal = float(rec.get("modal_premium") or 0)
    names = rec.get("strategies", "").split("|") if rec.get("strategies") else []
    persistency = [1.0]
    for rule in (basis.get("universal_life") or {}).get("premium_persistency_by_policy_year") or []:
        if rule.get("plan") in (None, rec.get("plan_code")):
            persistency = rule["value"]
            break
    base = cb_rates["base"]
    # The history at the valuation date: the premiums due since issue (premiums paid to date per
    # policy), the premiums due in the current policy year (the target split) and the commission
    # paid before (the chargebacks' starting base, from the items on premium and the target splits).
    ptd, in_year, year, b = 0.0, 0.0, 0, 0.0
    if not nb:
        for m in range(paid_months(dt.date.fromisoformat(rec["issue_date"]), VAL)):
            py = m // 12 + 1
            if py != year:
                year, in_year = py, 0.0
            if not due(rec, m):
                continue
            within = min(modal, max(target - in_year, 0.0))
            in_year += modal
            share = persistency[min(py, len(persistency)) - 1]
            ptd += share * modal  # the premium module's premiums: those due times their persistency
            for it in items:
                if it.kind != "commission" or not it.charged_back or it.on not in PREMIUM_BASES:
                    continue
                heaped = it.heaped if it.heaped is not None else py == 1
                if base == "upfront" and not heaped:
                    continue
                amount = {"premium": modal, "premium_up_to_target": within, "premium_excess_of_target": modal - within}[it.on]
                b += share * amount * it.rate_in(py)
    sv = [float(x) for x in rec["strategy_values"].split("|")] if rec.get("strategy_values") else [0.0] * len(names)
    count = float(rec.get("policy_count") or 0)
    av_s = {s: v * count for s, v in zip(names, sv)}  # the cell's, as the detail's columns
    issued = False
    eb = 0.0
    out = []
    global where
    for t, r in enumerate(d, start=1):
        where = f"{rec['id']} month {t}"
        py, n = int(r["policy_year"]), float(r["inforce_bom"])
        prem = float(r["premiums"])
        if py == 0:  # a sales plan's issue before its issue month
            out.append(None)
            continue
        if py != year:
            year, in_year = py, 0.0
        at_issue = nb and not issued
        issued = True
        face = float(r["face"])
        av = float(r["account_value_bom"])
        idx_av = sum(v for s, v in av_s.items() if s not in fixed)
        fix_av = sum(v for s, v in av_s.items() if s in fixed)
        if names:
            check("strategies' account value at the start", idx_av + fix_av, av, 2 * E * len(names))
        # The target split of the month's premiums: each payer's premium due split at the target
        # less the premiums already due in the policy year, the premiums in that proportion.
        within_p = 0.0
        if r["premium_due"] == "Y" and modal > 0:
            within = min(modal, max(target - in_year, 0.0))
            in_year += modal
            within_p = prem * within / modal
        bases = {"per_policy": n / 12, "per_1000_face": n * face / 1000 / 12, "premium": prem,
                 "premium_up_to_target": within_p, "premium_excess_of_target": prem - within_p,
                 "premiums_paid_to_date": n * ptd / 12, "account_value": av / 12,
                 "indexed_account_value": idx_av / 12, "fixed_account_value": fix_av / 12}
        m = dict(acquisition_expenses=0.0, maintenance_expenses=0.0, premium_expenses=0.0,
                 commissions_upfront=0.0, commissions_trail=0.0)
        cols = {}
        added = 0.0  # this month's commission that joins the chargebacks' base
        heaped_all = 0.0
        for it in items:
            if it.acq:
                if it.on in AT_ISSUE:
                    amt = (n if it.on == "per_policy" else n * face / 1000) * it.rate if at_issue else 0.0
                else:
                    amt = bases[it.on] * it.rate if py == 1 else 0.0
            else:
                amt = bases[it.on] * it.rate_in(py)
            amt *= it.index(t)
            if it.kind == "expense":
                amt *= scale
                key = "acquisition_expenses" if it.acq else ("premium_expenses" if it.on in PREMIUM_BASES else "maintenance_expenses")
                m[key] += amt
            else:
                heaped = it.heaped if it.heaped is not None else py == 1
                m["commissions_upfront" if heaped else "commissions_trail"] += amt
                if heaped:
                    heaped_all += amt
                if it.charged_back and (heaped or base == "all"):
                    added += amt
            cols[it.col] = amt
        m["premium_tax"] = prem * tax
        m["expenses"] = m["acquisition_expenses"] + m["maintenance_expenses"] + m["premium_expenses"] + m["premium_tax"]
        m["commissions"] = m["commissions_upfront"] + m["commissions_trail"]
        # The chargebacks: the base per policy after this month's commission, times the exits' rates.
        # eb bounds b's error from the detail's rounding (the policies in force, the inputs of the
        # month's commission), as check/independent_chargebacks.py bounds it.
        if n >= TINY:
            b += added / n
            eb += (E * (len(items) + 2) + added * E / n) / n
            b_used = b
        else:
            b = b_used = float(r["commission_base_per_policy"])
            eb = E
        rd, rl = until_end(cb_rates["death"], py), until_end(cb_rates["lapse"], py)
        m["commission_base_per_policy"] = b_used
        exits = float(r["deaths"]) * rd + float(r["lapses"]) * rl
        m["commission_chargebacks"] = exits * b_used
        m["_b_round"] = eb + E
        m["_cb_round"] = exits * eb + b_used * E * (rd + rl) + E
        m["commissions_net"] = m["commissions"] - m["commission_chargebacks"]
        m["year1"] = heaped_all - (m["commission_chargebacks"] if py == 1 else 0.0)
        m.update(cols)
        out.append(m)
        # Carried to the next month: premiums paid to date per policy, the strategies' values.
        if n > 0:
            ptd += prem / n
        for s in names:
            av_s[s] = float(r[f"av_{s}"])
    return out


TOTALS = ("acquisition_expenses", "maintenance_expenses", "premium_expenses", "premium_tax", "expenses",
          "commissions_upfront", "commissions_trail", "commissions", "commission_chargebacks")
AGG_TOTALS = ("acquisition_expenses", "premium_tax", "expenses", "commissions", "commission_chargebacks", "commissions_net")
results = {}  # line -> {policy id: expected by month}
exercised = {}  # line -> the item columns and totals non-zero in some month (its sales plan's too)
for name, l in LINES.items():
    basis = load_basis(f"{td}/{l['basis']}")
    items = [Item(it, "expense", i + 1) for i, it in enumerate(basis["expenses"]["items"])]
    items += [Item(it, "commission", i + 1) for i, it in enumerate(basis["commissions"]["items"])]
    strategies = (basis.get("fixed_indexed_annuity") or basis.get("indexed_universal_life") or {}).get("strategies") or []
    scale = float(basis["expenses"].get("scale", 1))
    tax = float(basis["expenses"].get("premium_tax") or 0)
    cbb = basis["commissions"]["chargebacks"]
    cb_rates = dict(base=cbb.get("base", "upfront"), death=cbb.get("death_by_policy_year") or [], lapse=cbb.get("lapse_by_policy_year") or [])
    bases_used = sorted({it.on for it in items})
    for line, nb in ((name, False), (f"{name}_nb", True)):
        if nb:
            cells = rows(f"{td}/{l['cells']}")
        recs = {r["id"]: r for r in rows(f"{td}/{l['inforce']}")} if not nb else {}
        if nb:
            for f in sorted(os.listdir(f"{out}/{line}")):
                if f.endswith("_cashflows.csv") and f[0].isdigit():
                    pid = f[: -len("_cashflows.csv")]
                    recs[pid] = dict(cells[int(pid.split("_")[0]) - 1], id=pid)
        expected = {}
        agg = None
        months_checked = 0
        for pid, rec in recs.items():
            d = rows(f"{out}/{line}/{pid}_cashflows.csv")
            exp = project(rec, d, items, basis, strategies, scale, tax, cb_rates, nb)
            for t, (r, m) in enumerate(zip(d, exp), start=1):
                where = f"{line} {pid} month {t}"
                if m is None:
                    for it in items:
                        check(it.col, float(r[it.col]), 0.0, E)
                    continue
                months_checked += 1
                ex = exercised.setdefault(name, set())
                ex.update(k for k, v in m.items() if v and not k.startswith("_"))
                if m["year1"] and int(r["policy_year"]) == 1 and m["commission_chargebacks"]:
                    ex.add("policy year 1 chargebacks")
                for it in items:
                    check(it.col, float(r[it.col]), m[it.col], E)
                for c in TOTALS:
                    check(c, float(r[c]), m[c], m["_cb_round"] if c == "commission_chargebacks" else E * (len(items) + 1))
                check("commission_base_per_policy", float(r["commission_base_per_policy"]), m["commission_base_per_policy"], m["_b_round"])
            if agg is None:
                agg = [dict() for _ in d]
            for t, m in enumerate(exp):
                if m is not None:
                    for k, v in m.items():
                        agg[t][k] = agg[t].get(k, 0.0) + v  # the rounding bounds too
            expected[pid] = exp
        for t, r in enumerate(x for x in rows(f"{out}/{line}/aggregate_cashflows.csv") if x["group"] == "ALL"):
            where = f"{line} aggregate month {t + 1}"
            for c in [it.col for it in items] + list(AGG_TOTALS):
                rnd = agg[t].get("_cb_round", 0.0) if c in ("commission_chargebacks", "commissions_net") else 0.0
                check(f"aggregate {c}", float(r[c]), agg[t].get(c, 0.0), E6 + len(recs) * E * 20 + rnd)
        results[line] = expected
        if nb:
            missing = [c for c in [it.col for it in items] + list(TOTALS) + ["policy year 1 chargebacks"] if c not in exercised[name]]
            if missing:
                print(f"FAIL {name}: not exercised (0 in every month of the line and its sales plan): {', '.join(missing)}")
                sys.exit(1)
        print(f"{line:10s} {len(recs):3d} policies, {months_checked} policy months, {len(items)} items on {', '.join(bases_used)}")

# --- IFRS 17: the UL line's close, each cohort's acquisition cash flows in its first 12 months ---
temp = Path(tmp) / "ifrs"
tdc = temp / "testdata"
model = tdc / "ec_ifrs"
(model / "valuations").mkdir(parents=True)
os.symlink(Path(root) / "tables", temp / "tables")
for f in ("interest_scenarios_3.yaml", "interest_scenarios_3.csv", "ec_expenses_ul.yaml", "liability_assumptions_ul.yaml",
          "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "modelpoints_ec_ul.csv", "inforce/actuarigo_ul.yaml",
          "reporting/ifrs17/market/2026-01-31.yaml"):
    (tdc / f).parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(Path(td) / f, tdc / f)
(model / "projection.yaml").write_text(
    "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"
    "scenarios: {interest: ../interest_scenarios_3.yaml, run: 1}\n"
    "valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n"
    "lines_of_business:\n  - {name: ec_ul, product: ul, inforce: ../modelpoints_ec_ul.csv, inforce_layout: ../inforce/actuarigo_ul.yaml, "
    "assumptions: ../ec_expenses_ul.yaml}\n")
(model / "entities.yaml").write_text("format_version: 1\nentities:\n  - {name: ec_co, year_end: 12-31}\n")
(model / "blocks.yaml").write_text("format_version: 1\nblocks:\n  - {name: ec, entity: ec_co, fungibility: pooled, lines: [ec_ul]}\n")
(model / "valuations/ifrs17.yaml").write_text(
    "format_version: 1\nbasis: ifrs17\nhorizon_years: 50\ncloses: closes\nsettings:\n  current_curve: ifrs_rf\n"
    "at_close:\n  2026-01-31: {market: ../../reporting/ifrs17/market/2026-01-31.yaml}\nifrs17:\n  lines:\n    ec_ul: {}\n")
for verb, extra in (("new", ["-nonforfeiture", "none", "-financials", "none"]), ("run", [])):
    res = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "period", verb, "-model", str(model / "projection.yaml"),
                                            "-date", "2026-01-31"] + extra), cwd=root, capture_output=True, text=True)
    if res.returncode:
        raise ValueError(f"period {verb} failed ({res.returncode}): {res.stderr[-1500:]} {res.stdout[-800:]}")
close = next((model / "valuations/closes").iterdir())
cohorts = {}
for r in rows(close / "groups.csv"):
    cohorts.setdefault(r["unit"], []).append(r["id"])
if not cohorts:
    print("FAIL IFRS 17: the close formed no cohort of the UL line")
    sys.exit(1)
year1_months = 0
for unit, ids in sorted(cohorts.items()):
    node = close / "results" / ("ifrs17__fcf_current__unit-" + unit.replace("/", "__") + "__acquisition.scalars.yaml")
    path = (yaml.safe_load(node.read_text()) or {}).get("monthly_path") or []
    if len(path) < 13:
        print(f"FAIL IFRS 17 {unit}: no monthly acquisition path")
        sys.exit(1)
    for t in range(1, 13):
        where = f"IFRS 17 {unit} month {t}"
        want = sum(results["ec_ul"][i][t - 1]["acquisition_expenses"] + results["ec_ul"][i][t - 1]["year1"] for i in ids)
        year1_months += any(results["ec_ul"][i][t - 1]["year1"] != 0 for i in ids)
        check("IFRS 17 acquisition (acquisition expenses + policy year 1 commissions)", path[t], want, E * 20 * len(ids))
if year1_months == 0:
    print("FAIL IFRS 17: no cohort month carries policy year 1 commissions: P9 is not exercised")
    sys.exit(1)
print(f"IFRS 17: {len(cohorts)} UL cohorts, {year1_months} cohort months with policy year 1 commissions")

for k, v in worst.items():
    print(f"  {k:72s} {v:.2e}  ok")
print("all agree")
