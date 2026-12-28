# Known issues

This page describes issues in Actuarigo 0.3.1 and how to work around them. See [Limitations](limitations.md) for the scope of the model and the open findings.

These calculations have not been vetted. Do not rely on them for valuation reporting.

An issue marked "0.4.0" is being addressed in release 0.4.0.

The tables below have 54 rows. 13 are in the first table: a result or an input to check, with no message. The other 41 are by area: 22 where something stops, is refused or cannot be signed, 10 others, and 9 that change only what a page shows. Each area has them in that order.

## Results and inputs to check

In each row here a result is wrong, or something entered is not used, and no message says so. Rows on a valuation basis that is not vetted are marked. Two open points on IFRS 17, a large loss component and blank coverage units, are in the IFRS 17 section, because neither is a confirmed fault.

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Sensitivities › A sensitivity › Loans › Loan balance at the valuation date | A balance typed there is lost, though the page says Saved. The run uses the product's balance. 0.4.0. | No way around in a sensitivity. The balance can be changed on the product, on its Loans page |
| Products › A new product › Maturity age, and When a policy stops paying during the premium period | The page writes 0 for a field left alone. In a sensitivity, Add then acts on the 0: adding 5 to the maturity age matures every policy at age 5, and adding 1 to the other field turns extended term on. The starter's whole life product has such a maturity age. 0.4.0. | In a sensitivity, use Value for these two fields, not Add |
| Sensitivities › A sensitivity open while the product's rule is rewritten with the same number in another form (3 as 3.0) | A row on Base is saved as a fixed value and stops following the product. 0.4.0. | Pick Base on the row again |
| Products › Mortality › Graded toward an industry table › Margins, left alone, with the company weights read from the user's own file by policy year | The page shows VM-20 margins. A blank applies no margin with such a file, and VM-20 margins only with VM-20's own weights. | Choose the margins on the page, VM-20 or none |
| Products › Preneed › Lapse › Lapses in a premium month on Before premium, with a sales plan of single premium policies and cash values from the US standard nonforfeiture basis (unvetted) | Policies that lapse in the month they are issued pay no premium, but are paid a surrender: the cash value a policy has once its premium is paid. On a test policy of 1,000 face that is 505.15 for each lapse. Surrenders are too high, and no message says so. A record in force at the valuation date is not affected, because its first premium is paid. Tested on preneed only. 0.4.0. | Use After premium, the default. The policies that lapse in that month then pay the premium first |
| Reinsurance › A treaty that covers several products › Allowance, where the projection file overrides the allowance of one of them with a table or rules | The page does not say so. An allowance typed there is saved and not used for that product. 0.4.0. | Change the override in the projection file |
| Reinsurance › An allowance table with rows for only some policies, such as males only | The other policies get no allowance, and no message says so. 0.4.0. | Give the table a row for every policy it is read for |
| Tables and files › A list of numbers pasted or typed as text | 1 000, with a space, is read as two values, 1 and 0. | Type 1000 |
| Tables and files › One table open in two windows | A save refused in one window can put back the table's earlier text over a save made in the other. 0.4.0. | Edit a table in one window at a time |
| Tables and files › A file edited outside the app | An edit that keeps the file's size and sets its time back to the earlier one is not noticed, and stored results are reused. Copying an older version over a file can do this. | Save the file again, so its time changes |
| IFRS 17 (unvetted) › The first close made after updating from 0.3.0 or earlier, on a fixed deferred annuity, fixed indexed annuity or interest-sensitive whole life with the investment component on Account value | The period's expected positive market value adjustments are still counted in the investment component, because the expected amounts come from the earlier close. No message says so. With no actuals, insurance revenue and insurance service expenses are both too low by the same amount, an onerous cohort's loss component is too high with the rest of remaining coverage lower by as much, and the insurance service result and the total liability are right. The movements show the change at the opening as Changes in methodology. The next close is on the new split. A difference left in the loss component runs off with it. 0.4.0. | With actuals, for that one close, give a positive adjustment paid on a surrender in claims and also in investment components. Given in claims only, it raises the margin, or lowers the loss component, by an amount that is not experience. From the next close, give it in claims only |
| IFRS 17 (unvetted) › Interest-sensitive whole life with an increased sum assured, with an investment component | On a death, the increased sum assured's cash value is left out of the investment component, though a surrender that month is paid it. Claims are too high and the investment component too low by the same amount, so insurance revenue is misstated. No message says so. Found by an independent recalculation. 0.4.0. | None is known |
| IFRS 17 (unvetted) › A later close, on interest-sensitive whole life whose declared rate renews between the two closes | The expected position is rolled forward on the interest scenarios of the model's projection file, not on the valuation's own path. The experience adjustment and the contractual service margin move, and no message says so. Found by an independent recalculation. Only interest-sensitive whole life was tested. Other products whose declared rate follows interest scenarios, such as fixed deferred annuities and universal life, may be affected too. Index paths are rolled correctly, as tested on fixed indexed annuities and indexed universal life. 0.4.0. | None is known |

