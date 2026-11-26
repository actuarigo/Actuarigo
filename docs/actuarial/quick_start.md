# Quick start

This document walks through the app from the first open: the starter model it opens on, a projection, the two valuations, a change and a sensitivity, and a model of one's own. Menu and page names are written as the app shows them, with › between a menu and its item.

These calculations have not been vetted. Do not rely on them for valuation reporting. Unvetted means that no actuary has signed off the method as built, and that it has not been reconciled to a filed valuation. Every US statutory and EBS basis is unvetted.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. Opening the app

The download is one zip file per platform. Unzipped, its folder holds the program, the starter model (the `config` folder, with its `README.txt` beside it), the shipped mortality tables (the `tables` folder), the audit workbooks (the `audit` folder), a note to testers (`BETA.txt`) and the licence files. The folder is the model: the program opens the model beside it on the first open, and later opens reopen the last model opened.

On Windows the program is `actuarigo.exe`. It is not signed, so the first open shows "Windows protected your PC". More info, then Run anyway, opens it. The app opens in a window of its own, drawn by Microsoft Edge's WebView2, which current versions of Windows include. Where WebView2 is missing, the app opens in the default browser instead.

On the Mac the program is `Actuarigo.app`, for Apple silicon and Intel, on macOS 13 or later. It is not signed by an identified developer, so the first double-click is refused with a message that Apple could not verify it. Done closes the message. System Settings › Privacy & Security then shows a line about Actuarigo with Open Anyway, and after a confirmation the app opens with a double-click.

The folder is moved out of Downloads before the first open on the Mac. macOS runs a downloaded app from a temporary copy, and from there the app may not find the starter model beside it. macOS may also ask whether the app may open files in the folder it is in, which it needs to read the model.

