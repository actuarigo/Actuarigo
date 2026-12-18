"""Independent check of universal life (UL).

Runs the Go engine on the UL test fixtures and recomputes every policy
month by month from the raw tables and the engine's method, with no code shared with the engine:
mortality (2015 Preneed Basic, select and ultimate, scalars by class and
smoker), lapses, the crediting rate, premiums (persistency, pay years, stop
age, premium load), the monthly deductions (policy fee, charge per 1,000 of
face, M&E, partial withdrawals (at most the cash value at the start of the
month), COI from the select and ultimate COI table on
the NAR), the death benefit options and the GPT corridor, faces cut by
withdrawals under option A, the account value running out, maturity, the
surrender charge per 1,000, expenses, commissions split at the target
premium (each payer's premium split, times the persistency), the PVs, and
opening and every monthly prospective reserve from direct raw future sums.

Timing (USL02_1 Phase 2): the contract's steps are at the monthiversary,
the start of the month: the premium is credited and the deductions taken
on the account value then, and interest credited on what is left for the
whole month. The exits (deaths, surrenders, maturities) are at tau, the
run's cash_flow_timing, on that value grown from the monthiversary to tau:
the death benefit and corridor, the cash value surrendered and the
maturity value read it; every flow is discounted at tau.

Runs include the shipped base, review and scheduled-premium records, timing
at the start and end of each month, a held stub crediting rate, the horizon
exit, seven standard collateral loan records and a supplementary
negative-reserve record. A supplementary two-year earned portfolio case
projects all 12 shipped UL records against S7 raw trading holdings and
strategy, using the documented two-pass, one-basis-point settlement rule.

Original variants:
  base    testdata/liability_assumptions_ul.yaml as shipped
  stress  the same basis with dynamic lapse, the rising rate scenario (2 of
          interest_scenarios_3), no corridor, no NAR discount and maturity
          at 95
  review  the base basis with every UL review key (SPEC_3a) away from its
          default, on testdata/modelpoints_ul_review.csv: the NAR after
          premium and charges and the % of AV charge after COI, the premium
          load split at target plus a charge per premium, COI rates
          converted at a constant force, the net cash value lapse trigger
          with a 2-month grace period (arrears, deaths less arrears), the
          charge per 1,000 on the greater of the current and issue face, and
          the surrender charge graded monthly
  bonus   testdata/ul_bonus.yaml: the base basis with an account value bonus
          (SPEC_4) of 25 bp in policy years 6-10 and 50 bp from year 11,
          credited monthly on top of the credited rate (in interest_credited,
          and its part in av_bonus: the interest less that at the credited
          rate on the same values)
  coi     the base basis with the COI table divided by 12 entered as monthly
          rates (coi.rate_basis monthly_per_1000) and a COI additive of
          0.0004: the additive is annual per 1 of NAR on every basis, so a
          monthly table's rate per 1,000 rises by 0.4 / 12
  coi_floor the base basis with a COI additive of -0.002, below the young
          ages' rates: the total COI rate is floored at 0
  base_horizon the base basis with lapse_at_horizon: true: every policy in
          force at the end of the last month lapses then, in lapses, paid its
          account value at the month-end (gross of the surrender charge) in
          surrenders, discounted a full month (v^(N/12) in the PV); the
          account value and cash value in force at the end are 0, as is
          end_inforce
  guaranteed testdata/liability_assumptions_ul_guaranteed.yaml (SPEC_36): the
          guaranteed maximum COI table and charges, as pending note 36
          describes them: each charge taken is the lesser of the current one
          and its maximum, the COI on the month's NAR (the guaranteed table
          with no scalar or additive, at its own rate basis), the others as
          rates; *_guaranteed is what the maximum charges on the same base,
          before the exhaustion cut; charges_capped is 1 in a month a current
          charge is strictly above its maximum
  guaranteed_binding the same with every maximum below the current charge,
          the guaranteed COI table given as monthly rates (the current
          table's ÷ 12 × 0.9, coi.guaranteed_rate_basis monthly_per_1000)
  rated   the guaranteed basis with a COI rating (SPEC_40h; 1.5 for
          smokers, 1.25 for the others, by rule) and a flat extra of 2.5 per
          1,000 of NAR a year, as pending note 40h describes them: every
          COI rate is (table rate × scalar + additive) × rating + flat extra,
          the guaranteed maximum's rate × rating + flat extra (no scalar or
          additive), so the cap compares the rated current COI with the rated
          maximum
  rated_monthly the same on the monthly COI table (coi.rate_basis
          monthly_per_1000, with the additive) and the monthly guaranteed
          table: the additive and the flat extra a twelfth each month

Assumes the fixture basis as written below. Usage, from the repo root:
python3 check/independent_ul.py ."""
import csv, sys, os, subprocess, math, json, shutil
from _lib.tables import decrement_rows
from _lib.scratch import mkdtemp
from _lib.model import engine as engine_cmd, paths as model_paths
from _lib import ul_raw as raw
from _lib import ulsg_raw as loan_raw
from _lib.ul_raw import *
root, MODEL = model_paths()
td = MODEL
raw.configure(root, td)
loan_raw.configure(root, td)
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

