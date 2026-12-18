"""Clean-room legacy CARVM calculation for the FDA audit fixtures."""
import argparse
import csv
import math
from functools import lru_cache
from itertools import islice
from pathlib import Path
from fixtures import CONFIG, REPO, VAL_YEAR, MONTHS, read_rows, records

ASOF = VAL_YEAR * 12 + 11
HORIZON = 360
# ACT-12 (#499) rules, on by default. The switches exist only to size each
# rule's effect in the report (--without-valuation-start, --without-income-minimum).
VALUATION_START = True
INCOME_MINIMUM = True
METADATA = "These calculations have not been vetted. Do not rely on them for valuation reporting."


def table(name, category="Mortality"):
    return {(r["sex"], int(r["attained_age"])): float(r["rate"])
            for r in read_rows(REPO / f"tables/USA_{category}" / (name+".csv"))}


IAM = "2012_iam_period_anb"
A2000 = "annuity_2000"
TABLES = {IAM: table(IAM), A2000: table(A2000)}
G2 = table("scale_g2_anb", "Improvements")
CURVE = [(int(r["time"]), float(r["5y"])) for r in
         read_rows(CONFIG / "scenarios/interest_scenarios.csv") if r["scenario"] == "1"]


def f(x, key, default=0):
    return float(x[key]) if x.get(key) not in ("", None) else default


def stamp(m):
    y, mm = divmod(ASOF + m, 12)
    return f"{y:04}-{mm+1:02}"


def issue_month(r):
    y, m = map(int, r["issue_date"].split("-")[:2])
    return y * 12 + m - 1


def charge(elapsed, design):
    k = elapsed // 12
    return design["charges"][k] if 0 <= k < len(design["charges"]) else 0.0


def contract(r):
    d = dict(band="D", term=60, table=IAM, improve=True, surr=.0425, plan_a=.05,
             charges=(.05, .04, .03, .02, .01), free=0., fee=0., floor=.01,
             market=None, mva_floor=-.10, mva_cap=.10, mva_mode="zero",
             rider=False, nf_rate=0.)
    if r["plan_code"] == "AUDIT3":
        d.update(term=36, charges=(.06,.04,.02))
        if int(r["issue_date"][:4]) < 2012:
            d.update(band="EARLY", table=A2000, improve=False, surr=.04, plan_a=.0475)
        else:
            d.update(band="LATE", surr=.0375, plan_a=.045)
    if r["plan_code"] == "AUDIT-MVA-GLWB":
        d.update(charges=(.07,.06,.05,.04,.03), free=.10, fee=60., market=.03,
                 mva_mode="favorable_cap", rider=True, nf_rate=.01)
    return d


def market_5y(month):
    for (a, x), (b, y) in zip(CURVE, CURVE[1:]):
        if month <= b:
            return x + (y-x)*max(0, month-a)/(b-a)
    return CURVE[-1][1]


def new_credit(month, d):
    return .03 if d["rider"] else max(.01, market_5y(month)-.01)


def mva(rate, left, d):
    # Product overview 3.1, "Standard": current credited and market rates over
    # the unexpired period, then apply contractual limits. AG 33 Text 2A.
    if d["market"] is None:
        return 0.
    raw = ((1+rate)/(1+d["market"])) ** (left/12) - 1
    return min(d["mva_cap"], max(d["mva_floor"], raw))


def cash(av, nf, elapsed, adjustment, d):
    # AG 33 Text 2A and US statutory step 5; FDA 3 step 8 gives the explicit weighting.
    return max(nf, 0., av*(1+(1-d["free"])*(adjustment-charge(elapsed,d))))


@lru_cache(maxsize=None)
def qannual(name, improve, sex, age, y):
    # A-820 paragraph 6 and A-821 paragraphs 13–14. US statutory table on valuation mortality
    # and starter basis select the period mortality and Scale G2 where configured.
    ending = 120 if name == IAM else 115
    if age >= ending:
        return 1.
    q = TABLES[name][sex, age]
    if improve:
        q *= (1-G2.get((sex,age),0.)) ** (y-2012)
        q = math.floor(.5+q*1_000_000)/1_000_000
    return q


