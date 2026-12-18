#!/usr/bin/env bash
set -euo pipefail
bin="$1"
scripts="$(cd "$(dirname "$0")" && pwd)"
cd "$2"
prior=""
for date in 2026-01-31 2026-04-30 2026-07-31; do
  if [[ "$date" == 2026-04-30 ]]; then python3 "$scripts/prepare.py" "$PWD" 1 "${3:-none}"; fi
  if [[ "$date" == 2026-07-31 ]]; then python3 "$scripts/prepare.py" "$PWD" 2 "${3:-none}"; fi
  sed -i "s/^valuation_date:.*/valuation_date: $date/" projection.yaml
  args=()
  if [[ -n "$prior" ]]; then args=(-prior "$prior"); fi
  "$bin" period new -model projection.yaml -date "$date" -nonforfeiture none -financials none "${args[@]}"
  "$bin" period run -model projection.yaml -date "$date"
  "$bin" period sign -model projection.yaml -date "$date" -by "Independent check"
  prior="$date"
done
