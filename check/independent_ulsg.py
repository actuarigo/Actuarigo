"""Independent check of universal life with secondary guarantees (ULSG).

Runs the Go engine on the ULSG test fixtures and recomputes every policy
month by month from the raw tables and the engine's method (secondary guarantees, on top of UL), with no code shared with the engine:
the UL account value (as check/independent_ul.py), each shadow account
(credited by policy year or from the 5y rate + 1%, the interest bonus, the
premium load, by policy year or split at the record's target premium, the
policy fee, charge per 1,000 of face, % of shadow value and COI on its own
NAR from the shadow COI table, on the shadow value floored at 0, a negative
balance's own rate, the withdrawals; rebuilt from issue or given; stopped at
0 from its guarantee's end and once the contract has gone),
the cumulative premium test with interest (minimum premium table per 1,000,
monthly accrual) and the specified premium test (rebuilt or given
openings), their minimum accruing to the guarantee's end whether or not
premiums are still payable, each guarantee's pass or fail with its duration and catch-up
rule, the test frequency, sg_status lost, no test once the contract has
gone, the lapse override while a guarantee passes, premium_pattern minimum
(the longest-lasting premium-based guarantee still alive, then the next),
the guarantee cost and the guarantee lapses (every zero-AV lapse while a
guarantee has not ended or failed for good but none holds), and the PVs. It also checks identity 5 of the spec per
policy over its whole projection: the engine's guarantee costs add up to the
fees and COI on an unlimited account value less the share of them the
account value available at the monthiversary covers, over every month a guarantee holds
the policy at 0, the months the account value runs out included.

With policy loans it rebuilds the loan (the balance at the monthiversary, the
overloan test, an overloan ending the policy whatever its guarantees, and
no new loan (none is modeled: SPEC_V14),
the collateral account credited 4%, swept up to the balance at the monthiversary as far as the fixed account
holds it) and each guarantee's loans treatment:
the test net of the balance at the monthiversary (subtract), lost for good once a loan is
outstanding (void), or ignoring it. With zero_av_charges: deficit it
rebuilds the deficit: grown at its rate from monthiversary to monthiversary, repaid first from
each premium net of its load, the charges the account value cannot cover
while held added, the cash value net of it, and when the last guarantee is
lost, paid off by the account value or the policies lapsing, at maturity
repaid from the account value the maturing policies are paid; a record lost
(sg_status lost) or with every guarantee ended before the start settles its
deficit so in the first month.

Timing (USL02_1 Phase 2): the contract's steps are at the monthiversary,
the start of the month: the premium is credited and the deductions taken,
the shadow accounts charged, the premium tests accumulated, the deficit and
the loan step taken (nothing accrues before it) on the values then, and
each is credited for the whole month from there. The exits (deaths,
surrenders, maturities) are at tau, the run's cash_flow_timing, on the
account value grown from the monthiversary to tau (the fixed account at
its rate, the collateral at its own): the death benefit and corridor, the
cash value surrendered and the maturity value read it; the deficit is the
monthiversary value and the loan balance accrues to tau; every flow is discounted at tau.

Opening and every monthly prospective reserve are direct sums of future
outgo less premiums and raw loan cash, including the month-end horizon
payment. Timing at both month boundaries and a 20% discount-rate negative
reserve case supplement the shipped variants.

Unverified combined deficit and loan fixture: ulsg_deficit_loans.yaml on
modelpoints_ulsg_deficit_loans.csv. Its seven records are SGDL_NEW, SGDL_OPEN,
SGDL_THIN, SGDL_MIN, SGDL_RATE, SGDL_RS, and SGDL_OVERLOAN. The separate
loan and deficit runs below do not cover their combined behavior.

Runs (testdata/):
  base     liability_assumptions_ulsg.yaml as shipped (scenario 1)
  annual   the same with test_frequency: annual
  rising   the same on the rising rate scenario (2 of interest_scenarios_3)
  loans    liability_assumptions_ulsg_loans.yaml on modelpoints_ulsg_loans.csv
  deficit  ulsg_deficit.yaml on modelpoints_ulsg_deficit.csv, and on modelpoints_ulsg.csv
  shadow   ulsg_shadow.yaml (a fourth tier with the shadow conventions) on modelpoints_ulsg_shadow.csv
  coi_floor the base basis with COI additives (annual, per 1 of NAR) of -0.002
           on the account value and -0.0015 on the nlg shadow account, below
           the young ages' rates: every total COI rate is floored at 0
  rated    the base basis with a COI rating (SPEC_40h; 1.5 for smokers, 1.25
           for the others, by rule), a flat extra of 2.5 per 1,000 of NAR a
           year and a COI additive of 0.0005 on the nlg shadow account, as
           pending note 40h describes them: the account value's and every
           shadow account's COI rate is (its table rate × its scalar + its
           additive) × the policy's rating + the flat extra
  base_horizon the base run with lapse_at_horizon: true: every policy in
           force at the end of the last month (those a guarantee holds at a
           zero account value too) lapses then, in lapses, paid its account
           value at the month-end (gross of the surrender charge, possibly 0)
           in surrenders, discounted a full month (v^(N/12) in the PV); the
           account value and cash value in force at the end are 0, as is
           end_inforce

Assumes the fixture bases as written below. Usage, from the repo root:
python3 check/independent_ulsg.py ."""
import csv, sys, os, subprocess, math, json, shutil
from _lib.scratch import mkdtemp
from _lib.model import engine as engine_cmd, paths as model_paths
from _lib import ulsg_raw as raw
from _lib.ulsg_raw import *
root, MODEL = model_paths()
td = MODEL
raw.configure(root, td)
_old_hook = sys.excepthook
def fail_hook(kind, value, trace):
    print(f"FAIL {value}", file=sys.stderr)
    _old_hook(kind, value, trace)
