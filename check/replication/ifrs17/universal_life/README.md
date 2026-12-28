# Universal life raw-input check

These calculations have not been vetted. Do not rely on them for valuation reporting.

The synthetic model has one entity and three blocks, each with one cohort.
The plain level block and the increasing-death-benefit block (with policy
loans) carry a margin. A specified-premium secondary guarantee keeps the
zero-account-value block covered, with an initial loss. Three projection
months elapse between closes. The April increasing block has five more
policies than expected, and July changes annual lapse from 12% to 20%.
The current curve goes from 3% to 4% to 5% while the locked-in curve stays
flat at 3%. The risk adjustment uses a 25% mortality increase.

Build the executable on amd64. Use Python 3
with PyYAML. At the repository root:
```sh
GOARCH=amd64 go build -o /tmp/actuarigo-ifrs17-audit ./cmd/actuarigo
scripts="$PWD/check/replication/ifrs17/universal_life"
dir=$(mktemp -d)
python3 "$scripts/make.py" "$dir"
"$scripts/run.sh" /tmp/actuarigo-ifrs17-audit "$dir" none
python3 "$scripts/check.py" "$dir"
python3 "$scripts/foot.py" "$dir"
python3 "$scripts/check.py" "$dir" --before-526   # expected to fail: the gross account value as the investment component at death
```

The comparisons apply the program's investment component at death: the account value net of the surrender
charge, capped at the death benefit paid, with the rest of the death
payment a claim. `--before-526` repeats them with another split, the
gross account value capped at the death benefit, and is expected to fail
on 28 comparisons. Maturity classification is outside that test.
The raw model uses the generated in-force, assumptions and curves. No
engine output feeds the expected values.

For the actuals test, repeat on a fresh directory with `line` or `cohort`
instead of `none`, then run `check_actuals.py` with that directory, and
`check.py` with that directory, `--strict` and the same `--treatment`. Both tie for `line` and for `cohort`.
An actual investment repayment of 1,000, included in gross claims, is
supplied at the April close for the guaranteed block.

For the shared-layout test, generate another fresh fixture, point every
product to the same layout file, and run. All three closes sign, and `check.py`
gives the same result as with separate, identical layout files.
