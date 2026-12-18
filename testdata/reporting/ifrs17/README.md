# Synthetic IFRS 17 fixture

Unvetted, not IFRS 17 financial statements. Every input here is synthetic: made
up for the tests, not assumptions of any company or any basis. The projection
runs 15 years to keep the suite's time down.

- One entity, `ifrs_co` (year end 12-31), and two blocks: `general` pools the
  lines `term`, `wl` and `spia`; `deal_t` holds `term_coins`, a term line under
  a 50% coinsurance treaty (`reinsurance/coins_50.yaml`). Until the reinsurance
  held is measured its records are measured gross, as every issued group is.
- `inforce/*.csv` are the in-force files at the first close (2026-01-31):
  a few dozen records each, issued 2022 to January 2026.
  `inforce/2026-04-30/*.csv` add the records issued February to April 2026:
  an in-force record issued after a close's valuation date is rejected, so a
  later test points the second close at these files to have contracts
  initially recognized in the period.
- `market/` holds the curves files at the four month ends (2026-01-31,
  2026-04-30, 2026-07-31, 2026-10-31), each with two curves, `ifrs_rf` and
  `other`.
- `valuations/ifrs17.yaml`: the IFRS 17 basis on the current curve `ifrs_rf`;
  its `ifrs17:` key gives the line `term` a portfolio name and leaves every
  other key blank (the statements' tests add `spia: {finance_income: oci}`).
- `payout/` is the payout case: its own model with one line `spia` of plain
  fixed single life annuities (no certain period, no refund, no increase, no
  treaty), 36 records all issued during January 2026 with their single
  premiums in the premiums paid field (total 3,107,520.00), on the same curves
  files, with every blank left blank but the current curve. Its projection
  runs 45 years so that almost no annuitant is left at the end. Every later
  hand calculation is done on it first.
- `payout/actuals/<close>.csv` are the actual amounts at each close (the
  January single premiums and acquisition costs at 2026-01-31; the payments
  made at the two later closes). The valuation file does not read them yet:
  the close's `at_close` values do not take an actuals file in this version.

`expected.yaml` here and in `payout/` start empty; each later step adds the
values it checks.
