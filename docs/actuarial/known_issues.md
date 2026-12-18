# Known issues

This page describes issues in Actuarigo 0.3.0 and how to work around them. The last section covers open IFRS 17 measurement findings. See [Limitations](limitations.md) for the scope of the model and other open audit findings.

These calculations have not been vetted. Do not rely on them for valuation reporting.

Numbers in parentheses refer to the app walk of 10 December 2026 unless they name an audit finding.

## When a sensitivity keeps an old rate

In a sensitivity for one product, changing one row of a Varies by field can copy the product's other rules into the sensitivity. For example, suppose you change the rate for one sex and leave the other on Base. When you save, the sensitivity can store both rates. If you later change the product's rate for the row left on Base, the sensitivity can still use the old rate without warning.

After changing the product, check the rows left on Base in each affected sensitivity. To use the new rates, set the whole field back to Base and apply your changes again.

## Common issues

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A feature turned off, or a method changed (39, 71, 72, 73, 104) | The save keeps the settings of the feature or method left behind, and the file then does not load. Fixed indexed annuity › Product features › Minimum cash value can reopen Off while the file still holds Model 805 settings that stop the run (39). Universal life › COI and charges › Load up to target and above target separately, turned on, keeps the single load (71). Preneed › Dividends › Dividend option › Accumulation rate, switched from an inherited fixed rate to the scenarios, writes both (72), as does the endowment sensitivity's dividend interest. Whole life › Dividends › Bonus, switched from Super compound to Simple, keeps the rate (73). Endowment sensitivity › Dividends › Declared as, switched between dividend scale and reversionary bonus, keeps the other method's settings (104). | After the change, turn on Advanced, choose Edit as text and delete the settings of the feature or method left. For 72, set the fixed rate on this page first, so it is in the file being edited, then switch. Switching back undoes the change, and Reset to Base on a sensitivity |
| Assets › Asset classes and assumptions › Calls › Call date (17) | A call date typed as a Value or in Varies by rules is refused ("must be a number"), and Table does not take dates. The same holds for an ABS's expected call date, legal final date and window start and end dates, a bond's maturity date and sinking fund start date, and a CLO's reinvestment end date. | Give the dates in columns of the holdings file and choose those columns, as the starter's holdings files do |
| Assets › Holdings › Add › Bond principal schedules (44) | The schedule file is refused ("the format reads bond principal schedules, not holdings or cash flows"), though the format offered is right. | Add the schedule from Bonds › Holdings › Principal schedule |
| Assets › External cash flows › Match the fields (47) | On an existing format whose period column is a date, choosing Projection month for "Each row's period is a" jumps back to Date. A format already set up cannot be moved to a projection month column. | Make a new format from a sample file whose period column is the projection month: the wizard picks Projection month and saves it |
| Every product sensitivity › an input that is a schedule by policy year (45, 77) | Scale and Add are offered on the charge per 1,000 of face, the lapse on extended term, the share of policies paying, the interest-sensitive whole life surrender charge, the deterioration multiple, the universal life account value bonus and the post-level term excess lapse reference. The save is refused ("takes a list") and nothing changes. | Type the adjusted rate as a Value: one rate for every year, which flattens the schedule. To keep its shape, change the schedule in the sensitivity's file in a text editor |
| Expenses › Rate › Varies by | Choosing Issue age band first can close the menu without opening the editor. Saving can copy the product's whole expense list into the sensitivity, so later edits to the product may no longer reach it. | If the editor does not open, leave without saving. Check any saved expense list against the product after a change. |

