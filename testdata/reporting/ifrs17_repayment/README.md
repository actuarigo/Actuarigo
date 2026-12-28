# Investment repayments nothing forecast

TEST FIXTURE. Every value is made up. Read by `reporting/aoc/ifrs17_repayment_test.go`,
which copies a case, changes its in-force and actuals files between closes, and closes it
for real (new, run, sign).

- `whole_life/`: 100 policies issued 2026-01-01, no lapses, so no surrender is forecast. The
  April actuals include 2,000 of cash value repaid. The model of
  `check/replication/ifrs17/whole_life_cash.py --unexpected`, which works the same figures out
  apart from the program; its `--joiners` adds 30 policies issued in April.
- `universal_life/`: the guaranteed block of `check/replication/ifrs17/universal_life/`, a
  cohort with a loss component. The April actuals include 1,000 given as an investment
  component. The policies have no account value at any date, so this tests the accounting's
  mechanics only. It is no evidence that such a payment is an investment component.

`inforce/<date>.csv` are the records at each close: the first close's count carried by the
fixture's own mortality and lapses.
