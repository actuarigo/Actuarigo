#!/bin/sh
# Check that the starter's multi-year guaranteed annuity (bm_myga) values a surrender differently
# in each of the nine scenario-based approach scenarios (SM2a, D5): its market value adjustment
# reads the scenario's 5-year rate.
#
#   tools/starter/check_myga_mva.sh
#
# Copies examples/starter/model into a scratch folder beside it (the same depth, so the paths to
# tables/ read the same), generates the nine scenarios (generator bma_sba) from the Bermuda market
# file's risk-free curve, as the EBS close builds them, points the copy's projection at them and
# projects bm_myga on all nine (a few seconds), with monthly detail for one MYGA5 contract in its
# first policy year at the valuation date. Prints, for each scenario, that contract's surrender
# value and market value adjustment at the end of its policy year 2, and the block's adjustment and
# surrenders paid over the first seven years; FAIL and exit 1 unless the contract's surrender value
# and the block's adjustment differ in every one of the nine. Needs go, python3 and PyYAML (to read
# the market file; check_starter.sh needs it too).
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "$ROOT/examples/starter/.mva.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
cp -r "$ROOT/examples/starter/model/." "$tmp/"
c=$tmp/config
# The nine scenarios' generator config and the projection pointed at them; prints the contract
# (its ID and the projection month that ends its policy year 2).
pick=$(python3 - "$c" <<'PY'
import csv, datetime as dt, sys, yaml
c = sys.argv[1]
m = yaml.safe_load(open(f"{c}/bermuda/market.yaml"))
val = m["valuation_date"]
rf = next(x for x in m["curves"] if x["name"] == "rf")
with open(f"{c}/nine.config.yaml", "w") as f:
    f.write("format_version: 2\ngenerator: bma_sba\nmonths: 540\n")
    f.write(f"valuation_date: \"{val}\"\n")
    f.write("starting_curve:\n  values: {" + ", ".join(f"{k}: {v}" for k, v in rf["values"].items()) + "}\n")
    f.write("output:\n  interest: scenarios/nine.yaml\n")
p = open(f"{c}/projection.yaml").read()
p = p.replace("scenarios: {interest: scenarios/interest_scenarios.yaml, run: 1}", "scenarios: {interest: scenarios/nine.yaml, run: 1-9}")
open(f"{c}/projection.yaml", "w").write(p)
# The first MYGA5 contract in its first policy year at the valuation date.
for r in csv.DictReader(open(f"{c}/inforce/bermuda_myga.csv")):
    d = dt.date.fromisoformat(r["issue_date"])
    done = (val.year - d.year) * 12 + val.month - d.month + 1  # months complete at the valuation date
    if r["plan_code"] == "MYGA5" and done <= 12:
        print(r["id"], 24 - done)
        break
PY
)
id=${pick% *}
month=${pick#* }
cd "$ROOT"
go build -o "$tmp/actuarigo" ./cmd/actuarigo
cd "$c"
"$tmp/actuarigo" generate -config nine.config.yaml >/dev/null
# The projection's own file: its dates are its own (it extends the model's file changed above).
"$tmp/actuarigo" -projection projections/all_blocks.projection.yaml -lines bm_myga -detail "$id" -out "$tmp/out" -nonforfeiture none -financials none >/dev/null
python3 - "$tmp/out" "$id" "$month" <<'PY'
import csv, glob, os, sys
out, pid, month = sys.argv[1], sys.argv[2], int(sys.argv[3])
# One folder per scenario (scenario_<k>/bm_myga/): the line's monthly totals in group ALL and the
# contract's monthly detail.
mva, surr, cv, cmva = {}, {}, {}, {}
for p in glob.glob(os.path.join(out, "scenario_*", "bm_myga", "aggregate_cashflows.csv")):
    k = int(p.split(os.sep)[-3].split("_")[1])
    for r in csv.DictReader(open(p)):
        if r["group"] != "ALL" or int(r["month"]) > 84:
            continue
        mva[k] = mva.get(k, 0) + float(r["mva"] or 0)
        surr[k] = surr.get(k, 0) + float(r["surrenders"] or 0)
    for r in csv.DictReader(open(os.path.join(os.path.dirname(p), f"{pid}_cashflows.csv"))):
        if int(r["month"]) == month:
            cv[k] = float(r["cash_value_per_policy_eom"] or 0)
            cmva[k] = float(r["mva"] or 0)
print(f"contract {pid} (MYGA5), end of policy year 2 (projection month {month}); bm_myga, years 1-7")
print("scenario  surrender value per contract  adjustment on its expected surrenders  block adjustment  block surrenders")
for k in sorted(mva):
    print(f"{k:8d}  {cv.get(k, 0):28,.2f}  {cmva.get(k, 0):37,.2f}  {mva[k]:16,.2f}  {surr[k]:16,.2f}")
bad = 0
if len(cv) != 9 or len(set(round(v, 2) for v in cv.values())) != 9:
    print("FAIL the contract's surrender value does not differ in every one of the nine scenarios")
    bad = 1
if len(mva) != 9 or len(set(round(v, 2) for v in mva.values())) != 9:
    print("FAIL the block's market value adjustment does not differ in every one of the nine scenarios")
    bad = 1
if bad:
    sys.exit(1)
print("check_myga_mva: ok")
PY