sys.excepthook = fail_hook

def unique_rows(path):
    rows = list(csv.DictReader(open(path)))
    validate_ids(rows)
    return rows

def validate_ids(rows):
    ids = [r["id"] for r in rows]
    if not rows or len(ids) != len(set(ids)) or any(not x for x in ids):
        raise AssertionError("missing or duplicate policy records")

def validate_detail(rows):
    if len(rows) != raw.N or any(int(r["month"]) != i + 1 for i, r in enumerate(rows)):
        raise AssertionError("missing, duplicate, or out-of-order monthly row")

def relative(want, have):
    want, have = float(want), float(have)
    if not math.isfinite(want) or not math.isfinite(have):
        raise AssertionError(f"nonfinite comparison: expected {want}, output {have}")
    return abs(want - have) / max(1.0, abs(want))
def compare_numeric(summary_path, detail_path, ident, rows, summary, duration,
                    excluded_detail=(), excluded_summary=()):
    """The gating comparison of physical output files against raw expectations."""
    summaries = {r["id"]: r for r in unique_rows(summary_path)}
    if ident not in summaries:
        raise AssertionError(f"{ident}: missing summary row")
    sm = summaries[ident]
    if sm.get("first_zero_av_month") == "": sm["first_zero_av_month"] = "0"
    got = list(csv.DictReader(open(detail_path)))
    validate_detail(got)
    if int(sm["duration_months_at_start"]) != duration:
        raise AssertionError(f"{ident}: wrong duration")
    detail_keys = {k for row in rows for k in row if not k.startswith("_")} - set(excluded_detail)
    summary_keys = set(summary) - set(excluded_summary)
    missing_detail = detail_keys - set(got[0])
    missing_summary = summary_keys - set(sm)
    if missing_detail or missing_summary:
        raise AssertionError(f"{ident}: missing promised columns: detail={sorted(missing_detail)}, summary={sorted(missing_summary)}")
    worst, n = {}, 0
    for expected, actual in zip(rows, got):
        for key in detail_keys:
            if key not in expected:
                continue
            want, have, tol = expected[key], actual[key], 1e-9
            diff = relative(want, have)
            if diff > tol:
                raise AssertionError(f"{ident} {key}: want {want}, got {have}, relative difference {diff:.3e} > {tol}")
            if diff > worst.get(key, 0): worst[key] = diff
            n += 1
    for key in summary_keys:
        want, have, tol = summary[key], sm[key], 1e-6
        diff = relative(want, have)
        if diff > tol:
            raise AssertionError(f"{ident} {key}: want {want}, got {have}, relative difference {diff:.3e} > {tol}")
        if diff > worst.get(key, 0): worst[key] = diff
        n += 1
    return worst, n

