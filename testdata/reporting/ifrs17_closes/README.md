# Frozen IFRS 17 close files

TEST FIXTURE. The four files the IFRS 17 pages read from a close
(`ifrs17_statement.csv`, `ifrs17_reconciliation.csv`, `ifrs17_cohorts.csv`,
`ifrs17_disclosures.csv`), one folder per close: `<chain>/<date>/`. Every value is
made up or computed from made-up inputs.

- `starter/`: the starter model's two IFRS 17 closes (valuation `ifrs17`,
  2025-12-31, then 2026-03-31 on the March in-force files, as
  `examples/starter/model/README.txt` walks through), run from the command line
  under `GOARCH=amd64` (see "Regenerating `starter/`" below).
- `mixed/`, `payout/`, `two_entities_dec/`, `two_entities_mar/`: the closes of the
  IFRS 17 fixtures' chains as `reporting/aoc` runs them (`mixedStatements`,
  `payoutStatements`, `ifrsTwoAcceptance`). `IFRS17_CLOSES_RECORD=1 go test
  ./reporting/aoc -run TestIFRS17ReconciliationsAddDown` rewrites them.

Read by `TestIFRS17ReconciliationsAddDown` in `internal/gui` (both reconciliations,
as Results and Disclosures draw them, add from the opening to the closing in every
column; the "of which" line is in no sum) and in `reporting/aoc` (the files' rows
add down at every level).

## Regenerating `starter/`

From the repository's root, in a POSIX shell with Go and Python 3. `W` is any
empty scratch folder outside the repository; nothing in the repository is
written until the last step.

```sh
REPO=$(pwd)
W=$(mktemp -d)

# 1. The program, for amd64.
GOARCH=amd64 go build -o "$W/actuarigo" ./cmd/actuarigo

# 2. A copy of the starter model and the shared tables at the same relative
#    depth as in the repository (the model's files reach tables/ by
#    ../../../../../tables), and a home folder of its own.
mkdir -p "$W/root/examples/starter"
cp -a "$REPO/examples/starter/model" "$W/root/examples/starter/model"
cp -a "$REPO/tables" "$W/root/tables"
M="$W/root/examples/starter/model/config"
P="$M/projection.yaml"
export HOME="$W/home" XDG_CONFIG_HOME="$W/home/.config"
mkdir -p "$HOME"
cd "$M"

# 3. The 2025-12-31 close (no prior), run as the GUI's Run does (-refresh), signed.
"$W/actuarigo" period new  -model "$P" -valuation ifrs17 -date 2025-12-31
"$W/actuarigo" period run  -refresh -model "$P" -valuation ifrs17 -date 2025-12-31
"$W/actuarigo" period sign -model "$P" -valuation ifrs17 -date 2025-12-31 -by "Harness"

# 4. The Bermuda products on their March in-force files: bm_myga keeps
#    myga_layout.yaml; bm_fia and bm_spia take their _2026-03-31 layouts.
python3 - "$P" <<'PY'
import sys
p = sys.argv[1]
t = open(p).read()
edits = [
    ("inforce: inforce/bermuda_myga.csv\n", "inforce: inforce/bermuda_myga_2026-03-31.csv\n"),
    ("inforce: inforce/bermuda_fia.csv\n", "inforce: inforce/bermuda_fia_2026-03-31.csv\n"),
    ("inforce_layout: inforce/indexed_annuity_layout.yaml\n", "inforce_layout: inforce/indexed_annuity_layout_2026-03-31.yaml\n"),
    ("inforce: inforce/bermuda_spia.csv\n", "inforce: inforce/bermuda_spia_2026-03-31.csv\n"),
    ("inforce_layout: inforce/payout_annuity_layout.yaml\n", "inforce_layout: inforce/payout_annuity_layout_2026-03-31.yaml\n"),
]
for a, b in edits:
    assert t.count(a) == 1, a
    t = t.replace(a, b)
open(p, "w").write(t)
PY

# 5. The 2026-03-31 close, its prior the 2025-12-31 close (it carries the
#    December curves), run (-refresh) and signed.
"$W/actuarigo" period new  -model "$P" -valuation ifrs17 -date 2026-03-31 -prior 2025-12-31
"$W/actuarigo" period run  -refresh -model "$P" -valuation ifrs17 -date 2026-03-31
"$W/actuarigo" period sign -model "$P" -valuation ifrs17 -date 2026-03-31 -by "Harness"

# 6. The four files of each close into this folder.
for d in 2025-12-31 2026-03-31; do
  mkdir -p "$REPO/testdata/reporting/ifrs17_closes/starter/$d"
  for f in ifrs17_statement.csv ifrs17_reconciliation.csv ifrs17_cohorts.csv ifrs17_disclosures.csv; do
    cp "$M/bermuda/ifrs17/closes/$d/$f" "$REPO/testdata/reporting/ifrs17_closes/starter/$d/"
  done
done
```
