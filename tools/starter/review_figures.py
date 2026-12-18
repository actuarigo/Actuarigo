#!/usr/bin/env python3
"""Every table of SM_review (SM3), from tools/starter/run_review.sh's results.

    python3 tools/starter/review_figures.py [LABEL] [--timings-only]

LABEL (default cpu2) names the results folder tools/perf/starter/results/review/LABEL/ whose
closes (closes/us, closes/bermuda) and unmeasured runs (figures/proj, figures/nine) sections 1-4
read; the inputs (in-force, holdings, assumptions) are read from examples/starter/model/config/.
Section 5 reads every LABEL folder there (cpu2, cpu4): each measured command's wall seconds, CPU
seconds and peak memory (measure.py), and, per close, its nodes' seconds summed by block (a node's
block: its block=, else the line its unit= or lcf/ names, else "shared"; on more than one worker
the sums exceed the wall time). The per-step breakdown is summarize.py's <label>.summary.txt.

Amounts are printed in $m. Section 4's ranges are the review's judgment of what a real block of the
kind shows (each `row` call in section 4); a value outside its range is printed FLAG.
"""
import collections
import csv
import datetime as dt
import io
import json
import os
import re
import sys
import zipfile

import yaml

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
REVIEW = os.path.join(ROOT, "tools", "perf", "starter", "results", "review")
MODEL = os.path.join(ROOT, "examples", "starter", "model", "config")
args = [a for a in sys.argv[1:] if not a.startswith("--")]
LABEL = args[0] if args else "cpu2"
R = os.path.join(REVIEW, LABEL)
US = os.path.join(R, "closes", "us", "2025-12-31.tmp")
EBS = os.path.join(R, "closes", "bermuda", "2025-12-31.tmp")
PROJ = os.path.join(R, "figures", "proj")
NINE = os.path.join(R, "figures", "nine")
VAL = dt.date(2025, 12, 31)
LINES = ["us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term", "bm_myga", "bm_fia", "bm_spia"]
FILE = {l: l.replace("bm_", "bermuda_") for l in LINES}
PER_YEAR = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}
SCEN = ["(a) base", "(b) decrease", "(c) increase", "(d) decrease then return", "(e) increase then return",
        "(f) decrease positive twist", "(g) decrease negative twist", "(h) increase positive twist",
        "(i) increase negative twist"]


def m(x):
    return f"{x / 1e6:,.2f}"


def rows(p):
    return list(csv.DictReader(l for l in open(p) if not l.startswith("#")))


def num(r, k):
    return float(r.get(k) or 0)


def table(head, body):
    print("| " + " | ".join(head) + " |")
    print("|" + "---|" * len(head))
    for b in body:
        print("| " + " | ".join(str(x) for x in b) + " |")
    print()


def scalar(path, name=None):
    d = yaml.safe_load(open(path))
    for s in d.get("scalars") or []:
        if name is None or s["name"] == name:
            return s["value"]
    return None


# ---- the inputs
inforce = {l: rows(os.path.join(MODEL, "inforce", FILE[l] + ".csv")) for l in LINES}
CLASSES = ("holdings", "mortgages", "clo", "abs")
holdings = {l: {c: rows(os.path.join(MODEL, "assets", f"{c}_{FILE[l]}.csv")) for c in CLASSES} for l in LINES}
segments = yaml.safe_load(open(os.path.join(MODEL, "segments.yaml")))["segments"]
cash = {s["name"][2:]: s.get("opening_cash") for s in segments}


def total(l, k):
    return sum(num(r, k) * (num(r, "policy_count") or 1) for r in inforce[l])


def premiums(l):
    ann = single = 0.0
    for r in inforce[l]:
        p = num(r, "modal_premium") * (num(r, "policy_count") or 1)
        if r.get("premium_mode") in PER_YEAR:
            ann += p * PER_YEAR[r["premium_mode"]]
        else:
            single += p
    return ann, single


def years_to(d):
    return (dt.date.fromisoformat(d) - VAL).days / 365.25


def bond_duration(r, i=0.04):
    """Macaulay duration at 4% of one holding's scheduled flows, an approximation: a floating-rate
    holding 0.25 years (to its next reset); a commercial mortgage loan its level monthly payments
    over amortization_months with the balloon at maturity; every other holding (bullets, sinking
    funds, tranches) a bullet paying its coupon at its frequency to its final scheduled payment
    (so a sinking fund's and a tranche's duration is overstated)."""
    if r.get("coupon_type") == "float":
        return 0.25
    end = years_to(r.get("maturity_date") or r.get("window_end_date") or r.get("legal_final_date"))
    c = num(r, "coupon_rate")
    flows = []
    if r.get("amortization_months"):
        n, mr = int(num(r, "amortization_months")), c / 12
        bal = 1.0
        pay = mr / (1 - (1 + mr) ** -n) if mr else 1 / n
        t = 1 / 12
        while t < end - 1e-9 and bal > 1e-9:
            intr = bal * mr
            flows.append((t, pay))
            bal -= pay - intr
            t += 1 / 12
        flows.append((end, bal * (1 + mr)))
    else:
        f = int(num(r, "frequency") or num(r, "payment_frequency") or 2)
        k = max(1, round(end * f))
        flows = [(end - (k - j) / f, c / f) for j in range(1, k + 1)]
        flows[-1] = (flows[-1][0], flows[-1][1] + 1)
    pv = sum(a / (1 + i) ** t for t, a in flows if t > 0)
    return sum(t * a / (1 + i) ** t for t, a in flows if t > 0) / pv


