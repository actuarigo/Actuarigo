# Quick start

This document walks through the app from the first open: the starter model it opens on, a projection, the three valuations, a change and a sensitivity, and a model of one's own. Menu and page names are written as the app shows them, with › between a menu and its item.

These calculations have not been vetted. Do not rely on them for valuation reporting. Unvetted means that no actuary has signed off the method as built, and that it has not been reconciled to a filed valuation. Every US statutory, EBS and IFRS 17 basis is unvetted.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. Opening the app

The download is one zip file per platform. Unzipped, its folder holds the program, the starter model (the `config` folder, with its `README.txt` beside it), the shipped tables, the audit workbooks, a note to testers (`BETA.txt`) and the license files. The app starts at **Open a model**, with **Open the starter** for the supplied model and **Recent** for previously opened models.

On Windows the program is `actuarigo.exe`. It is not signed, so the first open shows "Windows protected your PC". More info, then Run anyway, opens it. The app opens in a window of its own, drawn by Microsoft Edge's WebView2, which current versions of Windows include. Where WebView2 is missing, the app opens in the default browser instead.

On the Mac the program is `Actuarigo.app`, for Apple silicon and Intel, on macOS 13 or later. It is not signed by an identified developer, so the first double-click is refused with a message that Apple could not verify it. Done closes the message. System Settings › Privacy & Security then shows a line about Actuarigo with Open Anyway, and after a confirmation the app opens with a double-click.

The folder is moved out of Downloads before the first open on the Mac. macOS runs a downloaded app from a temporary copy, and from there the app may not find the starter model beside it. macOS may also ask whether the app may open files in the folder it is in, which it needs to read the model.