def mutation_probes(tmp, summary_path, detail_path, ident, rows, summary, duration,
                    excluded_detail=(), excluded_summary=()):
    """Mutate physical engine CSVs, then invoke this script's real comparator."""
    folder = f"{tmp}/probes_{ident}"; os.makedirs(folder)
    probe_summary, probe_detail = f"{folder}/summary.csv", f"{folder}/detail.csv"
    manifest = f"{folder}/expected.json"
    def rewrite(path, records, fields):
        with open(path, "w", newline="") as stream:
            writer = csv.DictWriter(stream, fieldnames=fields); writer.writeheader(); writer.writerows(records)
    for label in ("amount", "nan", "missing_row", "duplicate_row", "missing_column", "missing_summary_column"):
        shutil.copyfile(summary_path, probe_summary); shutil.copyfile(detail_path, probe_detail)
        if label in ("amount", "nan"):
            with open(probe_summary) as stream: records=list(csv.DictReader(stream))
            fields=list(records[0])
            row=next(r for r in records if r["id"]==ident)
            row["opening_reserve"] = (str(float(row["opening_reserve"])+max(1,abs(summary["opening_reserve"]))*1e-3)
                                      if label=="amount" else "nan")
            rewrite(probe_summary,records,fields)
        elif label=="missing_summary_column":
            with open(probe_summary) as stream: records=list(csv.DictReader(stream))
            fields=list(records[0]);fields.remove("opening_reserve")
            for row in records: row.pop("opening_reserve")
            rewrite(probe_summary,records,fields)
        else:
            with open(probe_detail) as stream: records=list(csv.DictReader(stream))
            fields=list(records[0])
            if label=="missing_row": records.pop()
            elif label=="duplicate_row": records.insert(0,dict(records[0]))
            else:
                fields.remove("reserve_eom")
                for row in records: row.pop("reserve_eom")
            rewrite(probe_detail,records,fields)
        with open(manifest,"w") as stream:
            json.dump(dict(summary_path=probe_summary,detail_path=probe_detail,ident=ident,
                           rows=rows,summary=summary,duration=duration,
                           excluded_detail=list(excluded_detail),excluded_summary=list(excluded_summary)),stream)
        env=dict(os.environ,AUDIT2_COMPARE_PROBE=manifest)
        p=subprocess.run([sys.executable,__file__,root,MODEL],cwd=root,env=env,capture_output=True,text=True)
        if p.returncode==0 or "FAIL" not in p.stdout+p.stderr:
            raise AssertionError(f"{label} mutation did not produce nonzero FAIL: {p.stdout} {p.stderr}")
    print("  probes: amount, NaN, missing row, duplicate row, missing detail column, missing summary column => nonzero FAIL")

if os.environ.get("AUDIT2_COMPARE_PROBE"):
    try:
        with open(os.environ["AUDIT2_COMPARE_PROBE"]) as stream: args=json.load(stream)
        compare_numeric(**args)
    except Exception as exc:
        print(f"FAIL {exc}")
        sys.exit(1)
    sys.exit(0)
# --- runs ------------------------------------------------------------------------
def fix_paths(src):
    return src.replace("../tables/", f"{root}/tables/").replace("table: ul", f"table: {td}/ul")