## When a sensitivity keeps an old rate

A sensitivity for one product stores the rows and fields it changes, and the rest follows the product. In these cases it stores more, and a later change to the product does not reach what it stored:

- The sensitivity adds, removes, renames or reorders the items of a list, such as expenses, commissions, riders or index strategies. The whole list is stored.
- The list has no item names: survival benefits, bonuses declared from a date and the default premium allocation. The whole list is stored.
- The sensitivity was saved in 0.3.0. The rows it copied then stay its own until Base is picked for them. A list saved whole is converted by the first save that edits it, and any field where the product had already changed stays the sensitivity's own.
- An Every product sensitivity changes a field with Varies by rules. Its rules replace each product's own, and the rows not typed run at the default.
- An every-portfolio stress changes a field with Varies by rules. Its rules replace each portfolio's own.
- A strategy sensitivity changes the weights, targets, purchase templates, maturity buckets, tenors or default multipliers by year. The whole list is stored.

After a change to the product, portfolio or strategy, the fields a sensitivity shows as Value are the ones that did not follow it. Picking Base on them links them again.

## Projections and products

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| Projection › Projection years | A projection with a valuation date and no projection years stops with an internal error. 0.4.0. | Enter the projection years |
| Endowment › Survival benefits, in a file edited by hand | Survival benefits given as a table are refused when the file loads. In 0.3.0 the file loaded and no survival benefit was paid. 0.4.0. | Type the payments, with rules where plans differ |
| A product's Mortality page, with the improvement rate or base year given by rules in a file edited by hand | The file runs, but no save of the page is accepted, even with no change ("is not a number"). 0.4.0. | Edit the product with Edit as text, or give the whole improvement by rules |
| Varies by, on a value read from a table with its columns named in the file | The value cannot be varied on the page, and the page says so. | Edit the file, or give the table's heading the field's own name |
| A product › Premiums, a change by policy year left on Default | After another field of the page is saved, the row reopens as an empty Value. The file is right. 0.4.0. | Nothing to avoid |
| Varies by, on an input with several settings, such as cash values, the face amount over time, a market value adjustment or dynamic lapse | The row of each rule shows the whole editor again. The page is long, and the rules are hard to compare. 0.4.0. | Nothing to avoid |

