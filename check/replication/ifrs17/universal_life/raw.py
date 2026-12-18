"""Independent calculations for the synthetic universal life audit fixture."""
from pathlib import Path
import csv, math
import yaml

NAMES = ("level", "increasing", "guaranteed")
DATES = ("2026-01-31", "2026-04-30", "2026-07-31")
COMPONENTS = ("premiums","claims","investment_component","expenses","acquisition","loans","fcf_pv","cu_future")

def monthly(annual):
    return 1 - (1-annual)**(1/12)

def raw(root, name):
    assumption = yaml.safe_load((root/f"{name}.yaml").read_text())
    policy = next(csv.DictReader((root/f"{name}.csv").open()))
    def table(ref):
        return float(next(csv.DictReader((root/ref).open()))["rate"])
    ul = assumption["universal_life"]
    return dict(policy=policy, q=table(assumption["mortality"]["table"]),
                lapse=assumption["lapse"]["rates_by_policy_year"][0],
                sc=table(ul["surrender_charge_per_1000"]["table"]),
                fee=ul["charges"]["policy_fee_monthly"],
                load=ul["charges"]["premium_load_by_policy_year"][0],
                guarantee=bool(ul.get("secondary_guarantees")),
                costs={row["counts_as"]:row["rate"] for row in assumption["expenses"]["items"]})

def project(data, elapsed=0, shock=0, lapse=None, current=None):
    p = data["policy"]
    count, av, loan, face, prem = (float(p[k]) for k in
         ("policy_count","account_value","loan_balance","face","modal_premium"))
    if current is not None:
        count, av = current
    q = monthly(data["q"]*(1+shock))
    w = monthly(data["lapse"] if lapse is None else lapse)
    out = []
    for month in range(elapsed, 11):
        end_av = max(0, av + prem*(1-data["load"])-data["fee"])
        db = max(end_av,face+end_av if p["db_option"] == "B" else face)
        death = count*q
        lapse = (count-death)*w
        mature = count-death-lapse if month==10 else 0
        cv = max(0,end_av-data["sc"]*face/1000)
        combined = death*db + lapse*cv + mature*end_av
        # The documented default starts with the account value less the
        # surrender charge at death, capped at what is paid. This check
        # does not challenge the separate maturity classification.
        ic = death*min(cv,db) + lapse*cv + mature*end_av
        # A diagnostic alternative repeats the same calculation without
        # applying the surrender charge to the death component.
        uncut = death*min(end_av,db) + lapse*cv + mature*end_av
        loans = -(death+lapse+mature)*loan
        out.append(dict(premiums=count*prem, claims=combined-ic,
                        investment_component=ic, uncut=uncut, allclaims=combined,
                        expenses=count*data["costs"]["maintenance"]/12,
                        acquisition=0,
                        loans=loans, cu_future=count*db,
                        count=count, av=av, lapse=lapse, death=death, mature=mature))
        count -= death+lapse+mature
        av = end_av
    return out

def pvs(path, rate, unit_rate, uncut=False):
    pv = dict.fromkeys(COMPONENTS,0.0)
    for m, row in enumerate(path):
        f = (1+rate)**(-(m+.5)/12)
        for k in COMPONENTS:
            if k not in ("cu_future","fcf_pv"):
                pv[k] += f*row[k]
        if uncut:
            pv["investment_component"] += f*(row["uncut"]-row["investment_component"])
            pv["claims"] -= f*(row["uncut"]-row["investment_component"])
        pv["cu_future"] += (1+unit_rate)**(-m/12)*row["cu_future"]
    pv["fcf_pv"] = sum(pv[k] for k in ("claims","investment_component","expenses","acquisition","loans"))-pv["premiums"]
    return pv