def run(name, basis_src, tmp, child=None, mps="modelpoints_ulsg.csv", layout="actuarigo_ulsg.yaml", tau=0.5, require_negative=False,
        scenario=1):
    """basis_src is the base fixture's text; child, a fixture extending it; scenario, the scenario of the
    projection's interest_scenarios_3 (its scenarios: block) the run runs."""
    d = f"{tmp}/{name}"; os.makedirs(d)
    open(f"{d}/base.yaml", "w").write(fix_paths(basis_src))
    basis = f"{d}/base.yaml"
    if child is not None:
        lines = [l for l in child.splitlines(keepends=True) if not l.startswith("extends:")]
        open(f"{d}/child.yaml", "w").write("extends: base.yaml\n" + fix_paths("".join(lines)))
        basis = f"{d}/child.yaml"
    b = raw.load_fixture_basis(basis, (f"{td}/interest_scenarios_3.yaml", scenario))
    b["tau"] = tau
    mps = f"{td}/{mps}"
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\ncash_flow_timing: {tau}\nhorizon_years: {N // 12}\ntime_step: monthly\n"
        f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, run: {scenario}}}\nlines_of_business:\n"
        f"  - {{name: ulsg, product: ul, inforce: {mps}, inforce_layout: {td}/inforce/{layout}, assumptions: {basis}, reserve_method: pv_cash_flows}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"FAIL {name}: the engine failed:\n{p.stderr}")
    worst, n, bad_text, negative = {}, 0, [], False
    id5_n, id5_first, id5_worst = 0, 0, 0.0
    summary_path=f"{d}/out/ulsg/policy_summary.csv"
    summary = {r["id"]: r for r in unique_rows(summary_path)}
    points = unique_rows(mps)
    if set(summary) != {r["id"] for r in points}:
        raise AssertionError(f"{name}: missing or extra policy summary row")
    held = 0
    for mp in points:
        D, rows, s, opening, status = project(b, mp)
        reserves = raw.prospective_reserves(b, rows)
        negative |= min(reserves) < -1
        s["opening_reserve"] = reserves[0]
        for r, value in zip(rows, reserves[1:]):
            r["reserve_eom"] = value
        clear_gone(rows)
        detail_path=f"{d}/out/ulsg/{mp['id']}_cashflows.csv"
        got = list(csv.DictReader(open(detail_path)))
        sm = summary[mp["id"]]
        local_worst, local_n = compare_numeric(summary_path,detail_path,mp['id'],rows,s,D)
        if name == "base" and mp == points[0]:
            mutation_probes(d,summary_path,detail_path,mp['id'],rows,s,D)
        if sm["sg_status"] != status:
            bad_text.append(f"{mp['id']}: sg_status {sm['sg_status']}, want {status}")
        for t, (r, g) in enumerate(zip(rows, got)):
            if g["holding_guarantee"] != r["_holding"]:
                bad_text.append(f"{mp['id']} month {t + 1}: holding {g['holding_guarantee']!r}, want {r['_holding']!r}")
                break
            held += r["guaranteed_zero_av_inforce"] > 0
        # identity 5: the lifetime guarantee cost (the engine's) is the
        # charges on an unlimited account value less what the account value
        # covered, over the months held at 0, the exhaustion month included
        engine = sum(float(g["guarantee_cost"]) for g in got)
        want = sum(r["_unlimited"] - r["_covered"] for r in rows if r["_held"])
        id5_n += 1
        id5_first += sum(1 for r in rows if r["_first"])
        id5_worst = max(id5_worst, abs(engine - want) / max(1.0, abs(want)))
        if abs(engine - want) > 1e-6 * max(1.0, abs(want)):
            bad_text.append(f"{mp['id']}: identity 5: lifetime guarantee cost {engine}, unlimited charges less covered {want}")
        given = [float(x) for x in sm["opening_shadow_values"].split("|")] if sm["opening_shadow_values"] else []
        if len(given) != len(opening):
            bad_text.append(f"{mp['id']}: opening shadow values {given}, want {opening}")
        for key,diff in local_worst.items(): worst[key]=max(worst.get(key,0),diff)
        n += local_n
        for want, have in zip(opening, given):
            k, tol = "opening_shadow_values", 1e-6
            diff = relative(want, have)
            if diff > tol: raise AssertionError(f"{mp['id']} opening shadow: want {want}, got {have}")
            worst[k]=max(worst.get(k,0),diff)
            n += 1
    if require_negative and not negative:
        raise AssertionError(f"{name}: negative reserve boundary disappeared")
    reserve_diff = max(worst.get(k,0) for k in ("opening_reserve", "reserve_eom"))
    print(f"{name}: {n} values compared, worst relative difference {max(worst.values()):.2e}; reserve {reserve_diff:.2e}, {held} policy-months held at a zero account value")
    print(f"  identity 5: {id5_n} policies' lifetime guarantee cost, {id5_first} held months starting with an account value (exhaustion months) included, worst relative difference {id5_worst:.2e}")
    for line in bad_text[:10]:
        print("  DIFF", line)
    return not bad_text