## Tables and files

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A reinsurance treaty's table page | A rate the treaty cannot take, such as −5, is saved with "Saved". The run then stops and names the rate. 0.4.0. | Correct the rate the message names |
| A table page, on a product that is not finished | A new table with a wrong policy year is saved while another table the product names is missing. The error shows once that table is there. 0.4.0. | Finish the product, then check its tables |
| A table page, a table with two wrong rows | Only the first error may be named. Putting one row right and leaving the other is saved, and the product does not load until that one is right too. | Open the product after the save: its page says if the file does not load |
| A table two products read | A save is checked for the product whose page it is made from, not for the other. The other product can then stop loading, and nothing says so at the save. | Save a copy of the table for one of the two. If the table stays shared, open the other product after the save: its page says if the file does not load |
| A table page › Save as, over a table that was there before | When the save is refused, the earlier table is not put back. | Save under a new name |
| A link to an item's table, opened after its list was reordered | It opens the table of the item now in that place. | Open the table from the item's page |
| A sensitivity saved in 0.3.0 with a whole copy of a product's list or rules | The first save that edits the list converts it to changes, and the comments inside it are lost. | Keep a copy of a file whose comments matter |
| A file's number, changed, saved and put back after the app is restarted | The number comes back in short form (150.00 as 150). Values and results do not change. | None is needed |
| Assets › File formats, the wizard's fields | The help beside the fields the file must hold does not show. 0.4.0. | Nothing to avoid: the fields work |
| Assets › File formats, the preview | The preview and the Holdings files card leave out checks made only when a projection loads the portfolio, such as a lockout that ends before origination. Both can show more accepted rows than the run uses. | Take the count from the run |

## Assets and strategies

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| An every-portfolio stress › a field with Varies by, one rating typed and the others blank | The save is accepted. The run then stops, naming the first holding no rule matches. | Type a rate for Any other, or stress one portfolio |
| An asset class or portfolio › a field with Varies by, Any other on Default | No rule is written for the holdings left, and the run stops at the first of them. | Type a value for Any other |
| Structure › Segments, a segments file's own page | Add throws a page error and draws no row. 0.4.0. | Add the segment to the file in a text editor |
| Strategy › Spreads › Spread method | After VM-20 benchmark spreads are saved, going back to spreads by rating and years to maturity asks for the spread table, the long-term table and the months to grade again. | Note them before choosing VM-20 benchmark spreads |
| Stress pages › Balloon extension | Once an every-portfolio stress changes one of the extension's fields, or a portfolio's stress does and only some of its classes have the extension on, the fields no longer show on the stress's page. The values stay in the file and are used. 0.4.0. | Change them with Edit as text |
| Strategy sensitivity › Costs of what it buys | A blank default rate is described as running as 0. The run uses the portfolio's default rates. | Nothing to avoid: the run is right |

## Sensitivities

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| One product's sensitivity, after the product changes what a number means, such as a commission moved from per premium to per policy | The run stops in two cases: the sensitivity gives part of the number (some rows on Base, or a scale beside the product's table), or it keeps the earlier choice while the product gives another number under the new one. The message names the item and the field. 0.4.0. | Pick Base on the number, or give all of it. A number the sensitivity gives in full keeps the choice it was typed with and runs |
| A lifetime income rider renamed on the product page | The name follows into the sensitivities but not into the in-force file format's codes. The run stops and names it. 0.4.0. | Change the name in the format's codes too |
| Every product sensitivity › one setting of a group (crediting, market value adjustment, dynamic lapse, mortality improvement, the renewable premium scale, mode factors, or a rate with a scenario source or a floor) over a product that gives the group by rules | The setting alone cannot be used. A crediting setting is refused at Save. For another group the page says which product stops the run. In the starter this is any crediting setting, because the multi-year guaranteed annuity gives its crediting by rules. | Give every setting of the group, or change the setting on each product's own page of the sensitivity |
| The same, with Scale or Add | The product runs as Base, and the page, the run log and the load report name it. | Change the setting on that product's own page of the sensitivity |

## Reinsurance

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A treaty's recapture year read from an in-force column | A blank cell cannot say that the policy is never recaptured: the run stops at that record. | Give the year by rules or a table, which can leave policies out |
| A treaty's page left with edits not saved | The edits are dropped, a new treaty included. The next Save is refused once and names each treaty dropped. | Save before leaving the treaty's page |

## Closes

