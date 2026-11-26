# External cash flow files

An external cash flow file holds the cash flows a vendor projected for each external asset, one record per
asset and date: a **long** file. Its format is set up under **Assets › File formats › New file format…**,
with **External cash flows** as what the file holds.

## The fields

- **Keys.** `asset_id`, the asset's id in the external holdings file; the date of the flows, or their
  projection month (1 is the month after the valuation date); and, when the vendor gives a path per
  scenario, the scenario number.
- **Flows**, received in the month: interest; principal as one total, or split into scheduled principal
  and prepayment; default loss (par written off with no cash) and recovery (cash on defaulted par).
  "Not in this file" is a valid answer for each and is read as zero.
- **Balances**, optional, for reconciliation only: the vendor's par, book value and market value after the
  month's flows. They are compared with the run's in the external reconciliation output; no projected
  number depends on them.

If a file writes its flows as negative numbers (outflows from the vendor's side), the wizard offers to flip
their signs. Amounts are taken in the run's currency as given.

## Scenario numbers

Numbered paths must line up with your projection's scenario numbers: scenario 3 in the file must be the
vendor's projection on the projection's scenario 3. Actuarigo checks only that each asset has every
scenario 1 to N; it cannot check that they are the same scenarios.

## Checking against the holdings

On the last step, **Check against holdings…** reads an external holdings file (through its own format, or
the built-in one) and lists, with counts and the first 20 ids:

- holdings with no cash flows;
- assets with cash flows but no holding;
- assets whose principal, recovery and default loss differ from the holding's par by more than 0.01%
  (a run rejects those holdings).

When the file has balances, the first asset's balances are shown beside the par a run projects at its
first three dates.

## Wide files

A wide file has a column per date or period after the ids. The wizard reads long files only: convert a
wide file first with the converter shipped in `tools/convert_asset_cashflows.py` (its header says how to
run it), then set up the format on the long file it writes. A file with several records per asset and
date, one per flow type, is not read either.
