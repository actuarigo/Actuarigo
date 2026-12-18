"""Create the raw input changes for a later close before signing it."""
import csv
import sys
from pathlib import Path
import yaml
from raw import NAMES, DATES, pvs, project, raw

def prepare(root, index, treatment):
    original=root/"original"
    if not original.exists():
        original.mkdir()
        for n in NAMES:
            for e in ("csv","yaml"):
                (original/f"{n}.{e}").write_bytes((root/f"{n}.{e}").read_bytes())
        for k in ("coi","mort","surrender"):
            (original/f"{k}.csv").write_bytes((root/f"{k}.csv").read_bytes())
    elapsed=3*index
    for n in NAMES:
        d=raw(original,n)
        projected=project(d)
        p=d["policy"].copy()
        p["policy_count"]=projected[elapsed]["count"] + (5 if n=="increasing" else 0)
        p["account_value"]=projected[elapsed]["av"]
        with (root/f"{n}.csv").open("w",newline="") as f:
            w=csv.DictWriter(f,fieldnames=p)
            w.writeheader()
            w.writerow(p)
        if index==2:
            f=root/f"{n}.yaml"
            doc=yaml.safe_load(f.read_text())
            doc["lapse"]["rates_by_policy_year"]=[0.2]
            f.write_text(yaml.safe_dump(doc,sort_keys=False))
    if index!=1 or treatment=="none":
        return
    expected=sum(x["allclaims"] for x in project(raw(original,"guaranteed"))[:elapsed])
    rel=f"actuals/{DATES[index]}.csv"
    (root/"actuals").mkdir(exist_ok=True)
    cohort="guaranteed/ul/2026/onerous/life_co" if treatment=="cohort" else ""
    (root/rel).write_text(f"line,cohort,item,amount\nguaranteed,{cohort},claims,{expected+1000}\nguaranteed,{cohort},investment_components,1000\n")
    path=root/"valuations/ifrs17.yaml"
    cfg=yaml.safe_load(path.read_text())
    cfg["at_close"][DATES[index]]["actuals"]="../"+rel
    path.write_text(yaml.safe_dump(cfg,sort_keys=False))

if __name__=="__main__":
    prepare(Path(sys.argv[1]),int(sys.argv[2]),sys.argv[3])
