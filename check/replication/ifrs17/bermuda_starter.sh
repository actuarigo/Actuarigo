#!/usr/bin/env bash
# Build actuarigo with GOARCH=amd64 at the pinned commit before calling:
#   bash check/replication/ifrs17/bermuda_starter.sh REPO EMPTY_WORK_DIR ACTUARIGO
# The independent valuation is bermuda_myga.py. This script only prepares
# the disposable comparison run, retaining the separate signed snapshots.
set -euo pipefail
repo=$(realpath "$1")
work=$(realpath "$2")
bin=$(realpath "$3")
[[ ! -e "$work/examples" && ! -e "$work/tables" ]] || {
  echo "Use a fresh scratch directory" >&2
  exit 2
}
proj="$work/examples/starter/model/config"
mkdir -p "$work/examples/starter"
cp -a "$repo/examples/starter/model" "$work/examples/starter/"
ln -s "$repo/tables" "$work/tables"
cp "$proj/inforce/bermuda_myga.csv" "$work/myga_december.csv"
sed -i -e '/name: bermuda_ebs/a\  - {name: bermuda_ifrs17, file: bermuda/ifrs17.yaml}' \
  -e 's/, segments: segments.yaml//' -e '/^asset_portfolios:/,$d' "$proj/projection.yaml"
sed -i -E 's/, segment: [^,]+, strategy: [^,]+//' "$proj/blocks.yaml"
cat > "$proj/bermuda/ifrs17.yaml" <<'EOF'
format_version: 1
basis: ifrs17
entities: [bermuda]
first_valuation_date: 2025-12-31
horizon_years: 45
closes: ifrs17_closes
settings:
  current_curve: rf
at_close:
  2025-12-31: {market: market.yaml}
  2026-03-31: {market: market_2026-03-31.yaml}
EOF
sed 's/valuation_date: 2025-12-31/valuation_date: 2026-03-31/' "$proj/bermuda/market.yaml" > "$proj/bermuda/market_2026-03-31.yaml"
cat > "$proj/ifrs17_dec_roll.yaml" <<'EOF'
extends: projection.yaml
valuation_date: 2025-12-31
horizon_years: 45
time_step: monthly
cash_flow_timing: 0.5
EOF
period() {
  verb=$1
  date=$2
  shift 2
  "$bin" period "$verb" -model "$proj/projection.yaml" -valuation bermuda_ifrs17 -date "$date" "$@" > "$work/$date-$verb.log" 2>&1
}
period new 2025-12-31
period run 2025-12-31
period sign 2025-12-31 -by Audit
"$bin" -projection "$proj/ifrs17_dec_roll.yaml" -financials none -nonforfeiture none \
  -lines bm_myga,bm_fia,bm_spia -roll-months 3 -out "$work/roll" > "$work/roll.log" 2>&1
for entry in 'bm_myga bermuda_myga myga_layout' 'bm_fia bermuda_fia indexed_annuity_layout' 'bm_spia bermuda_spia payout_annuity_layout'; do
  read -r line policy layout <<< "$entry"
  cp "$work/roll/rolled/$line/inforce_t3.csv" "$proj/inforce/$policy.csv"
  cp "$work/roll/rolled/$line/inforce_t3_layout.yaml" "$proj/inforce/$layout.yaml"
done
period new 2026-03-31 -prior 2025-12-31
period run 2026-03-31
period sign 2026-03-31 -by Audit
