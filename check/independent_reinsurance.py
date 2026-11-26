"""Independent check of reinsurance (projection/reinsurance.go).

Runs the Go engine on the reinsured test lines of the model folder's projection.yaml
(preneed_re: coinsurance of one plan with allowances and YRT in excess of a
retention with recapture; fda_re: modco with a modco rate read from the
interest rate scenarios), once on each line's own scenario and once on every
scenario, with monthly detail for every policy. Then, with no code shared
with the engine, it recomputes every ceded column of every treaty month by
month from each policy's gross cash flows (<id>_cashflows.csv), the treaty
YAML, the policy's attributes (policy_summary.csv) and, for the modco rate,
the interest rate scenario file, and compares:

  - each policy's ceded columns in its monthly detail, and its ceded shares
    in policy_summary.csv;
  - the sums by group (plan code) and for ALL with reinsurance_cashflows.csv.

The method, per policy per month, with s the treaty's share (quota share by
the varies-by rules; for a treaty with a layer, from excess_of_retention L (0
without one) to layer_limit U (none without one), q x max(0, min(face, U) - L)
/ face, q the quota share of the layer or 1 without one; 0 after the
recapture year):
  coinsurance, modco  ceded premiums, death benefits, surrenders, partial
                      withdrawals, maturities, annuity payments, annuitization
                      benefits (the gross annuitization_av), living rider
                      claims (rider_claims, on a line with riders) = s x gross;
                      allowances = rate(policy year) x ceded premiums;
                      ceded reserve = s x gross reserve (BOM: the month before,
                      or the opening reserve); on a line whose reserve method is
                      pv_cash_flows (SPEC_G2b, with or without policy loans), s x
                      the PV, at the line's discount_rate and the cash flow timing,
                      of the gross benefits less the premiums net of the allowance
                      from then on: the reinsurer pays none of the cedant's expenses,
                      and no loan is shared with it
  modco               adjustment = EOM - BOM - BOM x ((1 + rate)^(1/12) - 1),
                      rate = scalar x scenario rate(tenor, month) + spread
  yrt                 ceded NAR per policy = s x max(0, death benefit - offset),
                      the death benefit at the start of the month, rebuilt from the
                      in-force record and the product's death benefit rule (face pattern,
                      limited death benefit, grading, return of premium with interest:
                      death_benefit_bom) and compared with the engine's
                      death_benefit_per_policy_bom on its own line, offset 0, the cash value (the month before's month-end
                      value, the valuation date's in month 1), the account
                      value, or the reserve floored at 0, per policy at the
                      start of the month; ceded death benefits =
                      deaths x ceded NAR; NAR = in force x ceded NAR; YRT
                      premium = in force x (ceded NAR x rate / 1000 + fee) / 12
                      while the ceded NAR > 0, the per-policy fee only in a month
                      the treaty cedes the policy (the amount its share applies
                      to, retained x NAR or the layer's, above 1e-9 x max(1, NAR)),
                      rate = the select & ultimate table x scalar

Settlements: on a recapture (after the policy year, or from the month containing
recapture_date), in the last ceded month, coinsurance's recapture payment = the ceded
reserve EOM less the fee (and the ceded reserve EOM is then 0); modco and YRT pay -fee. A
recapture in projection month 0 settles at the start of month 0: coinsurance pays the ceded
reserve at the valuation date less the fee, modco -fee; that ceded reserve is the treaty's
ceded_reserve_bom in month 0 (its opening reserve credit, which the settlement replaces);
YRT pays nothing (no projected month ceded the policy).
Coinsurance and modco settle a policy with a share in that month; YRT charges its fee on a
policy it ceded in any projected month up to then (its NAR may have run off since), none
on one it never ceded.
With effective, the share is 0 before the month containing the date (month 0 for the
valuation date); in that month coinsurance's initial premium = s x reserve BOM (and the
ceded reserve BOM is 0), and the ceding commission = per policy x the contracts in force + pct x
s x reserve BOM. The per-policy amounts (commission, recapture fee) count the contracts in force on
every status (inforce_bom with the reduced paid-up, extended term, certain-only, refund and
accelerated CI residual contracts). YRT: nar_basis death_benefit_less_reserve deducts the reserve
BOM per policy (with the loan balance at the start of the month added back on a loan line whose
reserve values the loans);
applies_to_retained multiplies the NAR by 1 - the coinsurance and modco shares;
retention_basis constant cedes q x max(0, min(NAR, U) - L), the fee charged while it cedes; with no
retention_basis a YRT treaty with a layer edge (L or U) is constant when it applies_to_retained beside coinsurance
or modco, or on a policy whose death benefit can differ from its face (a UL, IUL or ISWL line, a
face that grows (face_growth), a graded benefit, a return of premium paid on death: rop_paid_on
when the summary gives it, else expiry on term and death on the other products), else
proportional. YRT cedes no living rider claims.
A YRT issue age outside its table is an error; YRT cedes no annuitization benefits. The engine's
treaties are also run as variants with every one of these keys (the shipped treaties have none),
fda_re's basis annuitizing at 1% a year so that its modco cedes annuitization benefits, and
aggregate_cashflows.csv's
reserve_net_of_all_reinsurance, reserve_net_of_coinsurance and modco_reserve_held are checked against the ceded reserves, and its
net_cash_flow_after_reinsurance against its own columns (the settlements among them).

A loan run (SPEC_40c) projects wl_loans_re_pv: whole life with policy loans (wl_loans.yaml) on the
run's pv_cash_flows reserve, which values the loans, under a treaty file of the check's own: 40%
coinsurance with allowances, 20% modco at 4.5%, and 30% YRT of the death benefit less the reserve.

A last run puts both lines over 10 years with lapse_at_horizon: true (beside the same without it):
the last month's gross surrenders rise by the cash value (preneed) or account value (fda) in force
at its end, coinsurance and modco cede their share of it as of any surrender, YRT nothing, the
reserves and ceded reserves end at 0 and nothing is recaptured at the horizon.

A rop run (round-1 audit trad-01, fixed by SPEC_F1d) puts term records with a return of premium on
death at rop_interest 3% under YRT: the death benefit at the start of the month is rebuilt with the
return of premium's interest to that month. A recapture run (reins-01, fixed by SPEC_F2d) recaptures preneed_re's
coinsurance and fda_re's modco on a date in projection month 0: both settle in month 0 against the
ceded reserve at the valuation date.

A layers run (SPEC_45a) projects the model folder's projection_layers.yaml: level term policies of 800,000,
2,000,000 and 15,000,000 under an excess pool (three YRT shares of the NAR above 1,000,000), a quota
share with a retention cap (YRT shares below and above a layer limit of 10,000,000), 50% coinsurance
with an excess pool on the retained NAR, and a coinsurance band (all of the first 500,000). Each is
recomputed as above, and month 1 is compared with the spec's closed-form ceded amounts.

A deal run (SPEC_45b) has both lines name one deal file (deal:) of a funds withheld (modco)
treaty: preneed_re as a list with its own treaties after it, fda_re alone with its own allowance
on the link (allowance_overrides). Each line's ceded flows are recomputed from its treaties
joined in list order, and reinsurance_deals.csv from the lines' reinsurance_cashflows.csv: each
value the sum of the lines' ALL rows for the deal's treaty, with no row for a line's own treaties.

Usage, from the repo root: python3 check/independent_reinsurance.py . [model folder]"""
import csv, datetime as dt, os, subprocess, sys, tempfile
from collections import defaultdict

try:
    import yaml
except ImportError:
    sys.exit("this check needs PyYAML (pip install pyyaml)")

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import decrement_rows
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.paid import duration_months, face_at_start  # noqa: E402
root, MODEL = model_paths()
cfg = MODEL
LINES = ["preneed_re", "fda_re"]
COLS = ["ceded_premiums", "allowances", "ceded_death_benefits", "ceded_surrenders", "ceded_partial_withdrawals", "ceded_maturities",
        "ceded_annuity_payments", "ceded_annuitizations", "ceded_nar_bom", "yrt_premiums", "ceded_reserve_bom", "ceded_reserve_eom", "modco_adjustment"]
# Written only on a line with riders (after ceded_annuitizations).
RIDER_COLS = ["ceded_rider_claims"]
# The products whose death benefit varies whatever the record (projection/products.go,
# variableDeathBenefit).
VARIABLE_DEATH_BENEFIT = {"ul", "iul", "iswl"}
# A YRT treaty cedes a policy in a month when the amount its share applies to is above this
# much of the NAR (at least 1): rounding below it is no cession.
NAR_TOL = 1e-9
# How often the YRT fee rules mattered: months of a proportional treaty with a share but no
# cession (no per-policy fee), and recapture fees on a policy whose share had run off by the
# last ceded month.
FEE_RULES = {"fee_withheld": 0, "recapture_fee_after_runoff": 0}
# Written only for a treaty that can settle a recapture, or has an effective date.
SETTLEMENT_COLS = ["recapture_payment", "initial_premium", "ceding_commission"]