@lru_cache(maxsize=None)
def annuity(name, improve, sex, age, start, rate):
    # AG 33 Text 2B and 4B; US statutory step 2 specifies annual whole life due
    # purchased on the contract basis. Both factors use the same due timing.
    value = 1.0
    sp = 1.0
    for j in range(1, 122-age):
        year = (start+12*(j-1))//12
        sp *= 1-qannual(name, improve, sex, age+j-1, year)
        if sp == 0:
            break
        value += sp/(1+rate)**j
    return value


def fallback(r, d, months):
    """Stand-in projection from stated inputs, only until reserve-free detail is supplied."""
    start = ASOF - issue_month(r) + 1
    av, nf, count = f(r,"account_value"), f(r,"minimum_cash_value"), f(r,"policy_count")
    base = 150000. if d["rider"] else 0.
    sex = {"F":"female","M":"male"}[r["sex"]]
    rate = f(r,"credited_rate")
    for m in range(months+1):
        elapsed = start+m
        if elapsed % d["term"] == 0:
            rate = new_credit(m,d)
        a = mva(rate, d["term"]-elapsed%d["term"], d)
        yield dict(month=m, account_value=av, minimum_cash_value=nf, inforce=count,
                   credited_rate=rate, mva=a, cash_value=cash(av,nf,elapsed,a,d),
                   income_base=base, income_annual=0., source="documented_input_projection")
        g = (1+rate)**(1/24)
        charge_fee = d["fee"]/12 + (.01*base/12 if d["rider"] else 0.)
        av = max(0., av*g-charge_fee)*g
        nf *= (1+d["nf_rate"])**(1/12)
        if d["rider"] and (elapsed+1)%12 == 0:
            base = max(base,av)
        annual = qannual(IAM,False,sex,int(r["issue_age"])+elapsed//12,(ASOF+m+1)//12)
        # FDA overview steps 6 and 3.2; starter competitor rate = 5y less .005.
        lapse = (.02,.03,.035,.04,.05,.15,.06,.06,.06,.06,.10,.06,.06,.06,.06,.10,.06)
        an_lapse = lapse[min(elapsed//12,len(lapse)-1)]
        dynamic = min(3.,max(.5,1+20*(market_5y(m)-.005-rate)))
        count *= ((1-annual)*(1-min(1.,an_lapse*dynamic)))**(1/12)


def guarantees(r, d, state, off_anniversary_election=False):
    m = int(state["month"])
    elapsed = ASOF - issue_month(r) + 1 + m
    sex = {"F":"female","M":"male"}[r["sex"]]
    issue_age = int(r["issue_age"])
    last = d["term"] - elapsed%d["term"]
    a0 = f(state, "account_value")
    n0 = f(state, "minimum_cash_value")
    rate = f(state,"credited_rate")
    # AG 33 Definitions 2 and Text 1/2: guaranteed paths only. The
    # documented anniversary grid uses complete policy years after a stub.
    # The separately observed payable cash value is not a stream assumption.
    adjustment = dict(zero=0., favorable_cap=d["mva_cap"], frozen=f(state,"mva"))[d["mva_mode"]]
    first = 12-elapsed%12
    points = [0] + list(range(first,first+HORIZON,12))
    issue_y = int(r["issue_date"][:4])
    start_y = elapsed//12
    age = issue_age+start_y
    end_age = 120 if d["table"] == IAM else 115
    def mortality(y):
        return qannual(d["table"],d["improve"],sex,issue_age+y,issue_y+y)
    pv_c = lambda k: (1+d["surr"])**(-k/12)
    pv_a = lambda k: (1+d["plan_a"])**(-k/12)
    survival = [1.]
    deaths = [0.]
    for previous,k in zip(points,points[1:]):
        y = (elapsed+k-1)//12
        q = mortality(y)
        stub = (k-previous)/12
        q = 1-(1-q)**stub if stub<1 else q
        deaths.append(survival[-1]*q)
        survival.append(survival[-1]*(1-q))
    original_base = f(state,"income_base",150000. if d["rider"] else 0.)
    existing_income = f(state,"income_annual")
    candidates = []
    funded_path = []
    ordinary_deaths = []
    rider_starts = []
    def roll(acc, previous, k, base, before_free=False, mode="waiting"):
        # US statutory step 1; full monthly credit precedes the contractual
        # fee. The rider does not charge after the fund is exhausted.
        for mm in range(previous,k):
            g = (1+(rate if mm<last else d["floor"]))**(1/12)
            gross = acc*g
            if mode=="waiting" and (elapsed+mm)%12==0:
                if before_free and mm>0:
                    base = max(base,max(0.,gross)/(1-d["free"]))*(1-d["free"])
                else:
                    base = max(base,gross)
            fee = .01*base/12 if d["rider"] and (gross if mode=="waiting" else acc)>0 else 0.
            acc = gross-d["fee"]/12-fee
        return max(acc,0.),base
    for partial in ([False, True] if d["free"] else [False]):
        acc,nf,base,death_pv,withdrawals = a0,n0,original_base,0.,0.
        for j,k in enumerate(points):
            if j:
                previous = points[j-1]
                acc,base = roll(acc,previous,k,base,partial)
                nf *= (1+d["nf_rate"])**((k-previous)/12)
                death_pv += max(acc,nf)*deaths[j]*pv_a(k)
            y = (elapsed+k)//12
            age_at_election = issue_age+y
            tag = "free_then_" if partial else ""
            # Actuarial Guideline 33 Text 2A and US statutory step 4: the
            # modeled bound applies throughout each renewed MVA period.
            sp = cash(acc,nf,elapsed+k,adjustment,d)*survival[j]*pv_c(k)
            if j or not partial:
                candidates.append((tag+"surrender",k,death_pv,withdrawals,sp,death_pv+withdrawals+sp))
            if ((elapsed+k)%12==0 or (off_anniversary_election and not j)) and age_at_election<=end_age and survival[j]>0:
                # AG 33 Text 2B and 4B: purchase from the fund on the
                # contract's basis, and value the whole-life due income.
                gpa = annuity(IAM,False,sex,age_at_election,(issue_y+y)*12,.015)
                va = annuity(d["table"],d["improve"],sex,age_at_election,(issue_y+y)*12,d["plan_a"])
                ap = acc*va/gpa*survival[j]*pv_a(k)
                if j or not partial:
                    candidates.append((tag+"annuitization",k,death_pv,withdrawals,ap,death_pv+withdrawals+ap))
            if not partial:
                funded_path.append(acc)
                ordinary_deaths.append(death_pv)
                # AG 33 Text 4 (an election available now is an integrated
                # benefit stream like any later one; ACT-12 group 61): an owner
                # already eligible may also start income at the valuation
                # point. The fixture has no minimum start age, so income is
                # available there. The benefit base is the in-force base:
                # the contract ratchets only on anniversaries.
                if d["rider"] and not existing_income and j==0 and survival[j]>0 \
                        and VALUATION_START:
                    rider_starts.append((j,base))
                if d["rider"] and ((not existing_income and 0<j<len(points)-1
                                     and survival[j]>0)
                                    or (existing_income and j==0)):
                    rider_starts.append((j,max(base,acc)))
            if partial and j:
                flow = d["free"]*acc
                withdrawals += flow*survival[j]*pv_c(k)
                acc -= flow
                nf = max(0.,nf-flow)
    # AG 33 Text 4 GLIB example: surrender discount for funded withdrawals
    # and Plan A for insurer income. The implemented annual grid models
    # payments after each interval, including a life-annuity tail.
    # ACT-12 group 62 (Model 805 minimum; AG 33 Text 2A death benefit): after
    # income starts, death pays the greater of the fund and the minimum cash
    # value while the fund lasts. The minimum keeps growing at its own rate,
    # each guaranteed payment cuts it dollar for dollar, and exhaustion of the
    # fund ends both.
    for start,base in rider_starts:
        payment = existing_income or .06*base
        acc,death_pv = funded_path[start],ordinary_deaths[start]
        nf = n0*(1+d["nf_rate"])**(points[start]/12)
        exhausted = False
        from_av = beyond_av = 0.
        for j in range(start+1,len(points)):
            previous,k = points[j-1],points[j]
            if j==start+1:
                acc = funded_path[j]
            else:
                acc,_ = roll(acc,previous,k,base,mode="income")
            nf *= (1+d["nf_rate"])**((k-previous)/12)
            if acc <= 0:
                exhausted = True
            benefit = 0. if exhausted else (max(acc,nf) if INCOME_MINIMUM else acc)
            death_pv += benefit*deaths[j]*pv_a(k)
            due = payment*(k-previous)/12
            funded = min(acc,due)
            acc -= funded
            nf = max(0.,nf-due)
            if acc <= 0:
                exhausted = True
            from_av += funded*survival[j]*pv_c(k)
            beyond_av += (due-funded)*survival[j]*pv_a(k)
        y = (elapsed+points[-1])//12
        if issue_age+y<=end_age and survival[-1]>0:
            tail = annuity(d["table"],d["improve"],sex,issue_age+y,(issue_y+y)*12,d["plan_a"])-1
            beyond_av += payment*tail*survival[-1]*pv_a(points[-1])
        candidates.append(("lifetime_income",points[start],death_pv,from_av,beyond_av,death_pv+from_av+beyond_av))
    payable = f(state,"cash_value")
    candidates.append(("cash_value_floor",0,0.,0.,payable,payable))
    return candidates, last, mortality(start_y)


def states(r, d, months, directory):
    base = list(fallback(r,d,months))
    if directory is None:
        return base
    opening_path = directory/"opening_nonreserve.csv"
    if opening_path.exists():
        openings = {row["id"]: row for row in read_rows(opening_path)}
        if r["id"] not in openings:
            raise ValueError(f"{r['id']} not in {opening_path}")
        opening = openings[r["id"]]
        count = f(opening,"policy_count")
        base[0].update(account_value=f(opening,"account_value_per_policy"),
                       minimum_cash_value=f(opening,"minimum_cash_value",base[0]["minimum_cash_value"]),
                       inforce=count, cash_value=f(opening,"opening_cash_value_total")/count if count else 0,
                       source="opening_nonreserve")
    detail_path = directory/(r["id"]+"_cashflows.csv")
    if not months:
        if detail_path.exists():
            with detail_path.open(newline="") as detail:
                first = next(csv.DictReader(islice(detail, 2)), {})
            if first:
                base[0]["credited_rate"] = f(first,"credited_rate",base[0]["credited_rate"])
        return base
    flows = read_rows(detail_path)
    by_month = {int(row["month"]): row for row in flows}
    for point in base:
        m = int(point["month"])
        if m == 0:
            if 1 in by_month:
                point["credited_rate"] = f(by_month[1],"credited_rate")
            continue
        if m not in by_month:
            raise ValueError(f"missing month {m} in {r['id']} non-reserve detail")
        row, following = by_month[m], by_month.get(m+1,{})
        count = f(row,"inforce_eom")
        cash_per_policy = f(row,"cash_value_per_policy_eom")
        if count and cash_per_policy:
            count = f(row,"cash_value_inforce_eom")/cash_per_policy
        av = f(row,"account_value_eom")/count if count > 0 else 0.
        av = f(row,"account_value_per_policy_eom",av)
        elapsed = ASOF - issue_month(r) + 1 + m
        if following:
            rate = f(following,"credited_rate",point["credited_rate"])
        else:
            rate = f(row,"credited_rate") if elapsed%d["term"] else point["credited_rate"]
        previous_fallback_av = point["account_value"]
        point.update(account_value=av, inforce=count, cash_value=f(row,"cash_value_per_policy_eom"),
                     credited_rate=rate, source="engine_nonreserve")
        # If next BOM publishes per-policy AV, it avoids division of tiny
        # rounded aggregate counts. BOM death benefit is that AV when there is
        # no statutory minimum on the real contract.
        if d["rider"] and count:
            point["income_base"] = f(row,"glwb_benefit_base",point["income_base"])
        elif following and count:
            point["account_value"] = f(following,"death_benefit_per_policy_bom",av)
        elif count < 1e-7 and count > 0 and not following:
            point["account_value"] = previous_fallback_av
        point["mva"] = mva(rate,d["term"]-elapsed%d["term"],d)
        for key in ("minimum_cash_value", "income_base", "income_annual"):
            if row.get(key) not in (None,""):
                point[key] = f(row,key)
    return base


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--typical-detail", type=Path)
    p.add_argument("--featured-detail", type=Path)
    p.add_argument("--starter-cohort-detail", type=Path)
    p.add_argument("--synthetic-cohort-detail", type=Path)
    p.add_argument("--out", type=Path, default=Path(__file__).resolve().parent)
    p.add_argument("--candidate-out", type=Path, help="Optional long-form combined candidate ledger")
    p.add_argument("--off-anniversary-election", action="store_true",
                   help="Diagnostic only: admit immediate annuitization between contract anniversaries")
    p.add_argument("--without-valuation-start", action="store_true",
                   help="Diagnostic only: drop the income start at the valuation point (ACT-12 group 61)")
    p.add_argument("--without-income-minimum", action="store_true",
                   help="Diagnostic only: income streams pay only the fund on death (before ACT-12 group 62)")
    args = p.parse_args()
    global VALUATION_START, INCOME_MINIMUM
    VALUATION_START = not args.without_valuation_start
    INCOME_MINIMUM = not args.without_income_minimum
    typical, featured, cohort = records()
    args.out.mkdir(parents=True,exist_ok=True)
    candidatefile = args.candidate_out
    ledger = candidatefile.open("w",newline="") if candidatefile else None
    if ledger:
        lw = csv.writer(ledger)
        lw.writerow(["case","id","valuation_month","family","months_to_election",
                     "death_pv","withdrawal_or_fund_income_pv","terminal_or_insurer_income_pv","candidate"])
    for case, cases, months in (("typical",[typical],MONTHS),("featured",[featured],MONTHS),
                                ("cohort",cohort,0)):
        with (args.out/(case+".csv")).open("w",newline="") as out:
            writer = None
            for r in cases:
                design = contract(r)
                directory = {"typical":args.typical_detail,"featured":args.featured_detail,
                             "cohort":args.starter_cohort_detail if r["plan_code"]=="SPDA7"
                             else args.synthetic_cohort_detail}[case]
                for state in states(r,design,months,directory):
                    m = int(state["month"])
                    inforce = f(state,"inforce")
                    candidates, left, q = guarantees(r,design,state,args.off_anniversary_election)
                    win = max(candidates,key=lambda c:c[-1])
                    if win[0] == "surrender" and win[1] == 0:
                        win = ("cash_value_floor",*win[1:])
                    maxima = {family: max([c[-1] for c in candidates if c[0]==family],default="")
                              for family in ("surrender","annuitization","free_then_surrender",
                                             "free_then_annuitization","lifetime_income","cash_value_floor")}
                    path = dict(id=r["id"], plan_code=r["plan_code"], issue_date=r["issue_date"],
                                issue_age=r["issue_age"], sex=r["sex"], band=design["band"],
                                month=m, valuation_month=stamp(m), input_source=state["source"],
                                mortality=design["table"], mortality_improvement="scale_g2_anb" if design["improve"] else "",
                                qx_annual=q, surrender_interest=design["surr"], plan_a_interest=design["plan_a"],
                                inforce=inforce, account_value=f(state,"account_value"),
                                credited_rate=f(state,"credited_rate"), contractual_floor=design["floor"],
                                guarantee_months=design["term"], guarantee_months_left=left,
                                guarantee_rate_basis="issue_year",
                                guaranteed_future_premiums=0, maturity_age="",
                                minimum_cash_value=f(state,"minimum_cash_value"), mva=f(state,"mva"),
                                income_base=f(state,"income_base"), **maxima,
                                reserve_per_policy=win[-1] if inforce else 0.,
                                reserve_total=win[-1]*inforce,
                                winning_stream=win[0] if inforce else "no_inforce",
                                months_to_winning_election=win[1] if inforce else "",
                                candidates="|".join(f"{c[0]}@{c[1]}:{c[-1]:.6f}" for c in candidates) if inforce else "",
                                vetting=METADATA)
                    if writer is None:
                        writer = csv.DictWriter(out,list(path))
                        writer.writeheader()
                    writer.writerow(path)
                    if ledger:
                        lw.writerows((case,r["id"],m,*c) for c in candidates)
    if ledger:
        ledger.close()


if __name__ == "__main__":
    main()