## Projection, economics and assets

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Assets › File formats › Bond holdings (20) | Opened a second time, the format editor stays on step 1 when step 4 is clicked in the rail. | Move through the steps with Next |
| Assets › Asset portfolios › Start from the starter portfolio (108) | After the starter portfolio is removed, starting from it again is refused, because its files are still there. The message names the first file left. | Move the files the message names out of the model's folder outside the app, then start again. Or use New portfolio… |
| Commercial mortgage loans › Prepayments › Lockout end date (120) | Dates in Varies by rules are refused ("must be a number"). | Give the dates in a column of the holdings file |
| Strategy › Spreads › Spread method (88) | After VM-20 benchmark spreads are chosen, the page offers no way back to ordinary spreads, and Edit as text refuses the original. | Keep a copy of the strategy file before choosing VM-20 benchmark spreads. The copy can be put back outside the app |
| US statutory › Asset rules › Cash account (21) | A cash or borrowing rate, once entered, cannot be cleared back to blank. | Delete the rate from the valuation's asset rules file in a text editor, or put back a copy kept before the rate was entered |
| Bermuda EBS › Assets › Default and downgrade costs (35) | After a replacement Expected loss table is chosen, Default is no longer offered. | Choose a copy of the shipped BMA Sr. Unsecured Bonds expected loss table again: Default then returns |
| Assets › File formats, the preview (from a change merged for 0.3.0) | The preview counts rows before the portfolio's own checks, so it can show more accepted rows than the Holdings files card. | Take the count from the Holdings files card: it is the count used |
| Home, after a table read by a holdings or in-force mapping is edited (from a change merged for 0.3.0) | Home does not mark the results out of date. | Rerun after editing such a table |
| A holdings file format (a .yaml file under the model's formats folder) saved with Windows line endings (from a change merged for 0.3.0) | Once a field is on rules or a table, the format cannot be saved, and deleting a field fails. | Save the file with Unix (LF) line endings first, which most text editors offer as a line-ending setting |

## Asset sensitivities

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Strategy sensitivity › Costs of what it buys (130) | Default rate and Investment expense offer Sex under Varies by. Choosing it opens no rules editor. Save and check reports success, but the rates stay as they were. | Choose Rating or Sector to set rules, or Value for a single rate. |
| Strategy sensitivity › Target mix and What it buys › later schedules (62) | The later schedules show Shares under Change the targets later and Targets under Change the mix later, and refuse them. | Enter Targets under Change the targets later and Shares under Change the mix later |
| Named strategy sensitivity › Kind (91) | Switching a variant to Hold to maturity is refused, because the old weights and shortfall choice are still sent. | Reset to Base, where the base strategy holds to maturity. Otherwise delete the weights and the shortfall choice with Edit as text on the sensitivity |
| Strategy sensitivity, any strategy field (from a change merged for 0.3.0) | No Base choice is offered. | Delete the field from the sensitivity's file in a text editor: the strategy's own value then applies |
| Named asset sensitivity › CMBS › Principal › Refinance term (85) | Scale and Add are refused, because portfolios the sensitivity does not select have no refinance term. | Type the resulting term as a Value |
| Commercial mortgage loan sensitivity › Prepayments › Prepayment rate (106) | Default ("held to maturity") is refused. | Type 0 as a Value: a rate of 0 is held to maturity |
| Every portfolio sensitivity › Bonds › Calls › Call threshold (124) | Default (0.01) is refused. | Type 0.01 as a Value |

## Product pages: preneed

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Preneed › Premiums › Mode, Table… (33) | A payment-mode table is refused ("monthly is not a number"). | Pick the same table with Choose a file: it saves |
| Preneed › Mortality › Improves by (42) | Default (0) is refused. | Type 0 as a Value |
| Preneed › Mortality and Lapse, the read-back (141, 142) | With improvement or lapse rates from an in-force column, the read-back says "takes a number", or that no policy lapses. The run uses the column. The same happens on Fixed indexed annuity › Surrenders. | Nothing to avoid: the run is right and the read-back is not |
| Preneed › New sales › Copy the mix from the in-force file (60) | A mix grouped by issue age only can make a single-premium point with three paying years, which the app then refuses. | Group by Plan code and Sex as well |
| Preneed › Policies › New sales (68) | After the sales line is removed and its files kept, setting up New sales again is refused: the old sales plan file still has the name, and the form has no field for another. The same happens on Fixed indexed annuity. | Remove the sales line's files with it. If they were kept, move the old sales plan file out of the model's folder outside the app, then set up New sales again |
| Preneed › Riders › Accidental death › Rate per 1,000 (135) | Default, with Annual premium mode set, writes a rider that does not load. | Clear the premium mode first: Default then saves |
| Preneed › Riders, rates by in-force code (127) | A rider rate mapped by in-force code writes a file that does not load. The same happens in a preneed sensitivity. | Give the rate as a Value, which is one rate for every code |

## Product pages: whole life, endowment and term

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A product's in-force file format, rules written with Edit as text (74) | Rules written in a file format with Edit as text show blank in the product page's Varies by editor: on universal life, fixed indexed annuity, preneed, interest-sensitive whole life and the whole life premium credit. | Edit those rules with Edit as text on the file format. Cancel on the product page leaves them as they are |
| Whole life › Dividends › Dated bonus declarations (75) | The editor shows "name", "value" and "[object Object]" in place of the date and rate. The saved values are right. The same happens in an endowment sensitivity. | Edit the declarations with Edit as text |
| Term › Product features › Post-level term (118) | Turning post-level term back on with the values shown is refused: the ART premium per 1,000 needs a starting age and rates. | Turn it on with the ART premium per 1,000 left out altogether: that saves. Or keep a copy of the product file before turning post-level term off, and put it back outside the app |
| Term › Post-level term › Deterioration multiple by post-level year (116) | Default (1) removes the schedule and is refused. | Do not choose Default: type the multiples. If it was chosen, give the schedule again with Edit as text, or put back a copy of the file kept before the change |
| Term › New sales › Model points › Bands of (76) | Bands of reopens at 5 whatever width was saved. The saved rows are right. | Nothing to avoid. To rebuild five-year bands, pick another width and then 5 |
| Term › New sales › Model points (83) | Switching back from Built from splits to A table is refused (the file name is in use), with no field to rename it. The original table file is unchanged on disk. | Keep a copy of the sales plan file before switching to Built from splits, and put it back outside the app to return to the table |
| A product page › Shock lapse at an anniversary, switched On (from a change merged for 0.3.0) | With nothing typed, it does not stay on, and the page reopens with it off. | Type the shock's values before saving |

## Product pages: universal life

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Universal life › COI and charges › Addition to the rate (22) | Removing every Varies by rule with Remove cannot be saved. | Clear the dimensions and choose Default |
| Universal life › Premiums › Share of policies paying by policy year › Table shape (24) | A new table laid out with ages across the columns reopens with ages down the rows. The ages and rates are kept. | Lay the table out with ages down the rows |
| Universal life › Loans › Collateral earns (114) | Default writes loan settings that do not load. The same happens in a named indexed universal life sensitivity. | Type the rate |
| Universal life › Loans, the read-back (145) | With the collateral rate from a table, the read-back leaves out the collateral interest. The run uses the table. The same happens in an indexed universal life sensitivity. | Nothing to avoid: the run is right |
| Universal life › Guaranteed maximum COI rates (126) | Varies by rules save, then reopen as a blank Table that cannot be edited. The rules are kept and used. The same happens in an Every product sensitivity. | Use a Value or a Table, or change the rules with Edit as text (in a text editor on an Every product sensitivity) |

## Product pages: annuities

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Fixed indexed annuity › Index strategies › Allocation (36) | Clearing both allocation shares leaves "Varies by policy · set in the file" and no fields. | Do not clear both shares. If they were cleared, give the shares again with Edit as text on the product file |
| Fields that hold a list, on preneed, term, universal life and fixed indexed annuity (40) | Premium by policy year, guarantee names, withdrawing values, graded percentages and the premium split offer Table and Varies by, which are refused. | Keep them in an in-force column |
| Fixed indexed annuity › Riders › GLWB withdrawing values (140) | Value, rules and Table refuse the two-account pair the field needs. | Map it from the in-force file |
| Fixed indexed annuity › Product features › Average so far (146) | Table and Varies by are offered for Average so far, Average start level and Months averaged, and refused. | Use a Value or an in-force column |
| Fixed indexed annuity › Product features › Minimum cash value, with a Model 805 rate (65) | Any save of the page is refused ("not a number"), even with no change. | Change the minimum cash value's settings with Edit as text on the product file. A product whose Model 805 settings are inherited from a base file it extends saves normally |
| Fixed indexed annuity › Riders › Income utilization from a table (133) | With Share taking income from a table, the read-back says nobody takes income, and the table link opens "No table yet". The run uses the table. | Nothing to avoid: the run is right |
| Fixed indexed annuity › Riders › Share taking income by policy year (134) | Default writes an empty schedule that does not load. | Enter rates: a Value saves |
| Fixed indexed annuity › Index strategies, yearly rates from a table (128) | With a credit, option budget, participation, spread, trigger, cap, multiplier or declared rate by policy year from a table or column, the read-back says "takes a list". The run uses the choice. The same happens in a sensitivity. | Nothing to avoid: the run is right |
| Fixed deferred annuity › Product features › Present value test maturity (112) | Default is refused while a present value test margin is set. The same happens on the multi-year guaranteed annuity (MYGA) product page. | Type the maturity in years |

## Product sensitivities

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A one-product sensitivity › Riders, Secondary guarantees or Market value adjustment, switched On (from a change merged for 0.3.0) | With nothing typed, the save is refused, with a message in the program's own terms. | Type at least one value before saving |
| Endowment sensitivity › Commissions › Renewal commission › Rate (125) | Value over a by-year rate shows no box to type in. | Change the rates in the Table editor |
| Endowment sensitivity › Mortality › Improvement › Improves by (87) | Default (0) is refused. | Type 0 as a Value. It reopens as no improvement, which has the same effect |
| Endowment sensitivity › Dividends › On and Off (119) | Turning dividends on writes reversionary bonus settings, and the file does not load. | Leave the switch at Base and change only the first year and the scale multiple |
| Endowment sensitivity › Dividends › Bonus cash value table (122) | Value and Varies by are offered and save a file that does not load. | Choose a table file |
| Every product sensitivity › Surrender charges › Market value adjustment (54) | Default on the adjustment saves, then reopens On with blank terms. What the run then uses was not checked. | Choose Base on the adjustment's switch before running: it returns the product's adjustment |
| Every product, fixed indexed annuity and MYGA sensitivities › Dynamic lapse (56) | The Defaults offered for Maximum multiple, Minimum multiple and Sensitivity (3, 0.5 and 0) are refused. The same happens on the Fixed indexed annuity and Universal life pages. | Type 3, 0.5 or 0 as a Value |
| Every product sensitivity › Mortality › Rated ages (94) | Default on both ages saves, then the run stops ("both ages are required"). | Type the ages |
| Every product sensitivity › Crediting rates (123) | Once the interest-sensitive whole life accumulation rate or the fixed deferred annuity crediting block is changed, there is no way back to Base. | Keep a copy of the sensitivity file before the change, and put it back outside the app. Or delete the change from the file in a text editor |
| Every product sensitivity › Index strategies › Indexed universal life account value bonus (144) | A table chosen for the bonus reopens as raw text, with no way to edit it. | Change it in the sensitivity file in a text editor |
| Fixed indexed annuity sensitivity › Index strategies › Spread applies (86) | Choosing Before participation after a saved After writes a file that does not load. | Reset to Base |
| Fixed indexed annuity sensitivity › Lifetime income rider tables (63) | Reset to Base at the bottom of a rider's table page does not reset the table. | Reset to Base on the rider's own page |
| Fixed indexed annuity sensitivity › Lifetime income rider › Share taking income by policy year (152) | Default writes an empty schedule that does not load. | Reset to Base on the rider |
| Interest-sensitive whole life sensitivity › Surrender value › Market rate (136) | Default on the fixed market rate is refused. | Use a Value, a Table or an in-force column |
| Universal life sensitivity › Secondary guarantees › Shadow account interest bonus (66) | A table or column on Bonus rate or From policy year makes the file fail to load. | Use a Value. Base undoes the change |
| Universal life sensitivity › Secondary guarantees › Testing and charges (138) | Switching to Waive charges keeps the deficit rate, and the file does not load. | Clear the deficit rate first, while Run a deficit is still chosen |

## Reinsurance

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A life product's Reinsurance page › a yearly renewable term treaty › Rates (100), seen on the starter's term product | Default ("none: no YRT premiums") is offered, and the save is refused ("has no YRT rates"). The file is unchanged. | Keep a rate table |
| A layered treaty whose share is read from the in-force file (from a change merged for 0.3.0) | The check that the treaties' shares of one part of the face add to no more than 100% counts that treaty as 100%. A second treaty on the same part of the face can then be refused. | Give the share as a Value or in Varies by rules: the check takes the largest share they give |

## Valuations

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| New close, with a treaty that takes effect, or is fully recaptured, on a date (IFRS 17 audit, finding 12) | After a close that accepted the treaty, no close dated after its effective date or recapture date can run, on any basis: US statutory, EBS or IFRS 17. Creating it fails, naming the treaty: its effective date is before the valuation date, or its recapture date is not after it. The analysis of change reads the earlier close's treaty file, so changing the date for the new close does not help. A projection dated after those dates stops the same way. | No way around in the app keeps the treaty's dates. In 0.3.0, give such a treaty no date (Takes effect: Always) before its first close where that matches the treaty. Otherwise, a close after the date is blocked. |
| Bermuda EBS valuation › Reinvestment › Grade-in period (from the review of the EBS document) | With a long-term spread table given on the valuation and Grade-in period blank, the close fails (62 failed calculations in the starter), with a message naming a file setting, although the page says a blank is 1 month. | Enter the Grade-in period, such as 1, on the valuation's Reinvestment page: the close then runs |
| IFRS 17 valuation › Results, a close on several scenario paths (from a change merged for 0.3.0) | The line "N contracts recognized at this close were projected once more on each of the close's M scenarios" counts every new contract, including those of products that read no scenarios and are projected once. | Nothing to avoid: the figures are right and only the count is high |

## Saving files

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Any page, the first save of a file (from a change merged for 0.3.0) | The first save from the app can rewrite numbers in short form (150.00 as 150) and drop comments inside a list. If you restart the app or edit the file outside it between a change and its reversal, restoring the values can leave the file formatted differently. Values and results do not change. | Keep a copy of a file whose comments matter |

## IFRS 17 findings open in 0.3.0

The IFRS 17 audit of 10 December 2026 found these faults in the measurement. They are open in 0.3.0. The same audit's finding 12, a close that cannot be created after a dated treaty's date, is under Valuations above.

| Where | What happens | Status |
|---|---|---|
| Participating whole life, a terminal dividend paid on a surrender (audit finding 5) | The terminal dividend is counted in the investment component with the cash value, not in claims. Insurance revenue and insurance service expenses are both lower by it. The liability and the insurance service result are unchanged. | Open in 0.3.0 |
| An actual investment component in the actuals file that no cohort of the product expected (audit finding 6) | It is counted in claims in the insurance service expenses, not left out of them, so insurance service expenses are higher by it. | Open in 0.3.0 |
| A fixed deferred annuity, such as a multi-year guaranteed annuity, with a positive market value adjustment paid on a surrender (audit finding 15) | The adjustment is counted in the investment component, where the description of the default would count it in claims. Insurance revenue and insurance service expenses are both lower by it. The liability is unchanged. | Open in 0.3.0 |
| A coinsurance treaty that takes effect on a date after a close (audit finding 16) | The held cohort has coverage units, and releases contractual service margin, for the months before the treaty takes effect, although it recovers nothing in them. The margin released for those months is then not released after the effective date. | Open in 0.3.0 |

Last reviewed: 2026-12-15, 0.3.0.