tmp = mkdtemp()
src = open(f"{td}/liability_assumptions_ulsg.yaml").read()
ok = run("base", src, tmp)
ok &= run("timing_start", src, tmp, tau=0.0)
ok &= run("timing_end", src, tmp, tau=1.0)
assert src.count("discount_rate: 0.05\n") == 1
ok &= run("negative", src.replace("discount_rate: 0.05\n", "discount_rate: 0.20\n"), tmp, require_negative=True)
ok &= run("base_horizon", src + "\nlapse_at_horizon: true\n", tmp)

annual = src.replace("\nuniversal_life:\n", "\nuniversal_life:\n  test_frequency: annual\n")
assert annual != src
ok &= run("annual", annual, tmp)

ok &= run("rising", src, tmp, scenario=2)

child = lambda f: open(f"{td}/{f}").read()
ok &= run("loans", child("liability_assumptions_ulsg_loans.yaml"), tmp, None, "modelpoints_ulsg_loans.csv", "actuarigo_ulsg_ext.yaml")
ok &= run("deficit", src, tmp, child("ulsg_deficit.yaml"), "modelpoints_ulsg_deficit.csv", "actuarigo_ulsg_ext.yaml")
ok &= run("deficit_all", src, tmp, child("ulsg_deficit.yaml"))
ok &= run("shadow", src, tmp, child("ulsg_shadow.yaml"), "modelpoints_ulsg_shadow.csv")
# shadow_ended: the fund guarantee ends at 60, before SGCV_NEG's start (age 64): with no opening given,
# its shadow account opens at 0, not rebuilt from issue
ended = child("ulsg_shadow.yaml")
assert ended.count("      to_age: 90\n") == 1
ok &= run("shadow_ended", src, tmp, ended.replace("      to_age: 90\n", "      to_age: 60\n"), "modelpoints_ulsg_shadow.csv")
old_ul, old_nlg = "    table: ul_coi_select_ultimate.csv\n", "      coi: {table: ulsg_coi.csv, scalar: 1.0}\n"
assert src.count(old_ul) == 1 and src.count(old_nlg) == 1
floored = src.replace(old_ul, old_ul + "    additive: -0.002\n").replace(old_nlg, "      coi: {table: ulsg_coi.csv, scalar: 1.0, additive: -0.0015}\n")
ok &= run("coi_floor", floored, tmp)
# rated: the policy's COI rating and flat extra (SPEC_40h) on the account value and the shadow accounts
rated = src.replace(old_ul, old_ul + "    rating:\n      - {smoker: smoker, value: 1.5}\n      - {value: 1.25}\n    flat_extra: 2.5\n").replace(
    old_nlg, "      coi: {table: ulsg_coi.csv, scalar: 1.0, additive: 0.0005}\n")
ok &= run("rated", rated, tmp)
print("all agree" if ok else "FAIL DIFFERENCES FOUND")
sys.exit(0 if ok else 1)