LOAN_DETAIL_EXCLUDED = frozenset({"av_exhausted", "guarantee_cost", "guarantee_cost_coi",
                                  "guarantee_cost_fees", "guarantee_lapses", "guaranteed_zero_av_inforce"})
LOAN_SUMMARY_EXCLUDED = frozenset({"first_zero_av_month", "pv_guarantee_cost"})

def compare_numeric(summary_path, detail_path, ident, rows, summary, duration,
                    excluded_detail=(), excluded_summary=(), detail_tol=1e-9, summary_tol=1e-6):
    """The gating comparison of physical output files against raw expectations."""
    summaries = {r["id"]: r for r in unique_rows(summary_path)}
    if ident not in summaries:
        raise AssertionError(f"{ident}: missing summary row")
    sm = summaries[ident]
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
            want, have, tol = expected[key], actual[key], detail_tol
            diff = relative(want, have)
            if diff > tol:
                raise AssertionError(f"{ident} {key}: want {want}, got {have}, relative difference {diff:.3e} > {tol}")
            if diff > worst.get(key, 0): worst[key] = diff
            n += 1
    for key in summary_keys:
        want, have, tol = summary[key], sm[key], summary_tol
        diff = relative(want, have)
        if diff > tol:
            raise AssertionError(f"{ident} {key}: want {want}, got {have}, relative difference {diff:.3e} > {tol}")
        if diff > worst.get(key, 0): worst[key] = diff
        n += 1
    return worst, n

