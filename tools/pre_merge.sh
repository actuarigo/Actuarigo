#!/bin/sh
# The merge gate. By default it runs the checks the change needs, chosen from the diff against
# origin/main (committed, staged, unstaged, untracked) by the builder test selector, and leaves the
# rest to the hosted verification suites only where a suite's latest run on main passed recently;
# anything else runs here. Unknown paths and incomplete discovery fall back to the full plan. A
# shallow clone, or one without main, first fetches the history from origin; if it can't, the gate
# stops with an error and runs nothing. A copy without the selector runs the diff tiers (--legacy).
# Run from the repository root. Stops at the first failure. CHROME_PATH names Chrome if needed.
#
#   tools/pre_merge.sh                         # the selected checks (the default)
#   tools/pre_merge.sh --explain [--json] [--verbose] [--base REF]   # the plan and why; runs no check
#   tools/pre_merge.sh --outputs-may-move      # the change is meant to move numbers
#   tools/pre_merge.sh --base REF              # compare with REF's merge base instead of origin/main's
#   tools/pre_merge.sh --keep-going            # run every step after a failure; fail at the end
#   tools/pre_merge.sh --full [--keep-going]   # everything regardless of diff: releases, high risk
#                                              # (add --explain for its plan)
#   tools/pre_merge.sh --legacy                # the pre-ACT-133 default (diff tiers); rollback only
#
# --full is the selector's full plan, which divides the Go and browser tests into parts that each fit
# their time limit. A copy without the selector runs the whole suite as the few commands below.
#
# VERIFY_EVIDENCE=none ignores hosted results (everything deferred runs here).
set -eu

usage() {
    echo "usage: tools/pre_merge.sh [--base REF] [--outputs-may-move] [--keep-going] | --explain [--json] [--verbose] [--base REF] | --full [--keep-going] [--explain [--json] [--verbose]] | --legacy" >&2
    exit 2
}

# A copy without the selector (the public one): the default is the diff tiers.
if [ ! -f tools/test_selection/selector.py ]; then
    case "${1-}" in
        ""|--full|--legacy) ;;
        *) echo "pre_merge: test selection is not in this copy; run with no arguments or --full" >&2; exit 2 ;;
    esac
    [ $# -le 1 ] || usage
    set -- "${1:---legacy}"
elif [ "${1-}" = --full ]; then
    exec python3 -I tools/test_selection/selector.py "$@"
fi

case "${1-}" in
    --full|--legacy) [ $# -eq 1 ] || usage ;;
    --explain|--candidate|--run|--base|--outputs-may-move|--verbose|--keep-going) exec python3 -I tools/test_selection/selector.py "$@" ;;
    "") exec python3 -I tools/test_selection/selector.py --run ;;
    *) usage ;;
esac

# --full without the selector, and --legacy: the whole suite, or the old diff tiers.
# Editable path lists (extended regular expressions, repository-relative).
GUI_PATHS='^"?internal/gui/'
SWEEP_PATHS='^internal/gui/(layout(_[^/]*)?\.go|web/(kit|ui|dom|numbers|picker|editors|form|pages/doc|widgets|varies|inforcemap|tablesource|shell|layout|search)\.js|web/style\.css)"?$'
PAGE_TIMEOUT=280m
SWEEP_TIMEOUT=720m

tier=engine
if [ "$1" = --full ]; then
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
# 16m 49s alone on four CPUs (2026-12-26), over Go's default ten minutes.
GOARCH=amd64 go test -timeout 120m ./internal/drift
# SM4: the shipped starter (examples/starter/model/) opens and its projections run,
# at full size (about half a minute on two CPUs), so behind the build tag starter.
go test -count=1 -tags starter -run '^TestStarterExamplesRun$' -timeout 20m ./internal/gui
# ACT-481: its run lists, and its block solves key, every file they open.
go test -count=1 -tags starter -run '^TestStarter(RunInputs|SolvesOpenOnlyKeyedFiles)$' -timeout 20m ./internal/runner ./reporting/compile

# -parallel 4: one shared Chrome per slot. The 2026-10-30 four-core measurements
# found 6 slower (827 s vs 642 s at 4); 8 was slower again with Chrome per
# test, and two tests hit the four-minute browser limit.
# One command for the whole suite takes hours. Its parts one after another on two processors
# (2026-12-26) took 10,180 s for the pages and about 26,000 s with the sweeps; each limit
# is 1.65 times that, the spread between one runner and another.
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
