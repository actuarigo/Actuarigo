#!/bin/sh
# The merge gate: build, unit tests, amd64 drift and the starter's run, then the browser tier selected by
# the diff against main (including staged, unstaged and untracked GUI files).
# E2E_REQUIRED=1 refuses to skip for want of Chrome; set CHROME_PATH if needed.
# Stops at the first failure. Run from the repository root.
#
#   tools/pre_merge.sh          # engine: no browser; GUI: pages; shared GUI: pages + sweeps
#   tools/pre_merge.sh --full   # everything regardless of diff; run before tagging a release
set -eu

# Editable path lists (extended regular expressions, repository-relative).
GUI_PATHS='^"?internal/gui/'
SWEEP_PATHS='^internal/gui/(layout(_[^/]*)?\.go|web/(kit|ui|widgets|varies|inforcemap|tablesource|shell|layout|search)\.js|web/style\.css)"?$'
PAGE_TIMEOUT=20m
SWEEP_TIMEOUT=85m

full=false
case "$#:$*" in
    0:) ;;
    1:--full) full=true ;;
    *) echo "usage: tools/pre_merge.sh [--full]" >&2; exit 2 ;;
esac

tier=engine
if "$full"; then
    tier=full
else
    # A checkout without main must not silently omit browser coverage.
    if git rev-parse --verify main >/dev/null 2>&1; then
        base=main
    elif git rev-parse --verify origin/main >/dev/null 2>&1; then
        base=origin/main
    else
        base=
        tier=full
        echo "pre_merge: main is unavailable; running the full browser suite"
    fi
    if [ -n "$base" ]; then
        changed=$(git -c core.quotePath=false diff --name-only --no-renames "$base" --)
        untracked=$(git -c core.quotePath=false ls-files --others --exclude-standard)
        changed="$changed
$untracked"
        if printf '%s\n' "$changed" | grep -Eq "$SWEEP_PATHS"; then
            tier=sweep
        elif printf '%s\n' "$changed" | grep -Eq "$GUI_PATHS"; then
            tier=page
        fi
    fi
fi

# American English: no British spelling in any tracked file or file name (a few seconds; exceptions
# with their reasons in tools/spelling/allow.txt). Not part of go test ./...
python3 -I tools/spelling/check.py
go build ./...
# The reporting period and analysis-of-change packages (the IFRS 17 closes
# among them) each took 15 to 26 minutes on a shared four-core machine
# (2026-12-05), and the GUI package about 25: allow well over four times the
# largest under load.
go test -timeout 120m ./...
# SPEC_G1: goldens are byte-exact on amd64 (elsewhere at 1e-12). On Apple silicon
# this also checks under Rosetta; a no-op repeat on amd64 machines.
GOARCH=amd64 go test ./internal/drift
# SM4: the shipped starter (examples/starter/model/) opens and its projections run,
# at full size (about half a minute on two CPUs), so behind the build tag starter.
go test -count=1 -tags starter -run '^TestStarterExamplesRun$' -timeout 20m ./internal/gui

# -parallel 4: one shared Chrome per slot. The 2026-10-30 four-core measurements
# found 6 slower (827 s vs 642 s at 4); 8 was slower again with Chrome per
# test, and two tests hit the four-minute browser limit.
# Re-measured 2026-11-10 on a four-core quota / 16 GiB, Go 1.27.2, Chromium 154:
# matched TB5 combined browser tier 1218.718 s before section 2.4,
# 704.309 s after. Final pages 505.805 s; independent --full
# browser 687.981 s / command wall 712.667 s.
# Timeout 20m >= 2x largest measured page browser time; 85m >= 2x
# largest measured sweep/full wall time, retaining historical baseline margins. Details: pending note E2E1.
case "$tier" in
    engine)
        echo "pre_merge: browser suite skipped: no changes under internal/gui/ against $base"
        ;;
    page)
        echo "pre_merge: page tier: internal/gui/ changed"
        E2E_REQUIRED=1 go test -count=1 -tags e2e -timeout "$PAGE_TIMEOUT" -parallel 4 ./internal/gui/e2e
        ;;
    sweep|full)
        echo "pre_merge: $tier tier: pages and product sweeps"
        E2E_REQUIRED=1 go test -count=1 -tags "e2e sweep" -timeout "$SWEEP_TIMEOUT" -parallel 4 ./internal/gui/e2e
        ;;
esac
echo "pre_merge: all clear"
