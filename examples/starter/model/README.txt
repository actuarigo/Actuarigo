Starter model

Two legal entities in one model: a US life company valued on US statutory reserves and a Bermuda
reinsurer valued on the Bermuda economic balance sheet, eight blocks of business, each with its
own asset holdings (bonds, commercial mortgage loans, CLO and ABS tranches, and cash), valued at
2025-12-31.
Every policy record and every asset holding is made up. The market data (curves and interest
rate scenarios) is illustrative, not published figures. The reserve bases are unvetted.
These calculations have not been vetted. Do not rely on them for valuation reporting.

IFRS 17

The IFRS 17 valuation measures the Bermuda reinsurer's three blocks, the same ones its economic
balance sheet values: the MYGA (bm_myga), the fixed indexed annuity (bm_fia) and the payout
annuity (bm_spia). Its risk adjustment comes from five stresses whose sizes the valuation file
(config/bermuda/ifrs17.yaml) gives: lapses up and down 40%, as on the economic balance sheet, and
mortality up, longevity and expenses up 10% each, made up like every other value in the starter.
No actuals file ships, so each close runs on expected amounts. The economic balance sheet
valuation has one close. The IFRS 17 valuation has two, which you make, run and sign off yourself.
These calculations have not been vetted. Do not rely on them for valuation reporting.
These are not IFRS 17 financial statements.

1. On Home, choose Run on the IFRS 17 row. This makes and runs the 2025-12-31 close.
2. Open its Results and choose Sign off…, then Sign off.
3. Point each Bermuda product at its March in-force file. Choose Liabilities › Products and
   assumptions › bm_myga (it opens on Policies), then In-force file, then the File row (it shows
   the file's name). The folder browser opens on config/: open inforce/, pick
   bermuda_myga_2026-03-31.csv and choose Choose. Do the same for bm_fia
   (bermuda_fia_2026-03-31.csv) and bm_spia (bermuda_spia_2026-03-31.csv). Each March file is the
   December file rolled forward a quarter by the program's own projection.
   Choosing a file keeps the product's format and fixed values. On bm_fia the page lists
   strategy_premium_allocation as not used yet.
   Wait until you have switched back to the December files before running the projection.
   The projection stops on the March payout file because it includes policies issued after
   the projection's valuation date of 2025-12-31.
4. On Home, choose New close… on the IFRS 17 row. The date is filled in as 2026-03-31. The box
   says the new close starts with the 2025-12-31 close's curves and index scenarios, and to
   replace them for the new date. The starter has no March curves, so replace nothing: choose
   Create close, then Run. The close notes that it carries the December curves. No valuation in
   the starter names index scenarios (blank is a flat index with 0% returns): the indexed annuity
   credits its option budget and reads no index.
5. Open its Results and choose Sign off…, then Sign off.

The second close shows the quarter's movement from the first close, including the payout
annuities issued in the first quarter of 2026, recognized in the quarter.

To run the starter's projection again, point the three products back at their December files
(bermuda_myga.csv, bermuda_fia.csv and bermuda_spia.csv) the same way.
The December files use the original mappings. Each signed close keeps its own copy of its files.

The starter download does not contain the generator. From the root of the matching source
repository, with Python 3 and PyYAML installed, this command rebuilds the starter files.

    python3 tools/starter/gen_starter.py

Last reviewed: 2026-12-15, 0.3.0.