**Open the starter** opens Home for that model. The bar across the top holds Home, the model menu (named after the model's folder), the menus Liabilities, Assets, Structure, Economics, Sensitivities and Outputs, the search, and the Help (?) menu. Home lists US statutory, Bermuda EBS and IFRS 17 as **Not run**. The projection, all_blocks, is **Not run yet**. Its row initially shows four of the eight products. **+ 4 more** shows the rest. The unvetted note of each basis is under the valuations.

![Home after choosing Open the starter](img/home.png)

## 2. The starter model

The starter model holds two legal entities with eight blocks of business valued at 2025-12-31. The US life company is valued on US statutory, the Bermuda reinsurer on Bermuda EBS and on IFRS 17. Each block is one product, and each has its own asset holdings. Every policy record and every asset holding is made up. The market data (curves and interest rate scenarios) is illustrative, not published figures.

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

The IFRS 17 valuation measures the Bermuda reinsurer's three blocks under the general model, on expected amounts, since no actuals ship. The starter also holds those blocks' in-force files at 2026-03-31, the December files rolled forward a quarter, for the valuation's second close.

The one projection, all_blocks, projects all eight blocks monthly for 60 years from the valuation date, on one interest rate scenario.

The Bermuda multi-year guaranteed annuity starts each contract's guaranteed minimum at the amount left after applying the withdrawals in its generated history.

## 3. Running a projection

1. Run, on the all_blocks row of Home, starts the projection. The projection's own page, opened from its name on Home, has Check and Run too.
2. The run panel at the foot of every page follows the run, and says "all_blocks done in" its time when it finishes. Show log opens the run's log.
3. **Open results**, in the run panel or on the projection's row, lists the run's files. **Hide log** collapses the log if it is still open. The summaries head the list, at the top of the page, above the file preview. They include the financial statements workbook, `aggregate_summary.csv` with each product's present values, and each portfolio's asset and liability measures. The whole run's monthly cash flows, statements, asset cash flows and the run log follow, then each product's own files.

![The files of the projection's run, under Open results](img/projection_results.png)

The download's `audit` folder holds one Excel workbook per starter block. Each workbook uses live formulas to project a sample record month by month and checks selected results against the program. The checked amounts vary by block. They do not include the US statutory, EBS or IFRS 17 valuations.

The log flags a block if at least 1% of the contracts in force at the start or issued during the run remain at the horizon. If the block is not settled at the horizon and contracts remain, the log also flags it when the last 12 months account for at least 0.1% of its positive projected net liability cash outflow.

## 4. Reading a valuation

Run, on a valuation's row on Home, makes the valuation's first close at 2025-12-31 from the inputs as saved and calculates it. The row then says "Up to date" with the time it ran, and shows the basis's headline figure: Statutory reserve for US statutory, Technical provisions for Bermuda EBS, Insurance contract liabilities for IFRS 17. Open results opens the valuation's page on Results.

A US statutory or Bermuda EBS valuation's page has Results, Analysis of change, Covered business, Methodology, Liabilities, Assets, Reinvestment and Scenarios and rates in the column on the left. Bermuda EBS adds Capital. The IFRS 17 valuation's page has Results, Cohorts, Disclosures, Covered business, Actuals, Methodology, Liabilities, Risk adjustment and Scenarios and rates. Each section carries the basis's unvetted note.

On Bermuda EBS, Results shows the technical provisions by block, with the method, best estimate liability, lapse cost, risk margin and technical provisions, and the entity's total. For each scenario-based block it shows the nine scenarios with the required starting market value of each, the binding one marked. The best estimate liability is the greatest of the nine. The count and market value of holdings left out as not eligible are shown beside the block tabs above the scenarios. Lines under This run say which tables and choices the run used.

![The Bermuda EBS valuation's Results](img/ebs_results.png)

On US statutory, Results shows the statutory reserve after reinsurance by block, split into legacy formula reserves and VM-20, with the entity's total, the credit for reinsurance and the reserve before reinsurance. **VM-20 by group** shows the net premium, deterministic and stochastic reserves. The amount that sets the group's VM-20 reserve is shaded. The exclusion tests and the investment strategy that set each group's deterministic reserve follow. Covered business counts each block's records by reserve method, with a Not valued column for records that no method covers. The starter has none.

![The US statutory valuation's Results](img/us_statutory_results.png)

On IFRS 17, Results shows, for the legal entity chosen under For, the result of the period and the liability for remaining coverage from the prior close to this one, step by step: present value of future cash flows, risk adjustment, contractual service margin and total. Each IFRS 17 page adds "These are not IFRS 17 financial statements." to the unvetted note. The second close, at 2026-03-31, reads the March in-force files. The starter's read-me gives its steps. The [IFRS 17 document](ifrs17.md#11-the-starters-two-closes) walks through both closes.

An unavailable amount is generally shown as a dash. If a US statutory group passes the stochastic exclusion test, the stochastic reserve is marked **Passed the test**.

## 5. Changing one thing

1. Liabilities › Products and assumptions lists the eight products. Open, on bm_spia, opens the payout annuity's page.
2. Its Mortality section shows the mortality table and the Scale on it, 1 as shipped. The Scale changed to 0.9, then Save and check, saves the change.
3. Home now marks Bermuda EBS, IFRS 17 and all_blocks out of date and names the file that changed.
4. Run on the Bermuda EBS row calculates the close again. On Results, bm_spia's best estimate liability rises: with lighter mortality, the payments run for longer. The risk margins of bm_myga and bm_fia move too. Their best estimate liabilities do not.

The legacy formula reserves of the US blocks read their own valuation tables, not the best estimate assumptions. A change to preneed's best estimate mortality moves the projection's cash flows but not its statutory reserve.

![The payout annuity's Mortality section](img/product_mortality.png)

A sensitivity makes a change against the base without changing the base:

1. Sensitivities › New sensitivity asks for a name, what it changes (liability assumptions or asset portfolios) and which products.
2. **Create** opens the sensitivity's own pages. Each applicable input shows the base value. Its source menu offers a replacement value and, where available, an amount to add or a factor to scale the base. See Help › Replace, scale or add to the base. A row left on Base follows the product, and a changed row shows as Value. A number typed beside a choice that gives it its meaning, such as a commission rate and what it is charged on, keeps that choice when the product's changes.
3. The sensitivity is listed under the projection's row on Home, and the projection's next run projects it beside the base. It writes each sensitivity's results to its own folder under `sensitivities` in the output folder, and `sensitivity_summary.csv` with the differences from the base.

A sensitivity for every product changes each product that has the input. Changing one setting of a group, such as a crediting rate's spread, leaves the group's other settings as each product has them. A scale or an addition applies to the products that give the input a value. The others run as the base, and the page, the run log and the load report name them. A scale or an addition also reaches a policy whose value is blank, where the blank stands for a number. It leaves alone a blank that means none, such as no cap.

## 6. Starting a model of one's own

1. New model…, in the model menu (on the Mac, also File › New Model…), asks for the model's name and the folder it goes in, and makes the model's folder there.
2. Liabilities › Products and assumptions › New product… asks for the product type, whether the product has an in-force block, a name and how to start the assumptions. The assumptions can start blank. If a source product exists, the choices include copying or inheriting its assumptions. A product can also be based on a shared template: an assumptions file in the `shared` folder beside the model's projection file. A template sets only inputs that every product takes, and a save that adds another is refused, naming the products that take it.
3. For an in-force block, **Create** asks for a file of policy records and opens Policies › In-force file. Matching identity fields are mapped by column header. Other identity fields are mapped there. The remaining fields are mapped on the pages where their cash flows are set.
4. On Home, **Add a projection** (on a model with no projection yet) or **+ New projection** asks for a name and which products it runs. **Create** opens its page. The valuation date and the projection horizon in years are set under **Dates** and saved there. **Run** on the projection's row on Home starts the run.

Each projection names its own interest rate scenario set, its own index scenario set and the scenario numbers it runs. Every product and asset portfolio in the projection reads them. Products name an index by its column, never a file. A run under other economics is another projection. A valuation never takes its index scenarios from a projection.

Under Products, Custom with every product cleared runs no product, and Summary says "No product is selected." In a run file, `lines: [none]` selects no product and `lines: []` selects every one.

A blank can use a default other than zero. A run can stop when a file cannot be found or read, or when it contains an input the app cannot use. If a record has an issue date, the projection needs a valuation date to place the record in time.

A blank line after a delimited file's heading is skipped without losing the first record. In a fixed-width file, each field's start and length count characters. An offset counted in bytes can differ.

Leading zeros in in-force codes are kept. Ordinary code matches ignore surrounding spaces. A number assigned by a code mapping is already in the final units and is not scaled again. If an inherited assumption maps a code to a table by a relative path, it is read relative to the file that names the table.

If an input varies by rules, a rule with no value gives its policies the input's blank.

Clearing an inherited input or deleting an inherited entry removes it from the assumptions or strategy that uses it. The source is unchanged.

When a recent mix is copied for new sales, annual premium is averaged across policies. The average is divided by the number of payments per year for the copied payment frequency.

**Save model as…** in the model menu copies the model without its results or close history. A file referenced outside the model stays where it is. If a local result file is used as an input and would be left behind, the file is named and no copy is made.

## 7. Where to go next

- The product overviews: [fixed deferred annuity](products/fixed_deferred_annuity.md), [fixed indexed annuity](products/fixed_indexed_annuity.md), [payout annuity](products/payout_annuity.md), [term life](products/term.md), [whole life](products/whole_life.md), [preneed](products/preneed.md), [endowment](products/endowment.md), [universal life](products/universal_life.md), [indexed universal life](products/indexed_universal_life.md) and [interest-sensitive whole life](products/interest_sensitive_whole_life.md).
- The valuation bases: [EBS](ebs.md), [US statutory](us_statutory.md) and [IFRS 17](ifrs17.md).
- The [asset classes](asset_classes.md) and the [limitations](limitations.md).
- What is checked independently of the engine: [the validation page](validation.md) in the public repository.
- Problems and questions are reported as issues on the public repository, https://github.com/actuarigo/actuarigo, with the version shown in Help › About Actuarigo.

Last reviewed: 2026-12-25, 0.3.1.