def rows(path):
    with open(path) as f:
        return list(csv.DictReader(f))


def rel(base, p):
    return p if os.path.isabs(p) else os.path.join(os.path.dirname(base), p)


def run(out, *args, projection=f"{cfg}/projection.yaml"):
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", projection, "-reserves", f"{cfg}/reserves/reserves.yaml",
                        "-nonforfeiture", f"{cfg}/nonforfeiture/preneed_us_snfl.yaml", "-financials", "none", "-detail", "all",
                        "-workers", "1", "-out", out, *args]), cwd=root, capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit("engine run failed:\n" + p.stdout + p.stderr)


# --- inputs ---------------------------------------------------------------

def matches(rule, pol):
    """A varies-by rule against a policy's attributes."""
    def one_or_many(v):
        return [str(x).strip() for x in (v if isinstance(v, list) else [v])]
    if "sex" in rule and str(rule["sex"]).upper()[0] != pol["sex"]:
        return False
    if "issue_age" in rule and not (rule["issue_age"][0] <= pol["issue_age"] <= rule["issue_age"][1]):
        return False
    for key, field in (("plan", "plan_code"), ("cohort", "cohort")):
        if key in rule and pol[field] not in one_or_many(rule[key]):
            return False
    if "uw_class" in rule and pol["uw_class"] not in [c.lower().replace(" ", "_").replace("-", "_") for c in one_or_many(rule["uw_class"])]:
        return False
    if "smoker" in rule and pol["smoker"] != str(rule["smoker"]).lower():
        return False
    return True


def vary(v, pol):
    if isinstance(v, list) and v and isinstance(v[0], dict):
        for r in v:
            if matches(r, pol):
                return r["value"]
        raise ValueError(f"no rule matches {pol}")
    return v


def by_policy_year(rates, py):
    return rates[min(py, len(rates)) - 1] if rates else 0.0


class Table:
    """A select & ultimate table, as the mortality tables are laid out, or a sex-distinct
    one (age,male,female) by attained age. An issue age outside it is an error, not a
    clamp; attained ages past its end take its last rate."""

    def __init__(self, path):
        rs = decrement_rows(path, sex_columns=True)
        self.path = path
        self.min_age = int(rs[1][0])
        h = [x.strip().lower() for x in rs[0]]
        self.by_sex = len(h) == 3 and h[1] in ("male", "m") and h[2] in ("female", "f")
        self.select = 0 if self.by_sex else len(rs[0]) - 2
        self.sel = [[float(x) for x in r[1:1 + self.select]] for r in rs[1:]]
        self.ult = {"M": [float(r[1]) for r in rs[1:]], "F": [float(r[2]) for r in rs[1:]]} if self.by_sex else [float(r[-1]) for r in rs[1:]]

    def rate(self, sex, issue_age, py):
        ult = self.ult[sex] if self.by_sex else self.ult
        if self.select and not (0 <= issue_age - self.min_age < len(self.sel)):
            raise ValueError(f"{self.path}: issue age {issue_age} is outside the table")
        if py <= self.select:
            return self.sel[issue_age - self.min_age][py - 1]
        if not self.select and not 0 <= issue_age - self.min_age < len(ult):
            raise ValueError(f"{self.path}: issue age {issue_age} is outside the table")
        # Attained ages past the table take its last rate.
        return ult[min(issue_age + py - 1 - self.min_age - self.select, len(ult) - 1)]


def scenario_rates(layout_path, tenor):
    """Annual rates by scenario number and projection month for one tenor."""
    lay = yaml.safe_load(open(layout_path))
    col = next(t["column"] for t in lay["tenors"] if t["tenor"] == tenor)
    data = rows(rel(layout_path, lay["file"]["path"]))
    out = defaultdict(dict)
    for r in data:
        out[int(r[lay["scenario"]["column"]])][int(r[lay["time"]["column"]])] = float(r[col])
    def rate(sc, t):
        known = out[sc]
        return known[max(k for k in known if k <= t)]
    return rate


proj = yaml.safe_load(open(f"{cfg}/projection.yaml"))
lines = {l["name"]: l for l in proj["lines_of_business"]}
VALUATION_DATE = str(proj["valuation_date"])
VAL_DATE = dt.date.fromisoformat(VALUATION_DATE)
# The treaty file each line reads (a variant run replaces it).
treaty_files = {name: rel(f"{cfg}/projection.yaml", l["reinsurance"]) for name, l in lines.items() if "reinsurance" in l}
# The lines whose reserve values the policy loans: (discount_rate, cash_flow_timing).
LOAN_PV = {}
# The run's reserve file, for the lines that set no reserves of their own.
RUN_RESERVES = f"{cfg}/reserves/reserves.yaml"
# What the lapse at the horizon pays (lapse_at_horizon), by output folder and policy id: in the
# last month's surrenders, but paid at its end, as the pv_cash_flows reserve values it.
HORIZON_PAID = {}


def discount_rate(path):
    """A liability basis' discount_rate, through its extends chain."""
    b = yaml.safe_load(open(path))
    if "discount_rate" in b:
        return float(b["discount_rate"])
    return discount_rate(rel(path, b["extends"]))


def reserve_method(path):
    """A reserve file's method, through its extends chain."""
    b = yaml.safe_load(open(path))
    if "method" in b:
        return b["method"]
    return reserve_method(rel(path, b["extends"]))


def ceded_by_flows(name):
    """(discount_rate, cash_flow_timing) on a line whose reserve method is pv_cash_flows (its own
    reserves:, else the run's), where a coinsurance or modco treaty cedes a share of the PV of the
    flows it cedes (SPEC_G2b); None on any other reserve basis, where it cedes a share of the gross
    reserve."""
    l = lines[name]
    r = l.get("reserves")
    if r == "none":
        return None
    if reserve_method(rel(f"{cfg}/projection.yaml", r) if r else RUN_RESERVES) != "pv_cash_flows":
        return None
    return discount_rate(rel(f"{cfg}/projection.yaml", l["assumptions"])), float(proj.get("cash_flow_timing", 0.5))


def line_inputs(name):
    """A line's treaties: its file's, or (a list of treaty files) each file's in list order,
    with the allowances the line overrides on its link to a file."""
    l = lines[name]
    links = treaty_files[name] if isinstance(treaty_files[name], list) else [treaty_files[name]]
    treaties = []
    for link in links:
        re_path = link["file"] if isinstance(link, dict) else link
        over = link.get("allowance_overrides", {}) if isinstance(link, dict) else {}
        for t in yaml.safe_load(open(re_path))["treaties"]:
            t["_file"] = re_path
            if t["name"] in over:
                t["allowance_pct_of_premium_by_policy_year"] = over[t["name"]]
            treaties.append(t)
    basis_path = rel(f"{cfg}/projection.yaml", l["assumptions"])
    basis = yaml.safe_load(open(basis_path))
    for t in treaties:
        re_path = t["_file"]
        if t.get("applies_to_treaty_field"):
            sys.exit("applies_to_treaty_field is not covered by this check")
        if t["form"] == "yrt":
            t["_table"] = Table(rel(re_path, t["rates"]["table"]))
        if t["form"] == "modco":
            mr = t["modco_rate"]
            if isinstance(mr, dict) and "tenor" in mr:
                block = basis.get("universal_life") or basis["account_value"]
                lay = rel(basis_path, block["interest_scenarios"])
                t["_rate"] = (scenario_rates(lay, mr["tenor"]), mr.get("scalar", 1.0), mr.get("spread", 0.0), block.get("scenario", 1))
            else:
                r = mr["rate"] if isinstance(mr, dict) else mr
                t["_rate"] = (lambda sc, m, r=r: r, 1.0, 0.0, 1)
    return treaties