def asset_facts(l):
    """Book value, market value, the coupon weighted by book, the book-weighted years to the final
    scheduled payment (the maturity date of a bond or a mortgage loan, its balloon; the window end of
    a CLO or ABS tranche), the share floating, and the book-weighted duration (bond_duration)."""
    bv = mv = cpn = yrs = flt = dur = 0.0
    for c, rs in holdings[l].items():
        for r in rs:
            b = num(r, "book_value")
            bv += b
            mv += num(r, "market_value")
            cpn += b * num(r, "coupon_rate")
            yrs += b * years_to(r.get("maturity_date") or r.get("window_end_date") or r.get("legal_final_date"))
            dur += b * bond_duration(r)
            if r.get("coupon_type") == "float":
                flt += b
    return bv, mv, cpn / bv, yrs / bv, flt / bv, dur / bv


def file_sizes(l):
    p = os.path.join(MODEL, "inforce", FILE[l] + ".csv")
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_DEFLATED) as z:
        z.write(p, os.path.basename(p))
    return os.path.getsize(p), len(b.getvalue())


def size(n):
    return f"{n / 1e6:.2f} MB" if n >= 1e6 else f"{n / 1e3:.0f} kB"


# ---- the closes
bal = collections.defaultdict(dict)
for f in (US, EBS):
    for r in rows(os.path.join(f, "balances.run.csv")):
        bal[r["block"] or r["entity"]][r["name"]] = float(r["value"])
res = lambda f, n: os.path.join(f, "results", n + ".scalars.yaml")


def ebs(block, step):
    return bal[block].get(step, 0.0)


def scenarios(block):
    return rows(os.path.join(EBS, "results", f"ebs__bel_sba__block-{block}", "scenarios.csv"))


# ---- the projections
def agg(l, folder=PROJ):
    return [r for r in csv.DictReader(open(os.path.join(folder, l, "aggregate_cashflows.csv"))) if r["group"] == "ALL"]


def psum(l):
    return list(csv.DictReader(open(os.path.join(PROJ, l, "policy_summary.csv"))))


def duration(flows, i=0.04):
    pv = sum(c / (1 + i) ** ((t + 0.5) / 12) for t, c in enumerate(flows))
    if pv <= 0:
        return None, pv
    return sum(((t + 0.5) / 12) * c / (1 + i) ** ((t + 0.5) / 12) for t, c in enumerate(flows)) / pv, pv


def net_outflow(l):
    return [-num(r, "net_cash_flow_after_reinsurance") for r in agg(l)]


def outgo(l):
    """Benefits, expenses, commissions and hedge cost, before reinsurance: premiums less the net cash flow."""
    return [num(r, "premiums") - num(r, "net_cash_flow") for r in agg(l)]


PTS = None


def spot(t):
    global PTS
    if PTS is None:
        mk = yaml.safe_load(open(os.path.join(MODEL, "bermuda", "market.yaml")))
        rf = next(c for c in mk["curves"] if c["name"] == "rf")["values"]
        ten = lambda k: float(k[:-1]) / 12 if k.endswith("m") else float(k[:-1])
        PTS = sorted((ten(k), v) for k, v in rf.items())
    if t <= PTS[0][0]:
        return PTS[0][1]
    for (a, ra), (b, rb) in zip(PTS, PTS[1:]):
        if t <= b:
            return ra + (rb - ra) * (t - a) / (b - a)
    return PTS[-1][1]


def tenor(k):
    """A tenor (3m, 5y) in years."""
    return float(k[:-1]) / 12 if k.endswith("m") else float(k[:-1])