The first open shows Home on the starter model. The bar across the top holds Home, the model menu (named after the model's folder), the menus Liabilities, Assets, Structure, Economics, Sensitivities and Outputs, the search, and the Help (?) menu. Home lists the two valuations, US statutory and Bermuda EBS, each Not run, and the one projection, all_blocks, with its eight products and their record counts, Not run yet. The unvetted note of each basis is under the valuations.

![Home on the starter model at the first open](img/home.png)

## 2. The starter model

The starter model holds two legal entities, each valued on its own basis, with eight blocks of business valued at 2025-12-31. Each block is one product, and each has its own asset holdings. Every policy record and every asset holding is made up. The market data (curves and interest rate scenarios) is illustrative, not published figures.

| Legal entity | Valuation | Block | Product | Records | Reserve method |
|---|---|---|---|---:|---|
| US life company | US statutory | us_preneed | Preneed whole life | 25,000 | Legacy formula reserves |
| | | us_wl | Whole life, issued 2000 to 2019 | 4,000 | Legacy formula reserves |
| | | us_fda | Fixed deferred annuity | 1,000 | Legacy formula reserves |
| | | us_ulsg | Universal life with a secondary guarantee | 5,200 | VM-20 |
| | | us_term | Term life | 127,500 | VM-20 |
| Bermuda reinsurer | Bermuda EBS | bm_myga | Multi-year guaranteed annuity (a fixed deferred annuity) | 1,000 | Scenario-based approach |
| | | bm_fia | Fixed indexed annuity | 850 | Scenario-based approach |
| | | bm_spia | Payout annuity | 700 | Scenario-based approach |

Each block holds about 100 million of reserve or account value, in the model's one currency. Each holds 294 assets, 2,352 in all: fixed-rate, sinking fund and floating-rate bonds, commercial mortgage loans, and CLO and ABS tranches, with cash. The US blocks are pooled within their entity. Each Bermuda block is standalone, valued on its own holdings.

The one projection, all_blocks, projects all eight blocks monthly for 60 years from the valuation date, on one interest rate scenario.

## 3. Running a projection

1. Run, on the all_blocks row of Home, starts the projection. The projection's own page, opened from its name on Home, has Check and Run too.
2. The run panel at the foot of every page follows the run, and says "all_blocks done in" its time when it finishes. Show log opens the run's log.
3. Open results, in the run panel or on the projection's row, lists the files the run wrote, in the model's `output` folder. Summaries come first: the financial statements as an Excel workbook, `aggregate_summary.csv` with each product's present values, and each portfolio's asset and liability measures. The whole run's monthly cash flows, statements, asset cash flows and the run log follow, then each product's own files.

![The files of the projection's run, under Open results](img/projection_results.png)

The download's `audit` folder holds an Excel workbook for each of six starter blocks: us_fda, bm_myga, us_preneed, us_wl, us_term and bm_spia. Each follows one record of its block through the projection month by month, in live formulas with its inputs read from the starter's files, and compares every month with the program's own figures for that record. The figures compared are the projection's cash flows, decrements, account and cash values and present-value reserve, not the statutory or EBS valuations.

Run times were measured on a Linux server with four virtual processors at 2.30 GHz and 15.7 GiB of memory, with nothing else running, on the model as shipped. A laptop's times differ.

| Run | Wall time, 2 processors | Wall time, 4 processors | Peak memory, the larger of the two runs |
|---|---:|---:|---:|
| The projection, all_blocks | 26.8 s | 19.1 s | 0.57 GiB |
| The Bermuda EBS valuation | 41.1 s | 23.1 s | 1.07 GiB |
| The US statutory valuation | 124.1 s | 66.9 s | 1.05 GiB |

## 4. Reading a valuation

Run, on a valuation's row on Home, makes the valuation's first close at 2025-12-31 from the inputs as saved and calculates it. The row then says "Up to date" with the time it ran, and shows the basis's headline figure: Statutory reserve for US statutory, Technical provisions for Bermuda EBS. Open results opens the valuation's page on Results.

A valuation's page has the sections Results, Covered business, Methodology, Liabilities, Assets, Reinvestment and Scenarios and rates, in the column on the left. Bermuda EBS adds Capital. Each section carries the basis's unvetted note.

On Bermuda EBS, Results shows the technical provisions by block, with the method, best estimate liability, lapse cost, risk margin and technical provisions, and the entity's total. For each scenario-based block it shows the nine scenarios with the required starting market value of each, the binding one marked. The best estimate liability is the greatest of the nine. The count and market value of holdings left out as not eligible are under the scenarios. Lines under This run say which tables and choices the run used.

![The Bermuda EBS valuation's Results](img/ebs_results.png)

On US statutory, Results shows the statutory reserve after reinsurance by block, split into legacy formula reserves and VM-20, with the entity's total, the credit for reinsurance and the reserve before reinsurance. VM-20 by group shows each group's net premium reserve, deterministic reserve and stochastic reserve, and the VM-20 reserve set by the greatest, which is shaded. The exclusion tests and the investment strategy that set each group's deterministic reserve follow. Covered business counts each block's records by reserve method, with a Not valued column for records that no method covers. The starter has none.

![The US statutory valuation's Results](img/us_statutory_results.png)

On either basis, a figure that is not calculated is a dash, not zero.

## 5. Changing one thing

1. Liabilities › Products and assumptions lists the eight products. Open, on bm_spia, opens the payout annuity's page.
2. Its Mortality section shows the mortality table and the Scale on it, 1 as shipped. The Scale changed to 0.9, then Save and check, saves the change.
3. Home now marks Bermuda EBS and all_blocks out of date and names the file that changed.
4. Run on the Bermuda EBS row calculates the close again. On Results, bm_spia's best estimate liability rises: with lighter mortality, the payments run for longer.

The legacy formula reserves of the US blocks read their own valuation tables, not the best estimate assumptions. A change to preneed's best estimate mortality moves the projection's cash flows but not its statutory reserve.

![The payout annuity's Mortality section](img/product_mortality.png)

A sensitivity makes a change against the base without changing the base:

1. Sensitivities › New sensitivity asks for a name, what it changes (liability assumptions or asset portfolios) and which products.
2. Create opens the sensitivity's own pages. Each input shows the base's value, and a new value can replace, scale or add to it (Help › Replace, scale or add to the base).
3. The sensitivity is listed under the projection's row on Home, and the projection's next run projects it beside the base. It writes each sensitivity's results to its own folder under `sensitivities` in the output folder, and `sensitivity_summary.csv` with the differences from the base.

## 6. Starting a model of one's own

1. New model…, in the model menu (on the Mac, also File › New Model…), asks for the model's name and the folder it goes in, and makes the model's folder there.
2. Liabilities › Products and assumptions, New product…, asks for the product type, whether the product has an in-force block, a name, and where its assumptions start: blank, a copy of another product's, or based on another product's (inheriting every value it does not set itself).
3. Create asks for the in-force file of policy records, and opens the product's Policies › In-force file. The identity fields whose column headers match are mapped already, and the rest are mapped on that page. Each other field the product reads is a row on the page where its cash flow is set, and its source can be a column of the file.
4. Run, on the projection's row on Home, projects the product.

No input is required. A blank is a value: each input's blank meaning is shown beside it, and a blank loads as zero or none. A product always saves and always runs. The only thing that stops a run is a file it names that cannot be found or read.

## 7. Where to go next

- The product overviews: [fixed deferred annuity](products/fixed_deferred_annuity.md), [fixed indexed annuity](products/fixed_indexed_annuity.md), [payout annuity](products/payout_annuity.md), [term life](products/term.md), [whole life](products/whole_life.md), [preneed](products/preneed.md), [endowment](products/endowment.md), [universal life](products/universal_life.md), [indexed universal life](products/indexed_universal_life.md) and [interest-sensitive whole life](products/interest_sensitive_whole_life.md).
- The valuation bases: [EBS](ebs.md) and [US statutory](us_statutory.md).
- The [asset classes](asset_classes.md), the [limitations](limitations.md) and what is checked independently, on the [validation](validation.md) page.
- Problems and questions are reported as issues on the public repository, https://github.com/actuarigo/actuarigo, with the version shown in Help › About Actuarigo.

Last reviewed: 2026-11-25, 0.1.0.