# --- the death benefit at the start of the month -----------------------------
# Rebuilt from the in-force record and the product's death benefit rule
# (pending note L2), never read from the engine:
# the YRT net amount at risk is measured from it, and it is compared with the engine's
# death_benefit_per_policy_bom on its own line.
#   face at the start of projection month t = face at the start of month 1 (_lib/paid.py) x (1 + face_growth)^(t / 12)
#   limited death benefit (preneed, whole life): in policy month k (1-based) the first period with
#     k at or below its to_month: face x face_share, or with premiums_multiple the greater (pays:
#     lesser, the lesser) of that and the premiums paid before the month x premiums_multiple; the
#     face after the last period
#   return of premium on death (term, endowment), in its ROP years: the base premiums due since
#     issue accumulated monthly at rop_interest to the start of the month, before its premium,
#     sum over due months j < k of premium x (1 + rop_interest)^((k - j) / 12); in place of the
#     face, or the greater of it and face x the grade factor when graded
#   graded: face x the record's graded share for the policy year
#   past the end of cover (coverage_years, coverage_to_age): 0
STEP = {"single": 12, "annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}
TRADITIONAL = {"preneed", "whole_life", "term", "endowment"}


def basis_key(path, key):
    """A key of a liability basis, through its extends chain (None when no file sets it)."""
    b = yaml.safe_load(open(path))
    if key in b:
        return b[key]
    return basis_key(rel(path, b["extends"]), key) if "extends" in b else None


def inforce(line):
    """A line's in-force records by id, as {field: text}, read through its layout's columns, with
    its attributes under "attrs"."""
    lay = yaml.safe_load(open(line["inforce_layout"]))
    out = {}
    for r in rows(line["inforce"]):
        rec = {}
        for f, src in lay["fields"].items():
            if set(src) - {"column", "date_format", "blank"} or src.get("date_format", "YYYY-MM-DD") != "YYYY-MM-DD":
                sys.exit(f"{line['inforce_layout']}: field {f} is not a plain column, which this check does not read")
            rec[f] = r[src["column"]].strip() or str(src.get("blank", ""))
        rec["attrs"] = {a: r[src["column"]].strip() for a, src in (lay.get("attributes") or {}).items()}
        out[rec["id"]] = rec
    return out


def limit_rule(rules, rec, pol):
    """The limited_death_benefit rule a record takes: the first whose keys all match (attributes
    by their value, the rest as the treaty rules match)."""
    for rule in rules:
        ok = True
        for k, v in rule.items():
            if k == "value":
                continue
            if k in rec["attrs"]:
                ok = ok and rec["attrs"][k] in [str(x) for x in (v if isinstance(v, list) else [v])]
            else:
                ok = ok and matches({k: v}, pol)
        if ok:
            return rule["value"]
    sys.exit(f"{rec['id']}: no limited_death_benefit rule matches")


def death_benefit_bom(line, rec, pol, months):
    """The record's death benefit per policy at the start of each projection month."""
    product, basis = line["product"], line["assumptions"]
    if product not in TRADITIONAL:
        sys.exit(f"{line['name']}: a YRT treaty on {product}: this check rebuilds the death benefit of traditional products only")
    for key in ("death_benefit", "premium"):
        if basis_key(basis, key) is not None:
            sys.exit(f"{basis}: its {key} block is not covered by this check's death benefit rebuild")
    if rec.get("premiums_paid"):
        sys.exit(f"{rec['id']}: premiums_paid is not covered by this check's death benefit rebuild")
    issue = dt.date.fromisoformat(rec["issue_date"])
    face0, g = face_at_start(rec, VAL_DATE), float(rec.get("face_growth") or 0)
    dur0 = duration_months(issue, VAL_DATE)
    mode, pay, prem = rec["premium_mode"], int(rec["pay_years"]), float(rec["modal_premium"])
    due = lambda j: j == 0 if mode == "single" else j < pay * 12 and j % STEP[mode] == 0
    limit = limit_rule(basis_key(basis, "limited_death_benefit") or [{"value": "none"}], rec, pol) if product in ("preneed", "whole_life") else "none"
    if limit != "none" and (limit.get("face", "current") != "current" or limit.get("accidental_deaths", "limited") != "limited"):
        sys.exit(f"{rec['id']}: limited_death_benefit face or accidental_deaths is not covered by this check")
    rop = rec.get("rop") == "Y" and (rec.get("rop_paid_on") or ("expiry" if product == "term" else "death")) == "death"
    rop_years, growth = int(rec.get("rop_years") or 0), (1 + float(rec.get("rop_interest") or 0)) ** (1 / 12)
    pcts = [float(x) for x in rec["graded_pcts"].split("|")] if rec.get("graded") == "Y" else []
    # The months of cover: coverage_years, or to coverage_to_age, the earlier; none past them.
    ends = [12 * int(rec["coverage_years"])] if rec.get("coverage_years") else []
    ends += [12 * (int(rec["coverage_to_age"]) - int(rec["issue_age"]))] if rec.get("coverage_to_age") else []
    cover = min(ends) if ends else None
    out = []
    for t in range(months):
        k = dur0 + t  # the policy month, from 0 at issue
        if cover is not None and k >= cover:
            out.append(0.0)
            continue
        py = k // 12 + 1
        face = face0 * (1 + g) ** (t / 12)
        paid = sum(prem for j in range(k) if due(j))  # premiums paid before the month
        db = face * (pcts[py - 1] if py <= len(pcts) else 1.0)
        if limit != "none":
            period = next((p for p in limit["periods"] if "to_month" not in p or k + 1 <= p["to_month"]), None)
            if period is not None:
                share, mult = face * period["face_share"], period.get("premiums_multiple", 0)
                db = share if mult == 0 else (min if period.get("pays") == "lesser" else max)(share, paid * mult)
        if rop and py <= rop_years:
            acc = sum(prem * growth ** (k - j) for j in range(k) if due(j))
            db = max(db, acc) if pcts else acc
        out.append(db)
    return out


# --- the method -----------------------------------------------------------

def month_of(cf, d):
    """The month of a policy's detail containing date d (YYYY-MM-DD): -1 before the
    first month, len(cf) after the last whose next month starts after d."""
    starts = [r["period_start"] for r in cf]
    if d < starts[0]:
        return -1
    for t in range(len(starts) - 1):
        if starts[t + 1] > d:
            return t
    return len(starts)  # past the horizon (or in its last month: no month after to settle)


def treaty_months(treaty, cf):
    """(effective, recapture): the month the treaty takes effect (0 for the valuation date, or
    no effective date) and the month every share ends at (recapture_date; len(cf) for none)."""
    eff, rec = 0, len(cf)
    e = treaty.get("effective")
    if e is not None and str(e) != "valuation_date" and str(e) > VALUATION_DATE:
        eff = max(0, month_of(cf, str(e)))
    if "recapture_date" in treaty:
        rec = month_of(cf, str(treaty["recapture_date"]))
    return eff, rec


def layered(treaty):
    """Whether a treaty cedes a layer with an edge: excess_of_retention (its lower edge) or
    layer_limit (its upper edge)."""
    return "excess_of_retention" in treaty or "layer_limit" in treaty


def in_layer(treaty, amount):
    """The part of an amount in a treaty's layer: max(0, min(amount, U) - L)."""
    return max(0.0, min(amount, treaty.get("layer_limit", float("inf"))) - treaty.get("excess_of_retention", 0.0))


def holds_constant(treaty, treaties, pol):
    """Whether an excess of retention is held constant on the NAR: retention_basis, else (YRT)
    constant on the NAR the coinsurance or modco leaves (applies_to_retained beside one) or on a
    death benefit that can differ from the face (the product's, a face that grows, graded, a
    return of premium paid on death), else proportional."""
    given = treaty.get("retention_basis")
    if given is not None:
        return given == "constant"
    if treaty["form"] != "yrt" or not layered(treaty):
        return False
    if treaty.get("applies_to_retained") and any(t["form"] != "yrt" for t in treaties):
        return True
    rop_on_death = pol["rop"] and pol["rop_paid_on"] != "expiry"
    return pol["product"] in VARIABLE_DEATH_BENEFIT or pol["face_growth"] != 0 or pol["graded"] or rop_on_death


def contracts(r):
    """The contracts in force at the start of a detail row's month, on every status."""
    return sum(float(r[k]) for k in ("inforce_bom", "eti_in_force", "certain_inforce_bom", "refund_inforce_bom",
                                     "residual_inforce_bom") if k in r)


def ceded(treaty, pol, cf, scenario, coins_shares, treaties):
    """One treaty's ceded columns, by month, for one policy. coins_shares are the policy's
    coinsurance and modco shares by month (for applies_to_retained)."""
    face = pol["face"]
    form = treaty["form"]
    constant = holds_constant(treaty, treaties, pol)
    q = float(vary(treaty["quota_share"], pol)) if "quota_share" in treaty else 1.0
    if not layered(treaty) or constant:
        s0 = q  # under constant, of the NAR in the layer, month by month
    else:
        s0 = q * in_layer(treaty, face) / face if face > 0 else 0.0
    recapture = treaty.get("recapture_after_policy_year")
    eff, rec = treaty_months(treaty, cf)
    settles = "effective" in treaty
    fee, fee_pct = treaty.get("recapture_fee", 0.0), treaty.get("recapture_fee_pct_of_ceded_reserve", 0.0)
    comm, comm_pct = treaty.get("initial_ceding_commission", 0.0), treaty.get("initial_ceding_commission_pct_of_ceded_reserve", 0.0)
    cols = COLS + RIDER_COLS + SETTLEMENT_COLS + ["share"]
    out = {c: [] for c in cols}

    def recaptured(t):
        return t >= rec or bool(recapture and int(cf[t]["policy_year"]) > recapture)

    # Recaptured from projection month 0 itself, not before the valuation date: recapture_date
    # in month 0, or month 0 the first of the policy year after recapture_after_policy_year.
    dur0 = duration_months(dt.date.fromisoformat(pol["issue_date"]), VAL_DATE) if pol.get("issue_date") else None
    recaptured_at_start = rec == 0 or bool(recapture and dur0 is not None and dur0 == 12 * recapture)

    # On a line whose reserve is pv_cash_flows, the reserve a coinsurance or modco treaty cedes
    # a share of: the PV of the gross flows it cedes, at each month-end (held) and at the start.
    held = None
    if form != "yrt" and pol["pv"]:
        rate, tau = pol["pv"]
        vm = (1 + rate) ** (-1 / 12)
        held, nxt = [0.0] * len(cf), 0.0
        for t in range(len(cf) - 1, -1, -1):
            r = cf[t]
            g = lambda k: float(r[k]) if k in r else 0.0
            held[t] = nxt
            allow = by_policy_year(vary(treaty["allowance_pct_of_premium_by_policy_year"], pol), int(r["policy_year"]))
            outgo = (g("death_benefits") + g("surrenders") + g("annuity_payments") + g("annuitization_av") + g("rider_claims")
                     - (1 - allow) * g("premiums"))
            nxt = outgo * vm ** tau + vm * nxt
            if t == len(cf) - 1:  # the lapse at the horizon is paid at the month-end, not at tau
                nxt += pol["horizon_paid"] * (vm - vm ** tau)
        held_bom = nxt

    bom = pol["opening_reserve"]
    ceded_ever = False  # a YRT treaty has ceded the policy in a projected month
    cv_bom = pol["opening_cash_value"]  # per policy at the start of the month
    for t, r in enumerate(cf):
        py = int(r["policy_year"])
        s = s0 if t >= eff and not recaptured(t) else 0.0
        g = lambda k: float(r[k]) if k in r else 0.0
        eom = g("reserve_eom")
        cbom, ceom = bom, eom  # the reserve coinsurance and modco cede a share of
        if held is not None:
            cbom, ceom = (held_bom if t == 0 else held[t - 1]), held[t]
        v = dict.fromkeys(cols, 0.0)
        v["share"] = s
        if settles and t == eff and s > 0:
            c = s * cbom if form != "yrt" else 0.0
            if form == "coinsurance":
                v["initial_premium"] = c
            v["ceding_commission"] = comm * contracts(r) + comm_pct * c
        if form == "yrt":
            offset = 0.0
            basis = treaty.get("nar_basis", "death_benefit")
            if basis == "death_benefit_less_cash_value":
                offset = cv_bom
            elif basis == "death_benefit_less_account_value" and g("inforce_bom") > 0:
                offset = g("account_value_bom") / g("inforce_bom")
            elif basis == "death_benefit_less_reserve" and g("inforce_bom") > 0:
                gross = bom + (g("loan_balance_bom") if pol["loan_pv"] else 0.0)  # gross of the loan, as the death benefit is
                offset = max(gross, 0.0) / g("inforce_bom")
            retained = 1.0 - coins_shares[t] if treaty.get("applies_to_retained") else 1.0
            # amount: the part of the NAR the share applies to (the layer's under constant).
            nar, amount, full = 0.0, 0.0, 0.0
            if s > 0:
                full = max(0.0, pol["db_bom"][t] - offset)  # the rebuilt death benefit (death_benefit_bom)
                if constant:
                    amount = in_layer(treaty, retained * full)
                    v["share"] = s * amount / full if full > 0 else 0.0
                else:
                    amount = retained * full
                    v["share"] = s * retained
                nar = s * amount
            # The treaty cedes the policy this month when that amount is above rounding
            # (NAR_TOL of the NAR, at least 1): only then is the per-policy fee charged.
            cedes = s > 0 and amount > NAR_TOL * max(1.0, full)
            ceded_ever = ceded_ever or cedes
            # Counted only under proportional retention: under constant the old rule (the fee
            # while the ceded NAR > 0) gives the same premiums, so it would test nothing.
            if not constant and s > 0 and not cedes and g("inforce_bom") > 0 and treaty.get("per_policy_annual", 0.0) > 0:
                FEE_RULES["fee_withheld"] += 1
            v["ceded_nar_bom"] = g("inforce_bom") * nar
            v["ceded_death_benefits"] = g("deaths") * nar
            if nar > 0 and g("inforce_bom") > 0:
                rate = treaty["_table"].rate(pol["sex"], pol["issue_age"], py) * treaty["rates"]["scalar"]
                fee_annual = treaty.get("per_policy_annual", 0.0) if cedes else 0.0
                v["yrt_premiums"] = g("inforce_bom") * (nar * rate / 1000 + fee_annual) / 12
        else:
            v["ceded_premiums"] = s * g("premiums")
            v["allowances"] = by_policy_year(vary(treaty["allowance_pct_of_premium_by_policy_year"], pol), py) * v["ceded_premiums"]
            v["ceded_death_benefits"] = s * g("death_benefits")
            v["ceded_surrenders"] = s * g("surrenders")
            v["ceded_partial_withdrawals"] = s * g("partial_withdrawals")
            v["ceded_maturities"] = s * g("maturities")
            v["ceded_annuity_payments"] = s * g("annuity_payments")
            v["ceded_annuitizations"] = s * g("annuitization_av")
            v["ceded_rider_claims"] = s * g("rider_claims")
            v["ceded_reserve_bom"] = 0.0 if v["initial_premium"] else s * cbom
            v["ceded_reserve_eom"] = s * ceom
            if form == "modco":
                fn, scalar, spread, own = treaty["_rate"]
                rate = scalar * fn(scenario or own, t) + spread
                i = (1 + rate) ** (1 / 12) - 1
                v["modco_adjustment"] = v["ceded_reserve_eom"] - v["ceded_reserve_bom"] - v["ceded_reserve_bom"] * i
        # A recapture in projection month 0 (recapture_date in it, or the policy year it ends
        # starting then): coinsurance and modco settle in month 0 on a policy the treaty ceded at
        # the valuation date (a treaty with no effective date, a share): coinsurance pays the
        # ceded reserve at the valuation date less the fee, modco the fee, both at month 0's start.
        # The treaty opens with that ceded reserve (the opening reserve credit, SPEC_G3), which the
        # settlement replaces: ceded_reserve_bom in month 0 is s0 x the reserve at the valuation
        # date, though the share is 0; the modco adjustment stays 0 (computed above on share 0).
        # YRT pays nothing: a policy ceded before the valuation date but not since pays no
        # recapture fee (reinsurance.md).
        if t == 0 and form != "yrt" and recaptured_at_start and not settles and s0 > 0:
            c = s0 * cbom
            pay = -(fee * contracts(r) + fee_pct * c)
            v["recapture_payment"] = pay + (c if form == "coinsurance" else 0.0)
            v["ceded_reserve_bom"] = c
        # A recapture from month t settles in the month before, the last ceded one: under
        # coinsurance and modco on a policy with a share then, under YRT on a policy the
        # treaty ceded in any projected month up to then.
        if t > 0 and recaptured(t) and not recaptured(t - 1) and (ceded_ever if form == "yrt" else out["share"][t - 1] > 0):
            c = out["ceded_reserve_eom"][t - 1]
            if form == "yrt" and fee and out["share"][t - 1] <= 0:
                FEE_RULES["recapture_fee_after_runoff"] += 1
            pay = -(fee * contracts(r) + fee_pct * c)
            if form == "coinsurance":
                pay += c
                out["ceded_reserve_eom"][t - 1] = 0.0
            out["recapture_payment"][t - 1] = pay
        bom, cv_bom = eom, g("cash_value_per_policy_eom")
        for c in cols:
            out[c].append(v[c])
    return s0, out


# --- compare --------------------------------------------------------------

worst, n, bad = 0.0, 0, 0
# The inputs are the detail files' columns, written to 10 decimals: a small
# count (deaths, in force) times a large amount carries their rounding, so
# agreement is to about 1e-7 relative, and the sums in
# reinsurance_cashflows.csv are written to 6 decimals.
TOL = 1e-6
SUM_TOL = 3e-6


# A run of a known engine defect (a round-1 audit finding awaiting its fix) sets KNOWN to the
# finding: its differences print as FAIL (known: <finding>) and are counted apart, so the next
# audit does not file them again (check/README.md). The script still exits non-zero.
KNOWN = None
known_bad = defaultdict(int)


def same(label, got, want, tol):
    global worst, n, bad
    n += 1
    d = abs(got - want)
    worst = max(worst, d / max(1.0, abs(want)))
    if d > tol * max(1.0, abs(want)):
        if KNOWN:
            known_bad[KNOWN] += 1
            if known_bad[KNOWN] <= 30:
                print(f"FAIL (known: {KNOWN}) {label}: {got}, recomputed {want}")
            return
        bad += 1
        if bad <= 20:
            print(f"{label}: {got}, recomputed {want}")


def check_line(d, name, scenario):
    treaties = line_inputs(name)
    totals = defaultdict(lambda: [0.0] * 0)
    line = dict(lines[name])
    for k in ("inforce", "inforce_layout", "assumptions"):
        line[k] = rel(f"{cfg}/projection.yaml", line[k])
    has_yrt = any(tr["form"] == "yrt" for tr in treaties)
    pv = ceded_by_flows(name) if any(tr["form"] != "yrt" for tr in treaties) else None
    records = inforce(line) if has_yrt else {}
    for p in rows(f"{d}/policy_summary.csv"):
        product = lines[name]["product"]
        pol = {"id": p["id"], "plan_code": p["plan_code"], "sex": p["sex"], "issue_age": int(p["issue_age"]), "uw_class": p["uw_class"],
               "smoker": p["smoker"], "cohort": p["cohort"], "face": float(p["face"]), "opening_reserve": float(p["opening_reserve"]),
               "face_growth": float(p["face_growth"]), "opening_cash_value": float(p["opening_cash_value_total"]) / float(p["policy_count"]),
               "product": product, "graded": p.get("graded") == "Y", "rop": p.get("rop") == "Y",
               "rop_paid_on": p.get("rop_paid_on") or ("expiry" if product == "term" else "death"), "loan_pv": LOAN_PV.get(name),
               "issue_date": p.get("issue_date", ""), "pv": pv, "horizon_paid": HORIZON_PAID.get(f"{d}/{p['id']}", 0.0)}
        cf = rows(f"{d}/{p['id']}_cashflows.csv")
        pol["db_bom"] = []
        if has_yrt:
            # The death benefit at the start of the month, rebuilt; compared with the engine's on
            # its own line, in the months a policy is in force.
            pol["db_bom"] = death_benefit_bom(line, records[p["id"]], pol, len(cf))
            for t, r in enumerate(cf):
                if float(r["inforce_bom"]) > 0:
                    got, want = float(r["death_benefit_per_policy_bom"]), pol["db_bom"][t]
                    same(f"{d} {p['id']} death_benefit_per_policy_bom month {t + 1}", got, want, TOL)
        coins = yrt = 0.0
        coins_shares = [0.0] * len(cf)
        # The coinsurance and modco treaties first: applies_to_retained reads their shares.
        for tr in sorted(treaties, key=lambda tr: tr["form"] == "yrt"):
            _, out = ceded(tr, pol, cf, scenario, coins_shares, treaties)
            # The summary's share: the first month's actual cession, so 0 for a treaty not yet
            # effective or already recaptured (by date or past its recapture year) at the start;
            # a YRT share moving with the NAR or the coinsurance shares is the first month's too.
            start = out["share"][0]
            if tr["form"] == "yrt":
                yrt += start
            else:
                coins += start
                coins_shares = [a + b for a, b in zip(coins_shares, out["share"])]
            cols = COLS + [c for c in RIDER_COLS + SETTLEMENT_COLS if f"{tr['name']}_{c}" in cf[0]] + ["share"]
            for c in cols:
                for t, w in enumerate(out[c]):
                    same(f"{d} {p['id']} {tr['name']} {c} month {t + 1}", float(cf[t][f"{tr['name']}_{c}"]), w, TOL)
                for g in (p["plan_code"], "ALL"):
                    key = (tr["name"], g, c)
                    if not totals[key]:
                        totals[key] = [0.0] * len(out[c])
                    for t, w in enumerate(out[c]):
                        totals[key][t] += w
        same(f"{d} {p['id']} ceded_share_coins", float(p["ceded_share_coins"]), coins, 1e-6)
        same(f"{d} {p['id']} ceded_share_yrt", float(p["ceded_share_yrt"]), yrt, 1e-6)
    seen = 0
    flows = rows(f"{d}/reinsurance_cashflows.csv")
    for r in flows:
        for c in COLS + [c for c in RIDER_COLS + SETTLEMENT_COLS if c in r]:
            # A settlement column is written for every treaty once one has it: 0 for the others.
            want = totals[(r["treaty"], r["group"], c)]
            same(f"{d} reinsurance_cashflows {r['treaty']} {r['group']} {c} month {r['month']}", float(r[c]),
                 want[int(r["month"]) - 1] if want else 0.0, TOL)
        seen += 1
    global bad
    if seen != sum(len(v) for k, v in totals.items() if k[2] == COLS[0]):
        bad += 1
        print(f"{d}: {seen} rows in reinsurance_cashflows.csv, want one per treaty, group and month")
    # aggregate_cashflows.csv: reserve_net_of_all_reinsurance = reserves less every ceded reserve,
    # reserve_net_of_coinsurance the reserves less the coinsurance ceded reserve, and
    # modco_reserve_held the modco ceded reserve, which the cedant still carries; together the
    # reserves less the coinsurance reserve credit (the balance sheet's net_reserves).
    forms = {tr["name"]: tr["form"] for tr in treaties}
    for r in rows(f"{d}/aggregate_cashflows.csv"):
        t, g = int(r["month"]) - 1, r["group"]
        by_form = {f: sum(totals[(n, g, "ceded_reserve_eom")][t] for n in forms if forms[n] == f and totals[(n, g, "ceded_reserve_eom")])
                 for f in ("coinsurance", "modco")}
        label = f"{d} aggregate_cashflows {g} month {r['month']}"
        # Sums of values written to 6 decimals: a few units of the last.
        same(f"{label} reserve_net_of_all_reinsurance", float(r["reserve_net_of_all_reinsurance"]), float(r["reserve_eom"]) - by_form["coinsurance"] - by_form["modco"], SUM_TOL)
        same(f"{label} modco_reserve_held", float(r["modco_reserve_held"]), by_form["modco"], SUM_TOL)
        same(f"{label} reserves less the reserve credit", float(r["reserve_net_of_all_reinsurance"]) + float(r["modco_reserve_held"]),
             float(r["reserve_eom"]) - by_form["coinsurance"], SUM_TOL)
        same(f"{label} reserve_net_of_coinsurance", float(r["reserve_net_of_coinsurance"]), float(r["reserve_eom"]) - by_form["coinsurance"], SUM_TOL)
        # net_cash_flow_after_reinsurance foots from this file alone: the settlement columns are
        # written when a treaty has settlements, and are then the treaties' sums.
        g_ = lambda k: float(r[k]) if k in r else 0.0
        for c in SETTLEMENT_COLS:  # 0 when not written
            same(f"{label} {c}", g_(c), sum(totals[(n, g, c)][t] for n in forms if totals[(n, g, c)]), SUM_TOL)
        effect = (-g_("ceded_premiums") + g_("allowances") + g_("ceded_death_benefits") + g_("ceded_surrenders") + g_("ceded_annuity_payments")
                  + g_("ceded_annuitizations") + g_("ceded_rider_claims") - g_("yrt_premiums") + g_("modco_adjustment") + g_("recapture_payment") + g_("ceding_commission")
                  - g_("initial_premium"))
        same(f"{label} net_cash_flow_after_reinsurance", float(r["net_cash_flow_after_reinsurance"]), float(r["net_cash_flow"]) + effect, SUM_TOL)


with tempfile.TemporaryDirectory() as tmp:
    run(f"{tmp}/single", "-lines", ",".join(LINES))
    for name in LINES:
        check_line(f"{tmp}/single/{name}", name, None)
    print(f"single:    {', '.join(LINES)} on each line's own scenario")
    run(f"{tmp}/scen", "-lines", "fda_re", "-scenarios", "all")
    scs = sorted(int(x.split("_")[1]) for x in os.listdir(f"{tmp}/scen") if x.startswith("scenario_") and os.path.isdir(f"{tmp}/scen/{x}"))
    for sc in scs:
        check_line(f"{tmp}/scen/scenario_{sc}/fda_re", "fda_re", sc)
    print(f"scenarios: fda_re in scenarios {', '.join(map(str, scs))}")

    # Return of premium on death under YRT (round-1 audit trad-01): term records whose death
    # benefit is the premiums accumulated at rop_interest 3% (one graded 10% then 30% of the face,
    # paid the greater of that and the return of premium), half the NAR ceded on YRT. The death
    # benefit at the start of the month is rebuilt from the records (death_benefit_bom); the
    # engine's is a month of interest short, (1.03)^(1/12) - 1 relative, in every month the return
    # of premium is the death benefit, and the YRT columns built on it differ with it.
    rop_dir = f"{tmp}/rop_term"
    os.makedirs(rop_dir)
    yrt_table = rel(treaty_files["preneed_re"], yaml.safe_load(open(treaty_files["preneed_re"]))["treaties"][1]["rates"]["table"])
    open(f"{rop_dir}/inforce.csv", "w").write(
        "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,"
        "rop,rop_years,rop_interest,rop_paid_on,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"
        "ROP_GR_M40,T20,M,40,2025-06-01,10000,0.00,10,monthly,20,400.00,Y,5,0.03,death,Y,0.10|0.30,20,,standard,nonsmoker,test\n"
        "ROP_M45,T20,M,45,2023-09-01,250000,0.00,20,annual,20,2400.00,Y,10,0.03,death,N,,20,,standard,nonsmoker,test\n")
    open(f"{rop_dir}/layout.yaml", "w").write(open(f"{cfg}/inforce/actuarigo_standard.yaml").read() + "".join(
        f"  {k}: {{column: {k}}}\n" for k in ("rop", "rop_years", "rop_interest", "rop_paid_on", "graded", "graded_pcts")))
    yaml.safe_dump({"treaties": [{"name": "yrt_rop_50", "form": "yrt", "quota_share": 0.5, "rates": {"table": yrt_table, "scalar": 1.0}}]},
                   open(f"{rop_dir}/treaties.yaml", "w"), sort_keys=False)
    rop_line = {"name": "term_rop_re", "product": "term", "inforce": f"{rop_dir}/inforce.csv", "inforce_layout": f"{rop_dir}/layout.yaml",
                "assumptions": f"{cfg}/liability_assumptions_term.yaml", "reinsurance": f"{rop_dir}/treaties.yaml"}
    lines[rop_line["name"]], treaty_files[rop_line["name"]] = rop_line, rop_line["reinsurance"]
    yaml.safe_dump({k: v for k, v in proj.items() if k != "scenarios"} | {"horizon_years": 12, "lines_of_business": [rop_line]},
                   open(f"{rop_dir}/projection.yaml", "w"), sort_keys=False)
    run(f"{rop_dir}/out", "-nonforfeiture", "none", projection=f"{rop_dir}/projection.yaml")
    check_line(f"{rop_dir}/out/term_rop_re", "term_rop_re", None)
    print("rop:       term_rop_re, return of premium on death with interest under YRT")

    # A recapture in projection month 0 (round-1 audit reins-01, SPEC_F2d): preneed_re's coinsurance and
    # fda_re's modco recaptured on a date in month 0, each for a fee. Coinsurance pays the ceded
    # reserve at the valuation date less the fee, modco the fee, at the start of month 0, against
    # the opening ceded reserve (ceded_reserve_bom in month 0, SPEC_G3); YRT beside
    # them pays nothing (a policy ceded before the valuation date but not since pays no fee).
    rec_date = str(VAL_DATE + dt.timedelta(days=15))
    rec_variants = {
        "preneed_re": [dict(t, recapture_date=rec_date, recapture_fee=2.0) if t["form"] == "coinsurance" else t
                       for t in yaml.safe_load(open(treaty_files["preneed_re"]))["treaties"]],
        "fda_re": [dict(t, recapture_date=rec_date, recapture_fee_pct_of_ceded_reserve=0.01)
                   for t in yaml.safe_load(open(treaty_files["fda_re"]))["treaties"]],
    }
    rproj = dict(proj, lines_of_business=[])
    saved = dict(treaty_files)
    for l in proj["lines_of_business"]:
        if l["name"] not in rec_variants:
            continue
        l = dict(l)
        for k in ("inforce", "inforce_layout", "assumptions", "reserves", "reinsurance"):
            if k in l:
                l[k] = rel(f"{cfg}/projection.yaml", l[k])
        for t in rec_variants[l["name"]]:
            if t["form"] == "yrt":
                t["rates"] = dict(t["rates"], table=rel(treaty_files[l["name"]], t["rates"]["table"]))
        path = f"{tmp}/{l['name']}_recapture0.yaml"
        yaml.safe_dump({"treaties": rec_variants[l["name"]]}, open(path, "w"), sort_keys=False)
        l["reinsurance"] = treaty_files[l["name"]] = path
        rproj["lines_of_business"].append(l)
    if "scenarios" in rproj:
        rproj["scenarios"] = {k: (rel(f"{cfg}/projection.yaml", v) if isinstance(v, str) and v.endswith((".yaml", ".csv")) else v)
                              for k, v in rproj["scenarios"].items()}
    yaml.safe_dump(rproj, open(f"{tmp}/projection_recapture0.yaml", "w"), sort_keys=False)
    run(f"{tmp}/recapture0", "-lines", ",".join(LINES), projection=f"{tmp}/projection_recapture0.yaml")
    for name in LINES:
        check_line(f"{tmp}/recapture0/{name}", name, None)
    treaty_files.update(saved)
    print(f"recapture: {', '.join(LINES)} with coinsurance and modco recaptured in projection month 0 ({rec_date})")

    # Policy loans on a reserve that values them (SPEC_40c): whole life with loans on the run's
    # pv_cash_flows reserve, coinsured, modco and YRT of the death benefit less the reserve: 75% of
    # the 40% the coinsurance and modco leave (applies_to_retained, which a YRT treaty beside them
    # takes, SPEC_R2a), 30% of it as before. The reinsurer is not party to the loan: it pays its
    # share of the gross benefits, its ceded reserve is the PV of those less its share of the
    # premiums net of the allowances, and the YRT amount at risk is gross of the loan.
    yrt_table = rel(treaty_files["preneed_re"], yaml.safe_load(open(treaty_files["preneed_re"]))["treaties"][1]["rates"]["table"])
    loan_treaties = f"{tmp}/reinsurance_loans_pv.yaml"
    yaml.safe_dump({"treaties": [
        {"name": "coins_40", "form": "coinsurance", "quota_share": 0.4, "allowance_pct_of_premium_by_policy_year": [0.5, 0.08]},
        {"name": "modco_20", "form": "modco", "quota_share": 0.2, "allowance_pct_of_premium_by_policy_year": [0.1], "modco_rate": 0.045},
        {"name": "yrt_30", "form": "yrt", "quota_share": 0.75, "nar_basis": "death_benefit_less_reserve", "applies_to_retained": True,
         "rates": {"table": yrt_table, "scalar": 1.0}}]}, open(loan_treaties, "w"), sort_keys=False)
    loan_line = {"name": "wl_loans_re_pv", "product": "whole_life", "inforce": f"{cfg}/modelpoints_wl_loans.csv",
                 "inforce_layout": f"{cfg}/inforce/actuarigo_loans.yaml", "assumptions": f"{cfg}/wl_loans.yaml", "reinsurance": loan_treaties}
    lines[loan_line["name"]], treaty_files[loan_line["name"]] = loan_line, loan_treaties
    LOAN_PV[loan_line["name"]] = (discount_rate(loan_line["assumptions"]), float(proj.get("cash_flow_timing", 0.5)))
    lproj = {k: v for k, v in proj.items() if k != "scenarios"}
    lproj["lines_of_business"] = [loan_line]
    yaml.safe_dump(lproj, open(f"{tmp}/projection_loans.yaml", "w"), sort_keys=False)
    run(f"{tmp}/loans", projection=f"{tmp}/projection_loans.yaml")
    check_line(f"{tmp}/loans/wl_loans_re_pv", "wl_loans_re_pv", None)
    loaned = sum(float(r["loan_balance_bom"]) for p in rows(f"{tmp}/loans/wl_loans_re_pv/policy_summary.csv")
                 for r in rows(f"{tmp}/loans/wl_loans_re_pv/{p['id']}_cashflows.csv"))
    if loaned == 0:
        bad += 1
        print("loans: no loan balance in any month, so the check tests nothing")
    print("loans:     wl_loans_re_pv, policy loans on a pv_cash_flows reserve")

    # The lapse at the horizon: both lines over 10 years, without lapse_at_horizon and with it.
    # With it, the last month's gross surrenders rise by what the policies in force at its end are
    # paid, the cash value (preneed) or account value (fda) at the month-end in the run without
    # it; coinsurance and modco cede their share of it as of any surrender (check_line), YRT
    # nothing, the ceded reserves end at 0 and nothing is recaptured.
    for case in ("off", "on"):
        hproj = dict(proj, horizon_years=10, lines_of_business=[])
        for l in proj["lines_of_business"]:
            l = dict(l)
            for k in ("inforce", "inforce_layout", "assumptions", "reserves", "reinsurance", "ledger", "new_business"):
                if k in l:
                    l[k] = rel(f"{cfg}/projection.yaml", l[k])
            if case == "on":
                path = f"{tmp}/{l['name']}_horizon.yaml"
                open(path, "w").write(f"extends: {l['assumptions']}\nlapse_at_horizon: true\n")
                l["assumptions"] = path
            hproj["lines_of_business"].append(l)
        if "scenarios" in hproj:
            hproj["scenarios"] = {k: (rel(f"{cfg}/projection.yaml", v) if isinstance(v, str) and v.endswith((".yaml", ".csv")) else v)
                                  for k, v in hproj["scenarios"].items()}
        yaml.safe_dump(hproj, open(f"{tmp}/projection_horizon_{case}.yaml", "w"), sort_keys=False)
        run(f"{tmp}/horizon_{case}", "-lines", ",".join(LINES), projection=f"{tmp}/projection_horizon_{case}.yaml")
    paid = 0.0
    for name in LINES:
        for p in rows(f"{tmp}/horizon_on/{name}/policy_summary.csv"):
            on, off = rows(f"{tmp}/horizon_on/{name}/{p['id']}_cashflows.csv")[-1], rows(f"{tmp}/horizon_off/{name}/{p['id']}_cashflows.csv")[-1]
            HORIZON_PAID[f"{tmp}/horizon_on/{name}/{p['id']}"] = float(on["surrenders"]) - float(off["surrenders"])
        check_line(f"{tmp}/horizon_on/{name}", name, None)
        for p in rows(f"{tmp}/horizon_on/{name}/policy_summary.csv"):
            on, off = rows(f"{tmp}/horizon_on/{name}/{p['id']}_cashflows.csv")[-1], rows(f"{tmp}/horizon_off/{name}/{p['id']}_cashflows.csv")[-1]
            pay = float(off["account_value_eom"]) if name == "fda_re" else float(off["cash_value_inforce_eom"])
            paid += pay
            same(f"horizon {name} {p['id']} surrenders in the last month", float(on["surrenders"]), float(off["surrenders"]) + pay, TOL)
            same(f"horizon {name} {p['id']} reserve at the horizon", float(on["reserve_eom"]), 0.0, TOL)
            for c in [c for c in on if c.endswith("recapture_payment")]:
                same(f"horizon {name} {p['id']} {c} at the horizon", float(on[c]), 0.0, TOL)
    print(f"horizon:   {', '.join(LINES)} over 10 years with lapse_at_horizon ({paid:.2f} paid at the horizon)")

    # Layers (SPEC_45a): the layered structures of the model folder's projection_layers.yaml, recomputed as
    # every line is, and month 1 against the closed-form ceded NAR per policy (coinsurance: the
    # share).
    lproj_path = f"{cfg}/projection_layers.yaml"
    for l in yaml.safe_load(open(lproj_path))["lines_of_business"]:
        l = dict(l)
        for k in ("inforce", "inforce_layout", "assumptions", "reinsurance"):
            l[k] = rel(lproj_path, l[k])
        lines[l["name"]], treaty_files[l["name"]] = l, l["reinsurance"]
    LAYER_LINES = ["term_pool", "term_cap", "term_base_pool", "term_band"]
    run(f"{tmp}/layers", projection=lproj_path)
    for name in LAYER_LINES:
        check_line(f"{tmp}/layers/{name}", name, None)
    bench = {
        ("term_cap", "L_15M"): {"cap_a_low": 4e6, "cap_a_high": 2.25e6, "cap_b_low": 3e6, "cap_b_high": 1.75e6, "cap_c_low": 2e6, "cap_c_high": 1e6},
        ("term_cap", "L_2M"): {"cap_a_low": 8e5, "cap_b_low": 6e5, "cap_c_low": 4e5, "cap_a_high": 0.0, "cap_b_high": 0.0, "cap_c_high": 0.0},
        ("term_pool", "L_2M"): {"pool_a": 5e5, "pool_b": 3e5, "pool_c": 2e5},
        ("term_base_pool", "L_2M"): {"xs_a": 2.5e5, "xs_b": 1.5e5, "xs_c": 1e5},
    }
    for (name, pid), want in bench.items():
        r = rows(f"{tmp}/layers/{name}/{pid}_cashflows.csv")[0]
        for tr, w in want.items():
            same(f"layers {name} {pid} {tr} ceded NAR per policy, month 1", float(r[f"{tr}_ceded_nar_bom"]) / float(r["inforce_bom"]), w, TOL)
    same("layers term_base_pool L_2M base_coins_50 share", float(rows(f"{tmp}/layers/term_base_pool/L_2M_cashflows.csv")[0]["base_coins_50_share"]), 0.5, TOL)
    for r in rows(f"{tmp}/layers/term_band/L_800K_cashflows.csv"):
        same(f"layers term_band L_800K band_coins share month {r['month']}", float(r["band_coins_share"]), 0.625, TOL)
    print(f"layers:    {', '.join(LAYER_LINES)}: pool, retention cap, base plus pool, coinsurance band")

    # US statutory (USL01_5a): the coinsured whole life line of the us_stat fixture lines
    # (us_stat/projection_us_stat.yaml), recomputed as every line is: coinsurance cedes its share
    # of the gross us_stat reserve. Its comparisons are counted on their own line, so the summary
    # below is the shipped lines'.
    uproj_path = f"{cfg}/us_stat/projection_us_stat.yaml"
    if os.path.exists(uproj_path):
        n0, worst0, bad0 = n, worst, bad
        worst = 0.0
        US_LINES = []
        for l in yaml.safe_load(open(uproj_path))["lines_of_business"]:
            if "reinsurance" not in l:
                continue
            l = dict(l)
            for k in ("inforce", "inforce_layout", "assumptions", "reserves", "reinsurance"):
                l[k] = rel(uproj_path, l[k])
            lines[l["name"]], treaty_files[l["name"]] = l, l["reinsurance"]
            US_LINES.append(l["name"])
        run(f"{tmp}/us_stat", "-lines", ",".join(US_LINES), projection=uproj_path)
        for name in US_LINES:
            check_line(f"{tmp}/us_stat/{name}", name, None)
        print(f"us_stat:   {', '.join(US_LINES)} (method us_stat): {n - n0} values compared, worst relative difference "
              f"{worst:.2e}, {bad - bad0} differences")
        if n == n0:
            bad += 1
            print("us_stat: no value compared on the coinsured us_stat line")
        n, worst = n0, worst0

    # Variants: the same lines with every settlement and YRT key on (the shipped treaties have
    # none of them). preneed_re: plan MP5's coinsurance effective from a date, with a ceding
    # commission, recaptured after policy year 5 for a fee per policy; YRT over a constant
    # retention of the NAR less the reserve, on the share the coinsurance leaves, recaptured
    # on a date for a fee (some policies' NAR runs off below the retention before then), and
    # beside it a 30% quota share YRT of the same, with a per-policy fee, whose NAR is 0 in
    # some months (a reserve above the death benefit: no cession, no fee). fda_re: modco effective at the valuation date with a commission per
    # policy, recaptured on a date for a fee on the ceded reserve.
    variants = {
        "preneed_re": [
            {"name": "coins_mp5_50", "form": "coinsurance", "quota_share": [{"plan": "MP5", "value": 0.5}, {"value": 0.0}],
             "allowance_pct_of_premium_by_policy_year": [0.6, 0.1], "effective": "2027-03-15",
             "initial_ceding_commission_pct_of_ceded_reserve": 0.05, "recapture_after_policy_year": 5, "recapture_fee": 2.0},
            {"name": "yrt_xs_600", "form": "yrt", "excess_of_retention": 300, "quota_share": 0.7, "retention_basis": "constant",
             "nar_basis": "death_benefit_less_reserve", "applies_to_retained": True, "recapture_date": "2031-06-15", "recapture_fee": 1.0,
             "rates": {"table": rel(treaty_files["preneed_re"], yaml.safe_load(open(treaty_files["preneed_re"]))["treaties"][1]["rates"]["table"]),
                       "scalar": 1.0}, "per_policy_annual": 1.0},
            {"name": "yrt_qs_30", "form": "yrt", "quota_share": 0.3, "nar_basis": "death_benefit_less_reserve", "applies_to_retained": True,
             "recapture_date": "2031-06-15", "recapture_fee": 1.0,
             "rates": {"table": rel(treaty_files["preneed_re"], yaml.safe_load(open(treaty_files["preneed_re"]))["treaties"][1]["rates"]["table"]),
                       "scalar": 1.0}, "per_policy_annual": 1.0},
        ],
        "fda_re": [
            {"name": "modco_spda_80", "form": "modco", "quota_share": 0.8, "allowance_pct_of_premium_by_policy_year": [0.02],
             "modco_rate": 0.045, "effective": "valuation_date", "initial_ceding_commission": 25.0, "recapture_date": "2030-12-31",
             "recapture_fee_pct_of_ceded_reserve": 0.01},
        ],
    }
    vproj = dict(proj)
    vproj["lines_of_business"] = []
    for l in proj["lines_of_business"]:
        l = dict(l)
        for k in ("inforce", "inforce_layout", "assumptions", "reserves", "reinsurance", "ledger", "new_business"):
            if k in l:
                l[k] = rel(f"{cfg}/projection.yaml", l[k])
        if l["name"] == "fda_re":  # annuitizing, so that the modco cedes annuitization benefits
            path = f"{tmp}/fda_re_annuitizing.yaml"
            open(path, "w").write(f"format_version: 2\nextends: {l['assumptions']}\naccount_value:\n  contract:\n    annuitization_rate: 0.01\n")
            l["assumptions"] = path
        if l["name"] in variants:
            path = f"{tmp}/{l['name']}_variant.yaml"
            yaml.safe_dump({"treaties": variants[l["name"]]}, open(path, "w"), sort_keys=False)
            l["reinsurance"] = treaty_files[l["name"]] = path
        vproj["lines_of_business"].append(l)
    if "scenarios" in vproj:
        vproj["scenarios"] = {k: (rel(f"{cfg}/projection.yaml", v) if isinstance(v, str) and v.endswith((".yaml", ".csv")) else v)
                              for k, v in vproj["scenarios"].items()}
    yaml.safe_dump(vproj, open(f"{tmp}/projection_variants.yaml", "w"), sort_keys=False)
    run(f"{tmp}/variants", "-lines", ",".join(LINES), projection=f"{tmp}/projection_variants.yaml")
    FEE_RULES.update(dict.fromkeys(FEE_RULES, 0))
    exercised = set()
    for name in LINES:
        check_line(f"{tmp}/variants/{name}", name, None)
        for r in rows(f"{tmp}/variants/{name}/reinsurance_cashflows.csv"):
            exercised |= {c for c in SETTLEMENT_COLS + ["ceded_annuitizations"] if float(r[c]) != 0}
    # The variants must exercise what they are for: each settlement, and the ceded annuitization
    # benefits, in some month.
    for c in SETTLEMENT_COLS + ["ceded_annuitizations"]:
        if c not in exercised:
            bad += 1
            print(f"variants: {c} is 0 in every month, so the check tests nothing")
    # And the YRT fee rules: some month of a proportional YRT treaty with a share but no
    # cession (preneed_re's yrt_qs_30, where the reserve is above the death benefit), and a
    # recapture fee on a policy whose NAR has run off below the retention (preneed_re's
    # yrt_xs_600, under constant retention).
    for k, v in FEE_RULES.items():
        if v == 0:
            bad += 1
            print(f"variants: no case of {k}, so the YRT fee rules are not tested")
    print(f"variants:  {', '.join(LINES)} with every settlement and YRT key")

    # A deal (SPEC_45b): both lines name a shared deal file of one funds withheld (modco) treaty,
    # preneed_re as a list with its own treaties, fda_re alone with its own allowance on the link.
    # Each line's ceded flows are recomputed as above from its joined treaties; then each value of
    # reinsurance_deals.csv is the sum of the lines' ALL rows of reinsurance_cashflows.csv for the
    # deal's treaty, and the lines' own treaties are not in it.
    deal_path = f"{tmp}/deal_check.yaml"
    yaml.safe_dump({"deal": "Check deal", "treaties": [
        {"name": "fw_deal_30", "form": "modco", "reinsurer": "Reinsurer C", "quota_share": 0.3, "allowance_pct_of_premium_by_policy_year": [0.04, 0.01],
         "modco_rate": 0.04, "effective": "valuation_date", "initial_ceding_commission_pct_of_ceded_reserve": 0.02}]},
        open(deal_path, "w"), sort_keys=False)
    dproj = dict(proj, lines_of_business=[])
    for l in proj["lines_of_business"]:
        if l["name"] not in LINES:
            continue
        l = dict(l)
        for k in ("inforce", "inforce_layout", "assumptions", "reserves", "reinsurance", "ledger", "new_business"):
            if k in l:
                l[k] = rel(f"{cfg}/projection.yaml", l[k])
        if l["name"] == "preneed_re":
            l["reinsurance"] = treaty_files[l["name"]] = [deal_path, l["reinsurance"]]
        else:
            l["reinsurance"] = treaty_files[l["name"]] = [{"file": deal_path, "allowance_overrides": {"fw_deal_30": [0.03]}}]
        dproj["lines_of_business"].append(l)
    if "scenarios" in dproj:
        dproj["scenarios"] = {k: (rel(f"{cfg}/projection.yaml", v) if isinstance(v, str) and v.endswith((".yaml", ".csv")) else v)
                              for k, v in dproj["scenarios"].items()}
    yaml.safe_dump(dproj, open(f"{tmp}/projection_deal.yaml", "w"), sort_keys=False)
    run(f"{tmp}/deal", projection=f"{tmp}/projection_deal.yaml")
    sums = defaultdict(float)
    for name in LINES:
        check_line(f"{tmp}/deal/{name}", name, None)
        for r in rows(f"{tmp}/deal/{name}/reinsurance_cashflows.csv"):
            if r["group"] != "ALL":
                continue
            want = (r["treaty"] == "fw_deal_30" and r["deal"] == "Check deal" and r["reinsurer"] == "Reinsurer C") or (r["treaty"] != "fw_deal_30" and r["deal"] == "" and r["reinsurer"] == "")
            if not want:
                bad += 1
                print(f"deal: {name} reinsurance_cashflows.csv labels {r['treaty']} deal {r['deal']!r} reinsurer {r['reinsurer']!r}")
            if r["treaty"] == "fw_deal_30":
                for c, v in r.items():
                    if c not in ("treaty", "deal", "form", "reinsurer", "group", "month", "period_start"):
                        sums[(r["month"], c)] += float(v)
    deal_rows = rows(f"{tmp}/deal/reinsurance_deals.csv")
    for r in deal_rows:
        if (r["deal"], r["treaty"], r["reinsurer"], r["form"], r["lines"]) != ("Check deal", "fw_deal_30", "Reinsurer C", "modco", ";".join(LINES)):
            bad += 1
            print(f"deal: reinsurance_deals.csv month {r['month']} labels {r['deal']}, {r['treaty']}, {r['reinsurer']}, {r['form']}, {r['lines']}")
        for c, v in r.items():
            if c not in ("deal", "treaty", "reinsurer", "form", "lines", "month", "period_start"):
                # Sums of two values written to 6 decimals: a unit or so of the last.
                same(f"deal reinsurance_deals {c} month {r['month']}", float(v), sums[(r["month"], c)], SUM_TOL)
    if len(deal_rows) != len({m for m, _ in sums}):
        bad += 1
        print(f"deal: {len(deal_rows)} rows in reinsurance_deals.csv, want one per month of the deal's one treaty")
    print(f"deal:      {', '.join(LINES)} naming one deal file (preneed_re with its own treaties, fda_re overriding the allowance)")

print(f"{n} values compared, worst relative difference {worst:.2e}")
known = "".join(f"; FAIL (known: {k}): {v} differences" for k, v in sorted(known_bad.items()))
print(("all agree" if bad == 0 else f"{bad} differences") + known)
sys.exit(1 if bad or known_bad else 0)
