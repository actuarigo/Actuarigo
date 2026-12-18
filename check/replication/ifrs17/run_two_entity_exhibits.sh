#!/usr/bin/env bash
set -euo pipefail
repo=${1:?pinned repository}
cli=${2:?amd64 executable}
root=${3:?empty run folder}
base=testdata/reporting/ifrs17_two_entities
dir="$root/$base"
mkdir -p "$dir"
ln -s "$repo/tables" "$root/tables"
for f in "$repo"/testdata/*; do
  [[ ${f##*/} == reporting ]] || ln -s "$f" "$root/testdata/"
done
cp -a "$repo/$base/." "$dir/"
for f in assumptions/{term,wl,spia}.yaml inforce/{life,spia}_layout.yaml reinsurance/coins_50.yaml; do
 mkdir -p "$dir/${f%/*}"
 cp "$repo/testdata/reporting/ifrs17/$f" "$dir/$f"
done
sed -n '/^const ifrsTwoProjection = `/,/^`/p' "$repo/reporting/aoc/ifrs17_two_entities_test.go" | sed '1s/^.*`//; $d' > "$dir/projection.yaml"
cd "$root"
run(){
  v=$1
  d=$2
  p=$3
  sed -i "s/^valuation_date:.*/valuation_date: $d/" "$base/projection.yaml"
  for verb in new run sign; do
    args=()
    [[ "$verb" != new ]] || args+=(-prior "$p")
    [[ "$verb" != sign ]] || args+=(-by Audit)
    "$cli" period "$verb" -model "$base/projection.yaml" -valuation "${v}_ifrs17" -date "$d" "${args[@]}"
  done
}
run dec 2026-03-31 none
if [[ ${FIRST_ONLY:-0} == 1 ]]; then exit 0; fi
cp "$base"/inforce/2026-06-30/{term,wl}.csv "$base/inforce/"
run dec 2026-06-30 2026-03-31
run mar 2026-09-30 none
run dec 2026-09-30 2026-06-30
run dec 2026-12-31 2026-09-30
run mar 2027-03-31 2026-09-30