def month_end_after(d, m):
    """Month end d moved by m months."""
    k = d.year * 12 + d.month - 1 + m + 1
    return dt.date(k // 12, k % 12 + 1, 1) - dt.timedelta(days=1)


SPREADS = collections.defaultdict(list)
for r in rows(os.path.join(MODEL, "assets", "spreads.csv")):
    SPREADS[r["rating"]].append((float(r["years_to_maturity"]), float(r["value"])))


def spread(rating, t):
    """assets/spreads.csv's spread for rating at t years, linear between its points (the
    mortgage loans' CM1 and CM2 read A and BBB)."""
    pts = sorted(SPREADS[{"CM1": "A", "CM2": "BBB"}.get(rating, rating)])
    if t <= pts[0][0]:
        return pts[0][1]
    for (a, ra), (b, rb) in zip(pts, pts[1:]):
        if t <= b:
            return ra + (rb - ra) * (t - a) / (b - a)
    return pts[-1][1]


def market_price(r):
    """A holding's clean price per 1 of par, priced here on its own (the review's check of the
    holdings files' market values): a floating-rate holding at par; a fixed-rate one its scheduled
    flows (a bond's semi-annual coupons and its sinking fund payments, a mortgage loan's level
    payments on the amortization left and its balloon, an ABS tranche's monthly coupon and
    straight-line principal) at the Bermuda risk-free curve plus its rating's spread, both at the
    flows' principal-weighted average life, less the accrued interest."""
    if r.get("coupon_type") == "float":
        return 1.0
    c = num(r, "coupon_rate")
    fl, acc = [], 0.0
    if r.get("amortization_months"):
        orig, mat = dt.date.fromisoformat(r["origination_date"]), dt.date.fromisoformat(r["maturity_date"])
        left = int(num(r, "amortization_months")) - ((VAL.year - orig.year) * 12 + VAL.month - orig.month)
        i = c / 12
        pay = i / (1 - (1 + i) ** -left)
        bal, j = 1.0, 1
        while bal > 1e-12:
            d = month_end_after(VAL, j)
            p = bal if d >= mat else pay - bal * i
            fl.append((d, bal * i, p))
            bal -= p
            j += 1
    elif r.get("window_start_date"):
        st, en = dt.date.fromisoformat(r["window_start_date"]), dt.date.fromisoformat(r["window_end_date"])
        k0 = (st.year - VAL.year) * 12 + st.month - VAL.month
        n = (en.year - st.year) * 12 + en.month - st.month + 1
        fl = [(month_end_after(VAL, j), (1 - max(0, j - k0) / n) * c / 12, 1 / n if j >= k0 else 0.0) for j in range(1, k0 + n)]
    else:
        mat = dt.date.fromisoformat(r["maturity_date"])
        f = int(num(r, "frequency"))
        dates, d = [], mat
        while d > VAL:
            dates.append(d)
            d = month_end_after(d, -12 // f)
        dates.reverse()
        sinks = set()
        if r.get("sink_start_date"):
            s0 = dt.date.fromisoformat(r["sink_start_date"])
            sinks = {month_end_after(s0, 12 * j) for j in range(100) if month_end_after(s0, 12 * j) < mat}
        bal, step = 1.0, num(r, "sink_amount") / num(r, "par") if r.get("sink_amount") else 0.0
        for x in dates:
            p = bal if x == mat else (step if x in sinks else 0.0)
            fl.append((x, bal * c / f, p))
            bal -= p
        acc = c / f * (VAL - d).days / (dates[0] - d).days
    yr = lambda x: (x - VAL).days / 365.25
    wal = sum(yr(x) * p for x, _, p in fl) / sum(p for _, _, p in fl)
    y = spot(wal) + spread(r["rating"], wal)
    return sum((a + p) / (1 + y) ** yr(x) for x, a, p in fl) - acc


def curves():
    """How far each other risk-free curve at the valuation date is from the Bermuda one, at its
    tenors: the US market file's, the projection scenario's month 0 and the VM-20 exclusion test
    scenarios' month 0 (every scenario's US Treasury spot rate at the tenor)."""
    mk = yaml.safe_load(open(os.path.join(MODEL, "bermuda", "market.yaml")))
    rf = next(c for c in mk["curves"] if c["name"] == "rf")["values"]
    us = next(c for c in yaml.safe_load(open(os.path.join(MODEL, "us", "market.yaml")))["curves"] if c["name"] == "rf")["values"]
    out = [abs(us[k] - v) for k, v in rf.items()] + [abs(v - us[k]) for k, v in rf.items()]
    sc = [r for r in rows(os.path.join(MODEL, "scenarios", "interest_scenarios.csv")) if r["time"] == "0"]
    out += [abs(float(r[k]) - v) for r in sc for k, v in rf.items()]
    gp = next(f for f in os.listdir(os.path.join(MODEL, "us", "goes")) if f.startswith("goes_exclusion_test"))
    for r in rows(os.path.join(MODEL, "us", "goes", gp)):
        if r["TIME"] == "0":
            for k, v in rf.items():
                n = int(k[:-1])
                out.append(abs(float(r[f"US Treasury {n} {'Month' if k.endswith('m') else 'Year'} Yield - Spot"]) - v))
    return out


def hedge(k):
    """bm_fia on scenario k: the PV hedge cost, the PV hedge payoff on the projected terms only, and
    the INDEX credit of years 1 to 5. The options held at the valuation date were bought before
    it, so their cost is not in the projection; their payoff (term_in_progress_payoff) is every
    payoff in the first 12 months (a 12-month term in progress ends within them, and an option
    bought in the projection pays 12 months after it is bought), and is left out of the ratio
    (returned too, as in_progress)."""
    a = [r for r in csv.DictReader(open(os.path.join(NINE, str(k), "aggregate_cashflows.csv"))) if r["group"] == "ALL"]
    pc = pp = pin = 0.0
    for t, r in enumerate(a):
        d = (1 + spot((t + 1) / 12)) ** (-(t + 1) / 12)
        pc += num(r, "hedge_cost") * d
        if t < 12:
            pin += num(r, "hedge_payoff") * d
        else:
            pp += num(r, "hedge_payoff") * d
    av0 = sum(float(r["strategy_values"].split("|")[r["strategies"].split("|").index("INDEX")]) for r in inforce["bm_fia"])
    credit = []
    for y in range(5):
        base = av0 if y == 0 else num(a[12 * y - 1], "av_INDEX")
        credit.append(sum(num(r, "index_credit_INDEX") for r in a[12 * y:12 * y + 12]) / base)
    return pc, pp, credit, pin


def timings():
    print("## 5. Timings\n")
    for setting in sorted(os.listdir(REVIEW)):
        d = os.path.join(REVIEW, setting)
        mj = os.path.join(d, "measure.jsonl")
        if not os.path.isfile(mj):
            continue
        print(f"{setting}: " + "; ".join(open(os.path.join(d, "machine.txt")).read().splitlines()[1:5]) + "\n")
        table(["Run", "Wall s", "CPU s", "Peak GiB"],
              [(r["label"], f"{r['wall_s']:.1f}", f"{r['cpu_s']:.1f}", f"{r['peak_rss_bytes'] / 2**30:.2f}")
               for r in map(json.loads, open(mj))])
        body = []
        for f in sorted(os.listdir(d)):
            if not f.endswith(".runtime.yaml"):
                continue
            txt = open(os.path.join(d, f)).read()
            sums, cached = collections.Counter(), collections.Counter()
            for nid, state, a, b in re.findall(r"- id: (\S+)\n  state: ([^\n]+)\n(?:  start: (\S+)\n  end: (\S+)\n)?", txt):
                k = next((mm.group(1) for p in (r"block=([^/]+)", r"unit=([^/]+)", r"^lcf/([^/]+)") if (mm := re.search(p, nid))), "shared")
                if a and b:
                    sums[k] += ts(b) - ts(a)
                if state == "cached":
                    cached[k] += 1
            body.append((f[:-len(".runtime.yaml")], ", ".join(f"{k} {v:.1f}" + (f" ({cached[k]} cached)" if cached[k] else "") for k, v in sorted(sums.items()))))
        table(["Close", "Node seconds by block"], body)


def ts(s):
    s = s.replace("Z", "")
    if "." in s:
        a, b = s.split(".")
        s = a + "." + b[:6]
    return dt.datetime.fromisoformat(s).timestamp()


if "--timings-only" in sys.argv:
    timings()
    sys.exit(0)

# ---- 1. Blocks
print("## 1. Blocks\n")
reserve = {}
for l in LINES:
    reserve[l] = ebs(l, "bel") if l.startswith("bm_") else bal[l]["reserve"]
body = []
for l in LINES:
    ann, single = premiums(l)
    face = total(l, "face") if "face" in inforce[l][0] else 0
    av = total(l, "account_value") if "account_value" in inforce[l][0] else 0
    parts = []
    if face:
        parts.append(f"face {m(face)}")
    if ann:
        parts.append(f"premium {m(ann)} a year")
    if single:
        parts.append(f"single premium {m(single)}")
    if l == "bm_spia":
        parts = [f"single premium {m(total(l, 'single_premium'))}", f"payments {m(total(l, 'annuity_payment'))} a month"]
    basis = "BEL" if l.startswith("bm_") else ("VM-20" if l in ("us_ulsg", "us_term") else "legacy")
    rsv = f"{basis} {m(reserve[l])}" + (f" ({m(bal[l]['reserve_pre'])} before YRT)" if bal[l].get("reserve_pre", reserve[l]) != reserve[l] else "")
    bv = asset_facts(l)[0]
    disk, zipped = file_sizes(l)
    body.append((l, f"{len(inforce[l]):,}", "; ".join(parts), m(av) if av else "—", rsv,
                 m(bv) + (f", cash {m(cash[l])}" if cash.get(l) else ""), f"{size(disk)} / {size(zipped)}"))
table(["Block", "Records", "Face or premium", "Account value", "Reserve on its basis", "Holdings book value", "In-force file, disk / zipped"], body)

# ---- 2. Bermuda
print("## 2. Bermuda\n")
body = []
for l in ("bm_myga", "bm_fia", "bm_spia"):
    av = total(l, "account_value") if l != "bm_spia" else 0
    pay = total(l, "annuity_payment") * 12
    bind = next(r["name"] for r in scenarios(l) if r["binding"] == "1")
    ratio = f"{ebs(l, 'bel') / av:.3f}" if av else f"{ebs(l, 'bel') / pay:.1f} × a year's payments"
    body.append((l, m(av) if av else f"— (payments {m(pay)} a year)", m(ebs(l, "bel")), ratio, bind,
                 m(ebs(l, "lapc")), m(ebs(l, "rm")), m(ebs(l, "tp"))))
bm = ("bm_myga", "bm_fia", "bm_spia")
body.append(("Bermuda reinsurer", m(sum(total(l, "account_value") for l in bm[:2])), m(sum(ebs(l, "bel") for l in bm)), "", "",
             m(sum(ebs(l, "lapc") for l in bm)), m(sum(ebs(l, "rm") for l in bm)), m(sum(ebs(l, "tp") for l in bm))))
table(["Block", "Account value", "BEL", "BEL / account value", "Biting scenario", "Lapse cost", "Risk margin", "Technical provisions"], body)
loss = [(l, m(scalar(res(EBS, f"ebs__loss_up__block-{l}")) or 0), m(scalar(res(EBS, f"ebs__loss_down__block-{l}")) or 0)) for l in bm]
table(["Block", "Lapse-up loss", "Lapse-down loss"], loss)
sc = {l: scenarios(l) for l in bm}
table(["Scenario"] + list(bm), [[SCEN[i]] + [("**" + m(float(sc[l][i]["required_starting_assets"])) + "**") if sc[l][i]["binding"] == "1"
                                               else m(float(sc[l][i]["required_starting_assets"])) for l in bm] for i in range(9)])
hed = {k: hedge(k) for k in range(1, 10)}
table(["Scenario", "PV hedge cost", "PV hedge payoff, projected terms", "Payoff / cost", "PV payoff of the options held at the valuation date",
       "Credit, year 1 (the term in progress)", "Credit, year 2 (the first projected term)", "Credit, year 5"],
      [(SCEN[k - 1], m(c), m(p), f"{p / c:.3f}", m(pin), f"{cr[0]:.2%}", f"{cr[1]:.2%}", f"{cr[4]:.2%}") for k, (c, p, cr, pin) in hed.items()])

# ---- 3. US
print("## 3. US statutory\n")
body = []
for l in ("us_preneed", "us_wl", "us_fda"):
    by = collections.Counter()
    cv = 0.0
    for r in psum(l):
        y = int(r["issue_date"][:4])
        band = ("A (1989-2008)" if y <= 2008 else "B (2009-2019)" if y <= 2019 else "C (2020-)") if l == "us_wl" else r["plan_code"]
        by[band] += num(r, "opening_reserve")
        cv += num(r, "opening_cash_value_total")
    a = agg(l)
    parts = ", ".join(f"{k} {m(v)}" for k, v in sorted(by.items()))
    if l == "us_wl":
        parts += f"; deficiency reserve {m(num(a[0], 'deficiency_reserve_eom'))} at the end of month 1"
    if l == "us_fda":
        parts += f"; cash surrender value {m(cv)}, account value {m(total(l, 'account_value'))}"
    body.append((l, m(bal[l]["reserve"]), parts))
table(["Block", "Reserve", "By component"], body)
cr = {g["group"]: g for g in yaml.safe_load(open(os.path.join(US, "close_results.yaml")))["vm20_groups"]}


def vm(step, line, cat):
    v = scalar(res(US, f"us_stat__vm20.{step}__unit-{line}__{cat}"))
    return m(v) if v is not None else "not computed"


body = []
for name, fn in (("Net premium reserve, after reinsurance", lambda l, c: m(cr[f"{l}/{c}"]["net_npr"])),
                 ("Net premium reserve, before reinsurance", lambda l, c: vm("npr", l, c)),
                 ("Deterministic reserve, company strategy", lambda l, c: vm("dr", l, c)),
                 ("Deterministic reserve, alternative strategy", lambda l, c: vm("dr_alt", l, c)),
                 ("Stochastic reserve, company strategy", lambda l, c: vm("sr", l, c)),
                 ("Stochastic reserve, alternative strategy", lambda l, c: vm("sr_alt", l, c)),
                 ("Stochastic exclusion test", lambda l, c: f"{cr[f'{l}/{c}']['stochastic_test']['outcome']}: ratio {scalar(res(US, f'us_stat__vm20.set_ok__unit-{l}__{c}'), 'vm20.set_ok'):.2%} (before reinsurance {scalar(res(US, f'us_stat__vm20.set_ok_gross__unit-{l}__{c}'), 'vm20.set_ok_gross') or 0:.2%}), threshold 6%"),
                 ("Deterministic exclusion test", lambda l, c: cr[f"{l}/{c}"]["deterministic_test"]["outcome"]),
                 ("Reserve held", lambda l, c: m(bal[l]["reserve"])),
                 ("Reinsurance credit", lambda l, c: m(bal[l].get("reserve_pre", bal[l]["reserve"]) - bal[l]["reserve"]))):
    body.append((name, fn("us_ulsg", "ulsg"), fn("us_term", "term")))
table(["", "us_ulsg", "us_term"], body)
for n in yaml.safe_load(open(res(US, "us_stat__vm20.minimum")))["notes"]:
    print("- " + n)
print(f"\nUS life company: reserve {m(scalar(res(US, 'us_stat__reserve_entity__entity-us')))} after reinsurance "
      f"({m(scalar(res(US, 'us_stat__reserve_pre_entity__entity-us')))} before).\n")

# ---- 4. Does it look right
print("## 4. Does it look right\n")
asset = {l: asset_facts(l) for l in LINES}
dur = {l: duration(net_outflow(l)) for l in LINES}
gdur = {l: duration(outgo(l)) for l in LINES}
ps = {l: psum(l) for l in LINES}
cv = {l: sum(num(r, "opening_cash_value_total") for r in ps[l]) for l in LINES}
pvd = {l: sum(num(r, "pv_death_benefits") for r in ps[l]) for l in LINES}
pvp = {l: sum(num(r, "pv_premiums") for r in ps[l]) for l in LINES}
endif = {l: sum(num(r, "end_inforce") for r in ps[l]) / sum(num(r, "policy_count") or 1 for r in ps[l]) for l in LINES}
face = {l: total(l, "face") if "face" in inforce[l][0] else 0 for l in LINES}
av = {l: total(l, "account_value") if "account_value" in inforce[l][0] else 0 for l in LINES}
ass = {l: yaml.safe_load(open(os.path.join(MODEL, "assumptions", f))) for l, f in
       (("us_fda", "deferred_annuity.yaml"), ("bm_fia", "deferred_annuity.yaml"), ("bm_spia", "payout_annuity.yaml"),
        ("bm_myga", "myga.yaml"), ("us_term", "term.yaml"))}
myga_cr = sum(num(r, "credited_rate") * num(r, "account_value") for r in inforce["bm_myga"]) / av["bm_myga"]
dr_term = scalar(res(US, "us_stat__vm20.dr__unit-us_term__term"))
sr_term = scalar(res(US, "us_stat__vm20.sr__unit-us_term__term"))
npr_term = cr["us_term/term"]["net_npr"]
plt = ass["us_term"]["post_level_term"]
hp = [p / c for c, p, _, _ in hed.values()]
ecr = yaml.safe_load(open(os.path.join(MODEL, "bermuda", "valuation.yaml")))["at_close"]
ecr = next(iter(ecr.values()))["ecr"]["entities"]["bermuda"]
bel_all = sum(ebs(l, "bel") for l in bm)
# The maintenance expense items' rates (the per policy amount, a share of account value or
# premium too small to matter) and the premium tax, as numbers.
exp = lambda l: sum(v for v in [it.get("rate") for it in (ass[l].get("expenses") or {}).get("items") or []
                                if (it.get("counts_as") or "maintenance") == "maintenance"] + [(ass[l].get("expenses") or {}).get("premium_tax")]
                    if isinstance(v, (int, float)))

# (block, ratio, value text, value or None, lo, hi, range text)
R4 = []


def row(block, what, text, v, lo, hi, rng, why=""):
    """A row of section 4; why is the reason a value outside its range is expected (printed with
    its FLAG)."""
    R4.append((block, what, text, v, lo, hi, rng, why))


def pct(x):
    return f"{x:.1%}"


def yrs(x):
    return "none (net inflow)" if x is None else f"{x:.1f} y"


# The reason a block's asset/liability duration ratio may be outside its range: the annuities
# whose rate resets (set below) and universal life, the longest liability.
RESET = {"us_ulsg": "the class mix (35% of the book in mortgage loans, floaters, CLO and ABS tranches) caps the asset duration at about 15-16 years even with the bullets at 30 to 50 years (MATURITY 45 in gen_starter.py); universal life's benefits run longer"}
for l in LINES:
    bvv, mvv, cpn, mat, flt, adur = asset[l]
    d, _ = dur[l]
    g, _ = gdur[l]
    row(l, "liability duration (4%): net outflow after reinsurance / benefits and expenses alone", f"{yrs(d)} / {g:.1f} y", None, None, None, "")
    row(l, f"asset duration (4%, scheduled flows, approximate) / liability duration (benefits and expenses); asset maturity {mat:.1f} y, {flt:.0%} floating",
        f"{adur:.1f} y / {g:.1f} y = {adur / g:.2f}", adur / g, 0.8, 1.2, "0.8-1.2", lambda l=l: RESET.get(l, ""))
def guarantee_left(l):
    """Account-value-weighted years left in the credited rate's guarantee at the valuation date:
    the guarantee period in progress (us_fda: guarantee_months, renewing for as long; bm_myga:
    MYGA<n>, n years, renewing for n)."""
    tot = w = 0.0
    for r in inforce[l]:
        el = years_to(r["issue_date"]) * -1
        if l == "us_fda":
            n = ass["us_fda"]["account_value"]["crediting"]["guarantee_months"] / 12
        else:
            n = int(r["plan_code"].replace("MYGA", ""))
        left = n - el % n
        a = num(r, "account_value")
        tot += a * left
        w += a
    return tot / w


for l in ("us_fda", "bm_myga"):
    gl = guarantee_left(l)
    row(l, "asset duration / years left in the credited rate's guarantee", f"{asset[l][5]:.1f} y / {gl:.1f} y = {asset[l][5] / gl:.1f}", asset[l][5] / gl, 0.7, 1.5, "0.7-1.5")
    RESET[l] = "the credited rate resets to the market at the guarantee's end, so the assets are matched to the guarantee period in progress (the row below), not to the run-off of the flows"
row("us_preneed", "reserve / face", pct(reserve["us_preneed"] / face["us_preneed"]), reserve["us_preneed"] / face["us_preneed"], 0.55, 0.80, "55%-80% (attained age 75, mostly single pay)")
row("us_wl", "reserve per 1,000 of face", f"{1000 * reserve['us_wl'] / face['us_wl']:.0f}", 1000 * reserve["us_wl"] / face["us_wl"], 150, 350, "150-350 (attained age 59)")
gpv = duration(net_outflow("us_wl"))[1]
row("us_wl", "best estimate PV of benefits and expenses less premiums (4%) / reserve", f"{gpv / reserve['us_wl']:.2f}", gpv / reserve["us_wl"], 0.6, 1.0, "0.6-1.0")
row("us_wl", "in force at the 60-year horizon", pct(endif["us_wl"]), endif["us_wl"], 0, 0.01, "under 1%",
    "records issued at 25 in 2019 reach only 91 at the 60-year horizon; the plain run warns, and lapse_at_horizon is off")
row("us_fda", "reserve / account value", f"{reserve['us_fda'] / av['us_fda']:.3f}", reserve["us_fda"] / av["us_fda"], 0.98, 1.03, "0.98-1.03")
crd = ass["us_fda"]["account_value"]["crediting"]
fda_cr = sum(num(r, "credited_rate") * num(r, "account_value") for r in inforce["us_fda"]) / av["us_fda"]
fda_ren = spot(tenor(crd["renewal"]["tenor"])) + crd["renewal"]["spread"]
row("us_fda", "asset yield less the credited rate of the guarantee period in progress (account-value weighted)", f"{asset['us_fda'][2]:.2%} − {fda_cr:.2%} = {asset['us_fda'][2] - fda_cr:.2%}", asset["us_fda"][2] - fda_cr, 0.01, 0.025, "1%-2.5%")
row("us_fda", f"asset yield less the renewal rate at the valuation date ({crd['renewal']['tenor']} rate {crd['renewal']['spread']:+.2%})", f"{asset['us_fda'][2]:.2%} − {fda_ren:.2%} = {asset['us_fda'][2] - fda_ren:.2%}", asset["us_fda"][2] - fda_ren, 0.015, 0.025, "1.5%-2.5%")
dyn = ass["us_fda"]["lapse"].get("dynamic") or {}
row("us_fda", "dynamic lapse: change in the lapse rate per 1% the competitor's rate is above the credited rate", f"{(dyn.get('sensitivity') or 0) / 100:.0%} (competitor: {dyn.get('market_rate', {}).get('tenor', '-')} rate {dyn.get('market_rate', {}).get('spread', 0):+.2%})", (dyn.get("sensitivity") or 0) / 100, 0.1, 0.5, "10%-50%")
row("us_fda", "maintenance expense a contract a year", f"{exp('us_fda'):.0f}", exp("us_fda"), 50, 150, "50-150")
row("us_ulsg", "reserve / face", pct(reserve["us_ulsg"] / face["us_ulsg"]), reserve["us_ulsg"] / face["us_ulsg"], 0.05, 0.25, "5%-25%")
row("us_ulsg", "reserve / account value", f"{reserve['us_ulsg'] / av['us_ulsg']:.2f}", reserve["us_ulsg"] / av["us_ulsg"], 1.0, 2.0, "1.0-2.0",
    "every record is in its first six years, inside the 10-year surrender charge: the net premium reserve is held (the deterministic reserve is below it) and, for most records, is its floor, the cash surrender value (the account value less the surrender charge), so it sits under the account value; the account values are each record's premiums less its charges (gen_ulsg)")
ulc = yaml.safe_load(open(os.path.join(MODEL, "assumptions", "universal_life_base.yaml")))["universal_life"]["crediting"]
ulcr = spot(tenor(ulc["renewal"]["tenor"])) + ulc["renewal"]["spread"]
row("us_ulsg", f"asset yield less the renewal credited rate ({ulc['renewal']['tenor']} rate {ulc['renewal']['spread']:+.2%} at the valuation date; {ulc['issue']['rate']:.1%} in the first year)", f"{asset['us_ulsg'][2]:.2%} − {ulcr:.2%} = {asset['us_ulsg'][2] - ulcr:.2%}", asset["us_ulsg"][2] - ulcr, 0.01, 0.02, "1%-2%")
for l, f in (("us_wl", "whole_life.yaml"), ("us_ulsg", "universal_life_base.yaml"), ("us_term", "term_base.yaml")):
    t = os.path.basename(yaml.safe_load(open(os.path.join(MODEL, "assumptions", f)))["mortality"]["table"])
    row(l, "best estimate mortality table", t, 1 if "vbt" in t else 0, 1, 1, "an underwritten-business table (2015 VBT ships in tables/)")
w = [x for x in open(os.path.join(PROJ, "proj.log")) if "above their guaranteed maximum" in x]
row("us_ulsg", "current charges above their guaranteed maximum", w[0].split("maximum: ", 1)[1].strip() if w else "none", 1 if w else 0, 0, 0, "never")
row("us_term", "reserve / face, after YRT", f"{reserve['us_term'] / face['us_term']:.2%}", reserve["us_term"] / face["us_term"], 0.001, 0.006, "0.1%-0.6% (issued 2020-2025)")
by_plan = collections.defaultdict(lambda: [0.0, 0.0])
for r in ps["us_term"]:
    by_plan[r["plan_code"]][0] += num(r, "pv_death_benefits")
    by_plan[r["plan_code"]][1] += num(r, "pv_premiums")
for p, (dth, prm) in sorted(by_plan.items()):
    row("us_term", f"PV death benefits / PV premiums, {p}", f"{dth / prm:.2f}", dth / prm, 0.4, 0.8, "0.4-0.8")
shock = max([p[1] for p in plt.get("shock_lapse_by_jump_ratio") or []] + [plt.get("shock_lapse_max") or 0])
row("us_term", "shock lapse at the end of the level period (its maximum)", pct(shock), shock, 0.5, 0.9, "50%-90%")
row("us_term", "mortality deterioration effectiveness after the level period", pct(plt.get("deterioration_effectiveness") or 0), plt.get("deterioration_effectiveness") or 0, 0.5, 1.0, "50%-100%")
row("us_term", "deterministic reserve / net premium reserve", f"{dr_term / npr_term:.1f}", dr_term / npr_term, -3, 1.5, "usually −3 to +1.5")
if sr_term is None:
    row("us_term", "stochastic reserve / deterministic reserve", "not computed: the group passes the stochastic exclusion test", None, None, None, "0.7-1.3")
else:
    row("us_term", "stochastic reserve / deterministic reserve", f"{sr_term / dr_term:.3f}", sr_term / dr_term, 0.7, 1.3, "0.7-1.3")
for l in ("bm_myga", "bm_fia"):
    row(l, "BEL / account value", f"{ebs(l, 'bel') / av[l]:.3f}", ebs(l, "bel") / av[l], 0.90, 1.00, "0.90-1.00")
    row(l, "BEL / cash surrender value", f"{ebs(l, 'bel') / cv[l]:.3f}", ebs(l, "bel") / cv[l], 0.95, 1.05, "0.95-1.05")
row("bm_myga", "asset yield less the credited rate", f"{asset['bm_myga'][2]:.2%} − {myga_cr:.2%} = {asset['bm_myga'][2] - myga_cr:.2%}", asset["bm_myga"][2] - myga_cr, 0.01, 0.025, "1%-2.5%")
fst = {x["name"]: x for x in yaml.safe_load(open(os.path.join(MODEL, "assumptions", "indexed_annuity.yaml")))["fixed_indexed_annuity"]["strategies"]}
fb = fst["INDEX"]["renewal"]["budget"]["rate"]
fbud = spot(tenor(fb["tenor"])) + fb["spread"]
ffix = fst["FIXED"]["declared_rate_by_policy_year"][0]
fshare = sum(float(r["strategy_values"].split("|")[0]) for r in inforce["bm_fia"]) / av["bm_fia"]
fcost = fshare * fbud + (1 - fshare) * ffix
row("bm_fia", f"asset yield less the cost of crediting ({fshare:.0%} option budget {fbud:.2%}, {1 - fshare:.0%} fixed {ffix:.2%})", f"{asset['bm_fia'][2]:.2%} − {fcost:.2%} = {asset['bm_fia'][2] - fcost:.2%}", asset["bm_fia"][2] - fcost, 0.015, 0.025, "1.5%-2.5%")
row("bm_fia", "PV hedge payoff / PV hedge cost on the projected terms (the options bought in the projection), the nine scenarios", f"{min(hp):.3f}-{max(hp):.3f}", max(hp), 0.95, 1.05, "about 1 (0.95-1.05)")
row("bm_fia", "maintenance expense a contract a year", f"{exp('bm_fia'):.0f}", exp("bm_fia"), 50, 150, "50-150")
pay = total("bm_spia", "annuity_payment") * 12
row("bm_spia", "BEL / a year's payments", f"{ebs('bm_spia', 'bel') / pay:.1f}", ebs("bm_spia", "bel") / pay, 9, 14, "9-14 (attained age 75)")
row("bm_spia", "maintenance expense a contract a year", f"{exp('bm_spia'):.0f}", exp("bm_spia"), 25, 100, "25-100")
rm_all = sum(ebs(l, "rm") for l in bm)
row("Bermuda", "risk margin / BEL", pct(rm_all / bel_all), rm_all / bel_all, 0.02, 0.08, "2%-8%")
row("Bermuda", "ECR / BEL", pct(ecr / bel_all), ecr / bel_all, 0.05, 0.15, "5%-15%")
for l in ("bm_myga", "bm_fia"):
    row(l, "lapse cost / BEL", f"{ebs(l, 'lapc') / ebs(l, 'bel'):.2%}", ebs(l, "lapc") / ebs(l, "bel"), 0.002, 0.02, "0.2%-2%")
for l in LINES:
    bvv, mvv = asset[l][0], asset[l][1]
    rec = sum(market_price(r) * num(r, "par") for c in CLASSES for r in holdings[l][c])
    prs = [num(r, "market_value") / num(r, "par") for c in CLASSES for r in holdings[l][c]]
    row(l, "holdings' market value / book value; each holding repriced at the curve plus its rating's spread (assets/spreads.csv)",
        f"{mvv / bvv:.3f}; repriced {rec / bvv:.3f}; prices {min(prs):.3f}-{max(prs):.3f}, {sum(p < 0.9995 for p in prs)} below par, {sum(p > 1.0005 for p in prs)} above",
        abs(mvv - rec) / bvv, 0, 0.002, "market value within 0.2% of the repriced value")
cv_ = curves()
row("Every block", "one risk-free curve at the valuation date: the most the US curve, the projection scenario's month 0 and the VM-20 exclusion test scenarios' month 0 differ from the Bermuda curve, at its tenors",
    f"{max(cv_):.4%}", max(cv_), 0, 0.00005, "0")
order = {l: i for i, l in enumerate(LINES + ["Bermuda", "Every block"])}
body = []
for blk, what, text, v, lo, hi, rng, why in sorted(R4, key=lambda x: order[x[0]]):
    why = why() if callable(why) else why
    flag = "" if v is None or lo is None or lo <= v <= hi else "**FLAG**" + (f": {why}" if why else "")
    body.append((blk, what, text, rng, flag))
table(["Block", "Ratio", "Starter", "Real range", ""], body)
timings()