def mutation_probes(tmp, summary_path, detail_path, ident, rows, summary, duration,
                    excluded_detail=(), excluded_summary=(), detail_tol=1e-9, summary_tol=1e-6):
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
                           excluded_detail=list(excluded_detail),excluded_summary=list(excluded_summary),
                           detail_tol=detail_tol,summary_tol=summary_tol),stream)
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
def run(name, basis_src, tmp, mps=f"{td}/modelpoints_ul.csv", layout=f"{td}/inforce/actuarigo_ul.yaml", tau=0.5, require_negative=False,
        scenarios=("interest_scenarios.yaml", 1)):
    """scenarios: the projection's interest rate scenario file (in the model folder) and run."""
    d = f"{tmp}/{name}"; os.makedirs(d)
    src = basis_src.replace("../tables/", f"{root}/tables/").replace("table: ul_", f"table: {td}/ul_")
    open(f"{d}/basis.yaml", "w").write(src)
    b = raw.load_fixture_basis(f"{d}/basis.yaml", (f"{td}/{scenarios[0]}", scenarios[1]))
    b["tau"] = tau
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\ncash_flow_timing: {tau}\nhorizon_years: {N // 12}\ntime_step: monthly\n"
        f"scenarios: {{interest: {td}/{scenarios[0]}, run: {scenarios[1]}}}\nlines_of_business:\n"
        f"  - {{name: ul, product: ul, inforce: {mps}, inforce_layout: {layout}, assumptions: {d}/basis.yaml, reserve_method: pv_cash_flows}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"FAIL {name}: the engine failed:\n{p.stderr}")
    worst, n, negative = {}, 0, False
    summary_path=f"{d}/out/ul/policy_summary.csv"
    summary = {r["id"]: r for r in unique_rows(summary_path)}
    points = unique_rows(mps)
    if set(summary) != {r["id"] for r in points}:
        raise AssertionError(f"{name}: missing or extra policy summary row")
    for mp in points:
        D, rows, s = project(b, mp)
        reserves = raw.prospective_reserves(b, rows)
        negative |= min(reserves) < -1
        s["opening_reserve"] = reserves[0]
        for r, value in zip(rows, reserves[1:]):
            r["reserve_eom"] = value
        clear_gone(rows)
        detail_path=f"{d}/out/ul/{mp['id']}_cashflows.csv"
        local_worst, local_n = compare_numeric(summary_path,detail_path,mp["id"],rows,s,D)
        if name == "base" and mp == points[0]:
            mutation_probes(d,summary_path,detail_path,mp["id"],rows,s,D)
        for key,diff in local_worst.items(): worst[key]=max(worst.get(key,0),diff)
        n += local_n
    if require_negative and not negative:
        raise AssertionError(f"{name}: negative reserve boundary disappeared")
    reserve_diff = max(worst.get(k,0) for k in ("opening_reserve", "reserve_eom"))
    print(f"{name}: {n} values compared, worst relative difference {max(worst.values()):.2e}; reserve {reserve_diff:.2e}")
    return True

def run_loans(tmp):
    """The seven shipped standard-collateral UL loan records, raw projected."""
    d=f"{tmp}/loans"; os.makedirs(d)
    mps=f"{td}/modelpoints_ul_loans.csv"
    basis=f"{td}/ul_loans.yaml"
    b=loan_raw.load_fixture_basis(basis,(f"{td}/interest_scenarios.yaml",1))
    open(f"{d}/projection.yaml","w").write(
        f"valuation_date: {VAL}\ncash_flow_timing: 0.5\nhorizon_years: {N//12}\ntime_step: monthly\n"
        f"scenarios: {{interest: {td}/interest_scenarios.yaml, run: 1}}\nlines_of_business:\n"
        f"  - {{name: ul, product: ul, inforce: {mps}, inforce_layout: {td}/inforce/actuarigo_ul_loans.yaml, assumptions: {basis}, reserve_method: pv_cash_flows}}\n")
    p=subprocess.run(engine_cmd(MODEL,["go","run","./cmd/actuarigo","-projection",f"{d}/projection.yaml",
                   "-financials","none","-nonforfeiture","none",
                   "-seriatim","-detail","all","-out",f"{d}/out"]),cwd=root,capture_output=True,text=True)
    if p.returncode: raise AssertionError(f"UL loans engine failed: {p.stderr}")
    points=unique_rows(mps)
    summaries={r['id']:r for r in unique_rows(f"{d}/out/ul/policy_summary.csv")}
    assert set(summaries)=={r['id'] for r in points}
    worst=0.0; reserve_worst=0.0; count=0
    for mp in points:
        duration,expected,summary,_,_=loan_raw.project(b,mp)
        reserves=loan_raw.prospective_reserves(b,expected)
        summary['opening_reserve']=reserves[0]
        for row,value in zip(expected,reserves[1:]): row['reserve_eom']=value
        loan_raw.clear_gone(expected)
        detail_path=f"{d}/out/ul/{mp['id']}_cashflows.csv"
        local, n = compare_numeric(f"{d}/out/ul/policy_summary.csv",detail_path,mp['id'],expected,summary,duration,
                                   LOAN_DETAIL_EXCLUDED,LOAN_SUMMARY_EXCLUDED)
        if mp==points[0]:
            mutation_probes(d,f"{d}/out/ul/policy_summary.csv",detail_path,mp['id'],expected,summary,duration,
                            LOAN_DETAIL_EXCLUDED,LOAN_SUMMARY_EXCLUDED)
        count+=n;worst=max(worst,*local.values());reserve_worst=max(reserve_worst,local.get('opening_reserve',0),local.get('reserve_eom',0))
    print(f"loans: {len(points)} raw records, {count} values compared, worst relative difference {worst:.2e}; reserve {reserve_worst:.2e}")
    return True

def run_earned(tmp):
    """Two-year earned-rate supplement on every shipped UL policy and raw trading holdings.

    The company pool settles on the first pass whose annual earned path moves
    at most one basis point. Financial output retains the policy projection
    made on that pass's *input* path, not the newly calculated pool path.
    """
    from _lib.asset_projection_raw import converted, rebuild, opening_book_yield
    d=f"{tmp}/earned"; os.makedirs(d)
    # The trading asset model (actuarigo upgrade's conversion of the old single asset file
    # assets/assets_trading.yaml, TD1c): the projection reads its interest rate scenarios, so the
    # basis gives none of its own (its crediting reads the earned rate, not a tenor).
    asset_model=f"{td}/asset_models/trading.yaml"; portfolio,strategy="asset_inforce_rated","assets_trading"
    asset=converted(asset_model,portfolio,strategy)
    points=unique_rows(f"{td}/modelpoints_ul.csv")
    assert len(points)==12
    src=open(f"{td}/liability_assumptions_ul.yaml").read()
    old="renewal: {tenor: 5y, scalar: 1.0, spread: -0.0125}"
    assert src.count(old)==1
    src=src.replace(old,"renewal: {earned_rate: portfolio, scalar: 1.0, spread: -0.0125}")
    src=src.replace("../tables/",f"{root}/tables/").replace("table: ul_",f"table: {td}/ul_")
    # The rebuild reads the basis on the level one-scenario file (its crediting reads the earned
    # rate, not a tenor); the engine's run reads the trading model's scenarios.
    raw_basis=f"{d}/raw_basis.yaml";open(raw_basis,"w").write(src)
    basis=f"{d}/basis.yaml";open(basis,"w").write(src)
    projection=f"{d}/projection.yaml"
    open(projection,"w").write(
        f"valuation_date: {VAL}\ncash_flow_timing: 0.5\nhorizon_years: 2\ntime_step: monthly\nextends: {asset_model}\nlines_of_business:\n"
        f"  - {{name: ul, product: ul, inforce: {td}/modelpoints_ul.csv, inforce_layout: {td}/inforce/actuarigo_ul.yaml, assumptions: {basis}, reserve_method: pv_cash_flows}}\n")
    fin=f"{d}/financials.yaml"
    open(fin,"w").write("format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 10000000\n")
    p=subprocess.run(engine_cmd(MODEL,["go","run","./cmd/actuarigo","-projection",projection,
                     "-financials",fin,"-portfolios",portfolio,"-strategy",strategy,"-nonforfeiture","none",
                     "-seriatim","-detail","all","-out",f"{d}/out"]),cwd=root,capture_output=True,text=True)
    if p.returncode: raise AssertionError(f"earned UL engine failed: {p.stderr}")
    old_n=raw.N
    try:
        raw.N=24
        b=raw.load_fixture_basis(raw_basis,(f"{td}/interest_scenarios.yaml",1))
        # The shipped trading scenario 1 is flat at five years, so the raw
        # opening book yield is the complete first-pass guess.
        curve=list(csv.DictReader(open(f"{td}/assets/interest_scenarios_trading.csv")))
        five=[float(r['5y']) for r in curve if r['scenario']=='1' and int(r['time'])<=24]
        assert five and max(five)-min(five)==0
        path=[opening_book_yield(fin,asset=asset,scenario=1)]*24
        assert all(math.isfinite(x) for x in path)
        for step in range(1,21):
            b['earned_path']=path
            projected=[]
            for mp in points:
                duration,rows,summary=raw.project(b,mp)
                reserve_path=raw.prospective_reserves(b,rows)
                projected.append((mp,duration,rows,summary,reserve_path))
            liability=[sum(rows[t]['premiums']-rows[t]['death_benefits']-rows[t]['surrenders']
                           -rows[t]['expenses']-rows[t]['commissions'] for _,_,rows,_,_ in projected)
                       for t in range(24)]
            assets,trades,_,_=rebuild(fin,asset=asset,liability_flows=liability,
                                      opening_reserve=sum(p[4][0] for p in projected),
                                      scenario=1,snapshot_months=())
            assert len(assets)==24 and trades
            next_path=[path[0]]
            for t in range(1,24):
                row=assets[t-1]
                monthly=(1+row['earned_rate'])**(1/12)-1
                assert monthly>0 and row['cash_eom']>0
                base=row['net_investment_income']/monthly
                assert math.isfinite(base) and base>0
                next_path.append((1+(row['net_investment_income']+row['realized_gains'])/base)**12-1)
            assert all(math.isfinite(x) for x in next_path)
            move=max(abs(a-c) for a,c in zip(path,next_path))
            if step>=2 and move<=0.0001: break
            path=next_path
        else: raise AssertionError("raw earned-rate solve did not settle in 20 passes")
        # The engine's published solve status is checked as output metadata;
        # it never supplies an expected credited rate or policy amount.
        solve=list(csv.DictReader(open(f"{d}/out/earned_rate_solve.csv")))
        assert len(solve)==1 and solve[0]['status']=='settled' and int(solve[0]['passes'])==step
        summaries={r['id']:r for r in unique_rows(f"{d}/out/ul/policy_summary.csv")}
        assert set(summaries)=={mp['id'] for mp in points}
        worst={};count=0;res_worst=0.0; resets=0
        for mp,duration,rows,summary,reserve_path in projected:
            summary['opening_reserve']=reserve_path[0]
            for row,value in zip(rows,reserve_path[1:]):
                row['reserve_eom']=value
                resets+=int(abs(row['credited_rate']-b['stub'][1])>1e-12)
            clear_gone(rows)
            detail=f"{d}/out/ul/{mp['id']}_cashflows.csv"
            local,n=compare_numeric(f"{d}/out/ul/policy_summary.csv",detail,mp['id'],rows,summary,duration)
            if mp==points[0]:
                mutation_probes(d,f"{d}/out/ul/policy_summary.csv",detail,mp['id'],rows,summary,duration)
            count+=n
            for key,diff in local.items(): worst[key]=max(worst.get(key,0),diff)
        assert resets>0
        res_worst=max(worst.get('opening_reserve',0),worst.get('reserve_eom',0))
        print(f"earned: {len(points)} shipped UL records, 24 months, {len(trades)} raw asset trades, "
              f"{step} raw solve passes, final path move {move:.3e}; {count} values compared, "
              f"worst relative difference {max(worst.values()):.2e}; reserve {res_worst:.2e}")
        return True
    finally:
        raw.N=old_n

tmp = mkdtemp()
src = open(f"{td}/liability_assumptions_ul.yaml").read()
ok = run("base", src, tmp)
ok &= run("timing_start", src, tmp, tau=0.0)
ok &= run("timing_end", src, tmp, tau=1.0)
ok &= run("scheduled", src, tmp, f"{td}/modelpoints_ul_sched.csv", f"{td}/inforce/actuarigo_ul_modprem.yaml")
assert src.count("    guarantee_months: 12\n") == 1
ok &= run("hold_stub", src.replace("    guarantee_months: 12\n", "    guarantee_months: 12\n    hold_stub: true\n"), tmp)
ok &= run("negative", src, tmp, f"{root}/testdata/audit2_s6a/ul_negative.csv", require_negative=True)
ok &= run("base_horizon", src + "\nlapse_at_horizon: true\n", tmp)

# stress: dynamic lapse, the rising rate scenario, no corridor, no NAR discount, maturity at 95
for old, new in [
        ("  corridor: gpt\n", "  corridor: none\n  maturity_age: 95\n"),
        ("  nar_discount_rate: 0.0025\n", "  nar_discount_rate: 0\n")]:
    assert src.count(old) == 1, old
    src = src.replace(old, new)
assert src.count("\nlapse:\n") == 1
src = src.replace("\nlapse:\n", "\nlapse:\n  dynamic:\n    market_rate: {tenor: 5y}\n    sensitivity: 5\n    floor: 0.5\n    cap: 2.5\n")
ok &= run("stress", src, tmp, scenarios=("interest_scenarios_3.yaml", 2))

# review: every UL review key away from its default (SPEC_3a)
src = open(f"{td}/liability_assumptions_ul.yaml").read()
for old, new in [
        ("  nar_on: start_of_month\n", "  nar_on: after_premium_and_charges\n  pct_of_av_on: after_premium_and_coi\n"),
        ("    premium_load_by_policy_year: [0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.04]\n",
         "    premium_load_up_to_target_by_policy_year: [0.12, 0.10]\n    premium_load_excess_by_policy_year: [0.05]\n    per_premium_charge: 2.5\n"),
        ("    pct_of_av_annual: 0.0015\n", "    pct_of_av_annual: 0.0015\n    per_1000_on: greater_of\n"),
        ("    table: ul_coi_select_ultimate.csv\n", "    table: ul_coi_select_ultimate.csv\n    rate_basis: annual_constant_force\n"),
        ("  corridor: gpt\n", "  corridor: gpt\n  lapse_trigger: net_cash_value\n  grace_period_months: 2\n  surrender_charge_grading: monthly\n")]:
    assert src.count(old) == 1, old
    src = src.replace(old, new)
ok &= run("review", src, tmp, f"{td}/modelpoints_ul_review.csv", f"{td}/inforce/actuarigo_ul_review.yaml")
# bonus: an account value bonus (SPEC_4)
ok &= run("bonus", open(f"{td}/ul_bonus.yaml").read().replace("extends: liability_assumptions_ul.yaml", f"extends: {td}/liability_assumptions_ul.yaml"),
          tmp)
# coi: the COI table as monthly rates (÷ 12), with an annual additive; coi_floor: an additive below the young ages' rates
rows = decrement_rows(f"{td}/ul_coi_select_ultimate.csv")
def write_monthly_coi(path, scale):
    with open(path, "w", newline="") as f:
        f.write("# actuarigo table: 1\n# past last column: continue_by_attained_age\n")
        writer = csv.writer(f)
        writer.writerow(["issue_age", "policy_year", "rate"])
        for age, *rates in rows[1:]:
            for year, rate in enumerate(rates, 1):
                writer.writerow([age, year, repr(float(rate) / 12 * scale)])

write_monthly_coi(f"{tmp}/coi_monthly.csv", 1.0)
src = open(f"{td}/liability_assumptions_ul.yaml").read()
old = "    table: ul_coi_select_ultimate.csv\n"
assert src.count(old) == 1, old
ok &= run("coi", src.replace(old, f"    table: {tmp}/coi_monthly.csv\n    rate_basis: monthly_per_1000\n    additive: 0.0004\n"), tmp)
ok &= run("coi_floor", src.replace(old, old + "    additive: -0.002\n"), tmp)
# guaranteed: the guaranteed maximums (SPEC_36); guaranteed_binding: every maximum below the current
# charge, the guaranteed COI table as monthly rates
fx = f"extends: {td}/liability_assumptions_ul_guaranteed.yaml\n"
ok &= run("guaranteed", fx, tmp)
write_monthly_coi(f"{tmp}/gcoi_monthly.csv", 0.9)
ok &= run("guaranteed_binding", fx + f"universal_life:\n  coi:\n    guaranteed_table: {tmp}/gcoi_monthly.csv\n    guaranteed_rate_basis: monthly_per_1000\n"
          "  charges:\n    guaranteed:\n      premium_load_by_policy_year: [0.05]\n      policy_fee_monthly: 7\n"
          "      per_1000_face_monthly_by_policy_year: [0.05]\n      pct_of_av_annual: 0.001\n", tmp)
# rated: a COI rating by rule and a flat extra on the guaranteed basis (SPEC_40h); rated_monthly: on
# the monthly tables, with an additive
rated = "universal_life:\n  coi:\n    rating:\n      - {smoker: smoker, value: 1.5}\n      - {value: 1.25}\n    flat_extra: 2.5\n"
ok &= run("rated", fx + rated, tmp)
ok &= run("rated_monthly", f"extends: {td}/liability_assumptions_ul.yaml\n" + rated + f"    table: {tmp}/coi_monthly.csv\n    rate_basis: monthly_per_1000\n"
          f"    additive: 0.0004\n    guaranteed_table: {tmp}/gcoi_monthly.csv\n", tmp)
ok &= run_loans(tmp)
ok &= run_earned(tmp)
print("all agree" if ok else "FAIL DIFFERENCES FOUND")
sys.exit(0 if ok else 1)