| Page and field | What is done, and what happens | How to avoid it |
|---|---|---|
| A product added between two closes | IFRS 17: the next close runs and cannot be signed, whether the product is in a block of its own or in an existing one. Bermuda EBS and US statutory: with the product in an existing block, the next close runs and can be signed. A product in a block of its own was not tested on these two bases. 0.4.0. | IFRS 17: there is no way around. Bermuda EBS and US statutory: put the product in an existing block |
| A product ended between two closes, and taken out of the model | On every basis the next close stops, naming the product. 0.4.0. | IFRS 17 and Bermuda EBS only: keep the product and its block, with an in-force file that has headings and no records. US statutory: no way around is known. There the same file leaves a block that held only that product with no result, and the close cannot be signed |
| Rules for a new plan added to an assumptions file the earlier close read | On every basis the next close cannot be signed. Its analysis of change reads the earlier close's copy of the file, which has no rule for the new plan's policies. The run lists many steps as failed, and the message names the policy, the plan and the missing rule. 0.4.0. | Bermuda EBS and US statutory: give the new plan a product and an assumptions file of its own, in the same block. IFRS 17: there is no way around, as that close runs and still cannot be signed. New sales of a plan the file already has are not affected |
| US statutory › the prudent estimate's asset stress or strategy variant that reads a table of its own | The table is not copied into the close. The run says the file cannot be found, and the VM-20 steps that need it stay open. 0.4.0. | Type the rates in the stress, or copy the table into the close's folder |
| Structure › a block removed, with a US statutory valuation (unvetted) | Universal life with a secondary guarantee that moves to the General block can leave the close with open requirements and no VM-20 reserves file. The stochastic exclusion ratio test does not settle, because the discount factor at the earned rate is not positive. No wrong number is given: the close says the test is not settled and cannot be signed off. 0.4.0. | Keep the block |
| Structure › a block renamed, in a valuation with asset adequacy pools | The pools keep the old name, and the next close is refused, saying why. | Change the name in the pools too |
| Structure › an entity renamed, where the blocks file extends another | The base file keeps the old name, and the model does not load. | Rename the entity in the base file too |
| US statutory › Results › VM-20 table | For a test group of one reserving category with an additional amount or an allocated PIMR, or one ceding only to yearly renewable term treaties with rates that are not guaranteed, the wrong one of the three reserves can be shaded as the one held. No reserve is affected. 0.4.0. | Compare the three figures |
| US statutory (unvetted) › Results › VM-20 by group, on a VM-20 close still waiting for its scenarios or market data | The entity's total net premium reserve shows a dash, also in the results workbook, though every group's net premium reserve is shown. 0.3.0 showed their sum. No reserve, balance or result file is affected. 0.4.0. | Add the groups' net premium reserves |

## IFRS 17

| Where | What happens | How to avoid it |
|---|---|---|
| Index scenarios, at a close that names a file the prior close did not name | The close stops: the file cannot be found. This includes a first close with index scenarios left blank and a second that names a file. The same file name at both closes runs. Found on a fixed indexed annuity. Indexed universal life was not tested for it. 0.4.0. | Keep one file name at every close, and replace the file's contents. After a first close with index scenarios left blank, no way around is known |
| An onerous cohort with a large loss component | The loss component is not capped at the liability, and the cohort's insurance revenue can be negative. Both show on a universal life test model with no account value. This is an open point of the unvetted basis, not a confirmed fault. See [IFRS 17](ifrs17.md#12-what-it-does-not-do). | There is no way around. Review the revenue of an onerous cohort before relying on it |
| A pure endowment with coverage units left blank | The blank is the death benefit, and a pure endowment has none, so it has no coverage units. At the second close the whole contractual service margin is released, and the loss component cleared, with contracts still in force, and the close can be signed. On a test model a cohort releases 344,983.21, where it releases 12,382.46 with Policies as the coverage units. This is not a confirmed fault: the treatment on this unvetted basis is undecided. | Choose Policies as the product's coverage units in the valuation |
| An actuals row that names a cohort the close does not have, where another cohort has its own row for the same item | Part of the misnamed amount is left out of the close, and the close can be signed. 0.4.0. | Look for "is not a cohort of this close" in the close's notes and correct the name |

Last reviewed: 2026-12-25, 0.3.1.
