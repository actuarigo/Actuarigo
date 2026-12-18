#!/usr/bin/env bash
set -euo pipefail
here=$(cd -- "$(dirname -- "$0")" && pwd)
repo=$(cd -- "$here/../../../.." && pwd)
work=${1:?usage: capture.sh NEW_TEMP_DIRECTORY [native zero dense]}
mkdir -p "$work"
work=$(cd "$work" && pwd)
shift
if (($# == 0)); then set -- native zero dense; fi
umask 077
export PYTHONDONTWRITEBYTECODE=1
cp "$here/capture.go.txt" "$work/capture.go"
cd "$repo"
go build -o "$work/actuarigo" ./cmd/actuarigo
go build -o "$work/extract" "$work/capture.go"
for kind in "$@"; do
    dst="$work/$kind"
    if [ -e "$dst" ]; then echo "Refusing to replace $dst" >&2; exit 1; fi
    mkdir -p "$dst/examples/starter"
    cp -a "$repo/examples/starter/model" "$dst/examples/starter/"
    ln -s "$repo/tables" "$dst/tables"
    config=examples/starter/model/config
    case "$kind" in
        native) ;;
        zero) sed -i '/^replace:/a\  defaults: {method: par_decrement, rate: 0}' "$dst/$config/bermuda/rules.yaml" ;;
        dense) python "$here/dense_curve.py" "$here/rebuild.py" "$dst/$config/bermuda/market.yaml" ;;
        *) exit 2 ;;
    esac
    (
        cd "$dst"
        "$work/actuarigo" period new -model "$config/projection.yaml" -valuation bermuda_ebs -date 2025-12-31 >new.log 2>&1
        "$work/extract" "$dst" "$dst/liabilities.csv" >run.log 2>&1
    )
done
