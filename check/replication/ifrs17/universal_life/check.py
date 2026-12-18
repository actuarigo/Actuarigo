"""Check signed universal life close files against the synthetic raw inputs.

The investment component at death is the account value net of the surrender
charge, capped at the death benefit paid; the rest of the death payment is a
claim (the rule #526 implemented, audit finding 2). --before-526 compares with
the replaced split, the gross account value capped at the death benefit, as a
diagnostic. --strict also expects the April actual investment repayment on a
line-level treatment (audit finding 6, still open). The projection, raw input
reconstruction and actuarial formulas do not read any program output. Output is
read only for comparison.
"""
import argparse
import csv
from pathlib import Path
import math
import yaml

from raw import COMPONENTS, DATES, NAMES, pvs, project, raw

def rows(path):
    with path.open() as f:
        return list(csv.DictReader(x for x in f if not x.startswith("#")))

def check(root, strict, treatment, before_526=False):
    source = root/"original" if (root/"original").exists() else root
    data = {name:raw(source,name) for name in NAMES}
    dates = [date for date in DATES if (root/"valuations/closes"/date/"SIGNED").exists()]
    assert dates, "no signed close"
    prev = {}
    outcomes = []
    for idx,date in enumerate(dates):
        close = root/"valuations/closes"/date
        rate = yaml.safe_load((root/f"market/{date}.yaml").read_text())["curves"][0]["values"]["1m"]
        label = dict.fromkeys(NAMES)
        for r in rows(close/"groups.csv"):
            if r.get("line") in label:
                label[r["line"]] = r.get("group", r.get("unit", r.get("cohort")))
        def scalar(step,name,part=None):
            node = f"ifrs17/{step}/unit={label[name]}"
            if part:
                node += "/"+part
            filename = node.replace("/","__").replace("=","-")+".scalars.yaml"
            value = yaml.safe_load((close/"results"/filename).read_text())
            assert value["node"] == node and len(value["scalars"])==1, value
            return float(value["scalars"][0]["value"])
        def eq(item, want, got, note=""):
            got=float(got)
            tie = math.isclose(want,got,rel_tol=1e-10,abs_tol=0.000001)
            print(f"{date:10} {name:10} {item:37} {want:16.6f} {got:16.6f} {got-want:16.6f} {'TIE' if tie else 'DIFF'} {note}")
            outcomes.append(tie)
        for name in NAMES:
            d=data[name]
            m=3*idx
            start = project(d)[m]
            state = (start["count"]+(5 if idx and name=="increasing" else 0),start["av"])
            lapse = .20 if idx==2 else d["lapse"]
            base = project(d,m,lapse=lapse,current=state)
            shock = project(d,m,shock=.25,lapse=lapse,current=state)
            locked=.03
            C = pvs(base,rate,rate,uncut=before_526)
            L = pvs(base,locked,locked,uncut=before_526)
            ra = max(0,pvs(shock,rate,rate)["fcf_pv"]-C["fcf_pv"])
            for curve,expected in (("fcf_current",C),("fcf_locked",L)):
                for part in COMPONENTS:
                    eq(curve+"."+part,expected[part],scalar(curve,name,part))
            eq("risk adjustment",ra,scalar("ra",name))
            if idx==0:
                x=C["fcf_pv"]+ra-float(d["policy"]["premiums_paid"])*float(d["policy"]["policy_count"])
                csm, lc = max(0,-x), max(0,x)
                acq, rev = L["acquisition"], 0
                expected_cohort = "onerous" if C["fcf_pv"]-float(d["policy"]["premiums_paid"])*float(d["policy"]["policy_count"])>0 else "other"
                if expected_cohort not in label[name]:
                    raise AssertionError((label, expected_cohort))
            else:
                old = prev[name]
                prev_rate = old["rate"]
                old_lapse = d["lapse"]
                expected_state = old["flow"][3]["count"], old["flow"][3]["av"]
                def future(at_state, lapse_assumed):
                    nominal=project(d,m,lapse=lapse_assumed,current=at_state)
                    adverse=project(d,m,shock=.25,lapse=lapse_assumed,current=at_state)
                    F=pvs(nominal,locked,locked)["fcf_pv"]
                    RA=max(0,pvs(adverse,prev_rate,prev_rate)["fcf_pv"]-pvs(nominal,prev_rate,prev_rate)["fcf_pv"])
                    return F, RA
                fe,re=future(expected_state,old_lapse)
                fx,rx=future(state,old_lapse)
                fn,rn=future(state,lapse)
                exp=fe+re-fx-rx
                nec=fx+rx-fn-rn
                acc=old["csm"]*((1+locked)**(3/12)-1)
                ice=-1000 if name=="guaranteed" and idx==1 and (strict and treatment!="none" or treatment=="cohort") else 0
                total=exp+nec+ice
                csm,lc=old["csm"]+acc,old["lc"]
                if total>=0:
                    revlc=min(lc,total)
                    lc-=revlc
                    csm+=total-revlc
                else:
                    drop=min(csm,-total)
                    csm-=drop
                    lc+=-total-drop
                provided = sum(r["cu_future"] for r in old["flow"][:3])
                expected_ce = sum(r["allclaims"]-r["uncut" if before_526 else "investment_component"]+r["expenses"] for r in old["flow"][:3])
                denom = old["ce"]+old["ra"]
                allocexp = expected_ce+old["ra"]-re
                alloc = min(lc,max(0,old["lc"]/denom*allocexp)) if old["lc"]>0 and denom else 0
                lc-=alloc
                fraction=provided/(provided+L["cu_future"])
                release=csm*fraction
                csm-=release
                rec=old["acq"]*fraction
                acq=old["acq"]-rec
                rev=expected_ce+old["ra"]-re-(ra-rn)-alloc+release+rec
                for part,value in (("accretion",acc),("experience",exp),("non_economic",nec),
                                   ("investment_component_experience",ice),("release",release),("lc_allocation",alloc)):
                    eq(part,value,scalar("csm",name,part))
            eq("closing CSM",csm,scalar("csm",name))
            eq("closing loss component",lc,scalar("csm",name,"loss_component"))
            cohort = next(r for r in rows(close/"ifrs17_cohorts.csv") if r["block"]==name and not r.get("held","").lower()=="true")
            eq("insurance revenue",rev,cohort["insurance_revenue"])
            eq("remaining coverage",C["fcf_pv"]+ra+csm,cohort["lrc"])
            assert float(cohort["csm"])*float(cohort["loss_component"])==0, cohort
            prev[name]=dict(flow=base,rate=rate,ra=ra,csm=csm,lc=lc,acq=acq,ce=L["claims"]+L["expenses"])
    print(f"{sum(outcomes)} of {len(outcomes)} comparisons tied")
    return all(outcomes)

if __name__ == "__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("root",type=Path)
    p.add_argument("--strict",action="store_true")
    p.add_argument("--treatment",choices=("none","line","cohort"),default="none")
    p.add_argument("--before-526",action="store_true",help="diagnostic: the replaced death split")
    opt=p.parse_args()
    raise SystemExit(not check(opt.root,opt.strict,opt.treatment,opt.before_526))
