# Asset classes

An asset portfolio is projected month by month on one interest rate scenario at a time. Each holding is either projected from its own terms (a bond, a commercial mortgage loan, a structured tranche) or brought in as cash flows projected elsewhere. This document covers the classes, a holding's month, how a holding is valued, the investment strategies, and where the EBS and US statutory bases change the default costs.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What is held and how

| Class | What is entered | What is projected |
|---|---|---|
| Bonds | Par, book value, market value, accrued interest, coupon (fixed, floating or zero), coupons a year, maturity date, rating; optionally a sinking fund, a principal schedule, a call date and call prices | Coupons on the coupon dates, principal at maturity or on the schedule, calls on a value test |
| Commercial mortgage loans | The same balances, note rate (fixed or floating), payments a year, origination and maturity dates, amortization months, interest-only months, a rating from CM1 to CM5; optionally a lockout end date and a prepayment penalty | The level payment after the interest-only months, the balloon at maturity, prepayment at a rate by loan year, penalties, balloon extension |
| CMBS, CLO and ABS | The same balances, coupon (fixed or floating, or for CMBS the weighted average coupon, WAC), payments a year, the principal window's start and end dates; for a CLO a reinvestment end date; optionally an expected call date | Principal in equal parts over the window, an expected call, balloon extension for CMBS |
| Schedule BA debt | A bond record reported on Schedule BA | As the bond it is |
| External cash flows | Par, book value, market value, accrued interest, and a file of monthly interest and principal for each holding, one path or one per scenario | The file's flows, with book value, income and market value built on them |
| Cash | The opening cash, a cash rate and a borrowing rate | Interest on a positive balance, borrowing cost on a negative one |

Ratings are on one scheme for the portfolio: letters (AAA, AA, A, BBB, BB, B, CCC, NR) or NAIC designations 1 to 6. Commercial mortgage loans are always rated CM1 to CM5. A code table turns the rating codes in a holdings file into the scheme's grades. The presets on File formats (S&P / Fitch, Moody's, NAIC) combine notches into grades, so an assumption by rating cannot tell A+ from A−.

The sector and the statement schedule (D, B or BA) are labels. They group the outputs and can select a holding in an assumption, and no calculation reads them otherwise. A blank statement schedule is D for bonds and structured tranches and B for mortgage loans.

What a strategy buys during the projection is always a bullet bond, fixed or floating, bought at par. Its default rate and investment expense may vary by its rating, kind, sector, portfolio and statement schedule. A rule on a policy's field, such as sex, is refused. Mortgage loans, structured tranches and external cash flows are never bought. External cash flows are never sold either.

### 1.1 How a holdings field is read

Each field of a holdings file's format takes its value from one source, chosen on the class's pages:

| Source | Each holding's value |
|---|---|
| Default | The field's blank meaning |
| Value | One value for every holding |
| In-force column | The holding's cell in that column of the file |
| Table… | The holding's row of a table, found by the table's key columns |
| Varies by… | The first rule whose conditions the holding meets. A holding no rule matches takes the rule with no condition (Everyone else), else the field's blank meaning. A rule may read a table of its own. |

A table or a rule gives each holding the same value a column holding those values would give. Its key columns and conditions read a holding's rating, sector (a blank sector is Other), statement schedule, class type and the attributes the format declares. A rule or table that reads the portfolio, or any name not among these, is refused when the format loads. The portfolio cannot be read because the file is read before a portfolio holds it. A rule that reads a field itself given by rules or a table reads that field's filled value. Fields are filled in the order they depend on each other, and rules that come back to their own field are refused.

A table's value may be text, such as a rating, a sector, a collateral type or a penalty type. A date field takes a date as a value, in rules or from a table, written YYYY-MM-DD. This holds for the call date, maturity, sinking fund start, principal window, legal final, expected call, reinvestment end and lockout end. Text that is not a date is refused. A field read along years to maturity, tenor, loan age or time held uses a date given this way. A table may also step along an index of the holding's life: years to maturity, tenor, loan age, time held, projection year or calendar year. Each holding takes its row at the valuation date, measured on its own clock from its maturity, origination and purchase dates. A row applies from its index value until the next row's. With Between rows set to Interpolate on the table's page, a table along years to maturity or tenor reads in a straight line between rows. Interpolate along any other index is refused. A holding with no maturity date, such as an external holding, takes the first row of a table along years to maturity or tenor. A table along the weighted average life at valuation, and a text table along two indexes, are refused. A rule's value that does not fit the field, such as text in a number field, is refused, naming the field. Every broken field of a format is reported at once.

Investment expense, the net default rate and the prepayment rate can also take a table along these indexes. They are read as the holding ages: expense and defaults each month, prepayment at each payment date. Time held counts from the purchase date, or from the valuation date if that is blank. For a bond the strategy buys, it counts from the month of purchase.

In the assumptions of an asset class, a portfolio or a strategy, a rule with no value is the input's own blank for its holdings: a call threshold of 0.01, a prepayment rate of 0 (held to maturity), the first sale priority, and for the default rate and investment expense of what a strategy buys, the portfolio's. In a holdings file's format, a rule of a number field with no value is a blank cell.

The asset pages read a field's table at the valuation date of the projection that runs, so they show the values a run uses. Otherwise they place nothing in time: they show each holding's dates as the file gives them, and time to maturity, what has matured, weighted average life, balloon amounts and extensions are only in a run. A holdings file's rows are counted as the portfolio loads them: a holding the portfolio's checks reject is shown as rejected. With Skip bad records on, a record that does not load is skipped and listed in the rejected records file. With it off, a run stops at that record, and the portfolio's page shows the portfolio as one that does not load.

## 2. A holding's month, in order

### 2.1 Conventions

The valuation date is the last day of a month, the same for the assets and the liabilities. Projection month 1 is the calendar month after it.

| Convention | Rule |
|---|---|
| Which month a date is in | The projection month that holds the date. Dates are not moved. |
| When a payment is made | At the end of the month that holds its date. Coupons, principal, calls, prepayments and penalties are all month-end amounts. |
| Coupon dates | Counted back from the maturity date (a tranche's window end date) every 12 / payments a year months, keeping the day of the month or the month's last day |
| Interest accrual | `par × coupon rate / 12` each month, on the par outstanding that month. No day count. |
| Opening accrued interest, if blank | `par × coupon rate / 12 × whole months since the last coupon date` |
| Opening accrued interest, if given | Used as given. The rest of the first coupon accrues evenly over the months up to it. |
| Principal paid between coupon dates | The interest accrued to that date on the par repaid stays owed, and is paid at the next coupon. Market values, sale proceeds and the flows of a solve include it. |
| Monthly rate of default | `1 − (1 − annual default rate)^(1/12)` |
| Monthly cash rate | `(1 + annual rate)^(1/12) − 1`, read at the start of the month |
| Discounting a payment `months` ahead | `(1 + spot rate for that term + spread)^(−months / 12)`, on the scenario's curve at the month of valuation |

The scenario's rates are annual effective spot rates, read in a straight line between its tenors and flat beyond the shortest and the longest. A scenario given as par rates is converted to spot rates when it loads. A cash or borrowing rate read from the scenario takes the converted rate. A month without a supplied curve uses the most recent supplied curve, including after the last observation.

| Point in the month | What happens |
|---|---|
| Start | Cash earns or pays interest on its opening balance. The investment expense is set on book value. Defaults that come off the balance then write the holding down. |
| During | Interest accrues on par and book value amortizes. |
| End | Coupons and principal are paid. Calls, prepayments and balloon extensions are tested. Each holding's market value is struck. The liability net cash flow for the month goes to cash. The strategy trades at those market values. The month-end totals of par, book value, accrued interest and market value are taken after the trades. |

Cash earns interest only on its balance at the start of the month. Asset and liability flows that arrive during a month earn nothing until the next.

### 2.2 The steps

For each holding, each month:

1. The investment expense is `annual investment expense rate / 12 × book value`, on the book value at the start of the month, before any default write-down.
2. If defaults come off the balance, par, book value and accrued interest are each multiplied by `1 − monthly rate of default`. The default loss is `monthly rate of default × (book value + accrued interest)`.
3. Interest accrues: `par × coupon rate / 12`. A floating coupon resets at the start of each coupon period to the scenario's rate at the index tenor plus the spread, held between the floor and the cap. The first projected coupon period keeps the entered rate, even if the previous coupon was paid on the valuation date.
4. Book value amortizes. A fixed-rate holding amortizes at its book yield: `book value × monthly book yield − interest accrued`. A floating holding amortizes its discount or premium in a straight line to maturity, or in proportion to its expected balance if it repays principal before maturity. In the final principal month book value moves to par.
5. In a coupon month the accrued interest is paid as the coupon.
6. A balloon extension is tested in the final principal month of a mortgage loan or CMBS tranche that has one switched on.
7. Scheduled principal is repaid at par: the scheduled share of the par outstanding. Book value falls by the same amount, so a scheduled repayment realizes no gain.
8. A mortgage loan's prepayment is repaid at par from the par left after the scheduled principal, with its penalty.
9. A callable bond's call is tested.
10. If defaults cut each payment, the coupon, principal and penalty received are each multiplied by survival from defaults since the valuation date for an opening holding, or since purchase for a new holding. Any default survival carried into the run is included. The default loss is the part of the coupon and principal not received. The part of the penalty not received books no default loss.
11. The holding's market value at the month end is struck, before the strategy trades.

When all of par is repaid, whatever interest has accrued is paid with the last principal and the holding ends. Principal received goes to cash like any other payment.

Net investment income for the month is:

`interest accrued + amortization + prepayment penalties + principal rounding − investment expenses − default losses + cash interest − borrowing cost − trading costs`

Cash interest and borrowing cost count only when a cash rate or borrowing rate is set. If Cash rate is set, Borrow can be saved with Borrowing rate blank. The borrowing rate is then the cash rate plus 0.02. Under Hold to maturity, if both are blank, a negative balance costs nothing. Under Invest new money by weight or Rebalance to a target mix, a portfolio with neither rate is refused at load, because the strategy can leave cash negative. Realized gains and losses are reported beside net investment income and recognized in income in the month of the sale or call.

A product can credit interest from the portfolio's earned rate. With Investment income on Net investment earned rate, that one rate is credited instead. Otherwise a reset in the first projected month reads the portfolio's book yield at the valuation date. A later reset reads the rate earned in the month before, made annual as `(1 + monthly earned rate)^12 − 1`:

| Earned rate | Monthly rate |
|---|---|
| Net (blank) | `(net investment income + realized gains and losses) / asset base` |
| Gross | `(interest accrued + amortization + cash interest − borrowing cost) / asset base` |

The asset base is book value plus accrued interest plus any positive cash, at the start of that month. One month's rate is read, with no averaging, so a month with a large realized gain or loss sets the credited rate for the whole guarantee period. The projection is repeated until no month's earned rate moves by more than 0.0001, up to 20 passes. If it is still moving, the last pass is kept and the run log says so. If the asset base reaches zero while a product that reads the rate has contracts in force, that scenario fails. In a run of several scenarios it is left out of the results across scenarios. A product that reads the earned rate also needs a borrowing rate if cash goes negative: without one the run stops. The earned rate in the asset cash flow output is net investment income alone, on a different base, and is not the rate credited.

### 2.3 Defaults

The annual default rate is net of recoveries. It is the holding's own default rate if given, else the class's net default rate, which may vary by rating or any other holding column. A multiplier by projection year may scale it. The rate does not depend on the scenario.

| How defaults are taken | Effect |
|---|---|
| Comes off the balance | Par, book value and accrued interest fall each month. The loss is recognized as the holding shrinks. |
| Cuts each payment | Par and book value stay contractual. Each payment arrives short by the default probability since the valuation date or purchase, including any opening default already carried in, and the loss is recognized when the payment arrives, mostly at maturity. |

Both give the same expected cash. A strategy that can sell needs defaults that come off the balance: under cut payments a sale at market value would recover the expected defaults on what is sold. Only Hold to maturity, and Invest new money by weight that borrows with no borrowing limit, never sell.

## 3. Each class

### 3.1 Bonds

A bond is fixed or floating. A fixed bond with a coupon rate of 0 is a zero coupon, paid once at maturity. Coupons are paid 1, 2, 4 or 12 times a year. A floating bond's current coupon rate may be negative, down to −0.5, as after a reset below 0 with no floor. Its accrued interest is then 0 or negative.

A sinking fund repays a sink amount on dates from its start date every 12 / sinks a year months, up to the last date before maturity. With Amount or a blank amount basis, the sink is in currency. With Share of original par, the sink is a fraction and is applied to the original par. Each sink is capped at the par left. If the sinks repay all of par early, the schedule and the coupons end there, and the load report says so. Sinks on or before the valuation date are past: the par entered is already after them.

A principal schedule gives dated amounts instead, one row per date. Whatever is left is repaid at maturity. A bond has a sinking fund or a principal schedule, not both.

A sink or schedule amount becomes a share of the par outstanding before it. A partial sale, a default write-down or a scaling of the whole portfolio therefore keeps the same share of every later repayment.

A call is tested in each coupon month from the month of the first call date to the month before maturity. The call price in effect is the latest price dated on or before that month. The bond is called when

`clean value > call price × par × (1 + call threshold)`

with the clean value the remaining contractual flows discounted at the scenario curve plus the bond's spread, less accrued interest. A blank call threshold is 0.01. A called bond pays `par × call price` as principal and its accrued interest as a coupon. It realizes `par × call price − book value` as a gain. On a sinking fund bond the call comes after the month's sink and retires the par left.

### 3.2 Commercial mortgage loans

A loan pays interest only for its interest-only months from origination. It then pays a level payment on the current par over the amortizing payments left in the amortization term, and the par left at maturity as a balloon. An amortization of 0 months is interest only to maturity.

| Term | Formula |
|---|---|
| Period rate | `note rate / payments a year` |
| Level payment | `par × period rate / (1 − (1 + period rate)^(−amortizing payments left))` |
| Scheduled principal | `level payment − par × period rate` |
| Principal at maturity | The par left: the balloon |

A fixed loan's contractual payment is level at valuation. Scheduled principal is a share of the balance then outstanding, so prior prepayments or defaults reduce expected payments. A floating loan re-solves its payment at each reset at the period's rate over the payments left.

The original amortization payment count is reduced by the payment dates on or before valuation and after the interest-only period. The dates are counted back from maturity. At maturity, ordinary principal and the balloon are combined in total principal. A loan whose amortizing payments all fall on or before the valuation date, while par is outstanding and payments remain, is refused at load, naming the amortization months, origination date, interest-only months and maturity date.

A loan prepays at its prepayment rate (CPR), an annual rate or a list by loan year. Loan year 1 is the 12 months after origination, and the last value in a list carries forward. On each payment date but the last, the share

`1 − (1 − CPR for the loan year)^(months between payments / 12)`

of the par left after the scheduled principal prepays. A payment on or before the lockout end date does not prepay, and a loan with a defeasance penalty never prepays. A lockout end date before the origination date, or after the maturity date, is refused at load. Where the balloon may extend, the limit is the extended maturity. A blank CPR is 0, and the loan is held to maturity. The prepayment rate is the same in every scenario.

| Penalty | On the prepaid par |
|---|---|
| None | 0 |
| Step-down | `prepaid par × penalty rate in effect at the payment date`, 0 before the first dated rate |
| Yield maintenance | `prepaid par × Σ (note rate − scenario rate) / 12 × scheduled balance × (1 + scenario rate)^(−months ahead / 12)`, over the months to maturity, and not less than 0 |
| Defeasance | No prepayment |

In yield maintenance the scenario rate is the scenario's spot rate at the loan's remaining term, with no spread. The scheduled balance is the balance per 1 of prepaid par on the contractual schedule with no further prepayment. Yield maintenance on a floating loan is refused at load. A penalty is income in the month received, outside the book yield and the market spread.

Balloon extension is switched on by "Extend balloons when rates are high", and only when Trigger, Share that extends and Extension are all given. A rule of one of them with no value is a trigger of 0, or no extension for the loans it matches. A blank refinance term is the loan's original term. A share, a number of months or a refinance term typed as 0 is refused. It is tested once, in the month of maturity, if a balloon is left after the scheduled principal:

`spot rate at the refinance term + market spread − coupon rate ≥ trigger`

The market spread is the loan's own, solved to its market value at the valuation date. If the test is met, the share that extends moves to a new maturity that many months later and the rest of the balloon is paid. The extended part keeps its coupon and its payment dates, goes on amortizing as its original schedule would have, and can prepay at its CPR once the lockout ends, even if it could not prepay before maturity. It pays off at the new maturity whatever rates are then. A blank refinance term is the loan's original term in whole years, at least 1. At the balloon the extended part's book value is its par and no gain or loss is realized.

### 3.3 CMBS, CLO and ABS

A tranche's principal is paid over a window. Its payment dates are the coupon dates counted back from the window end date. The window holds those on or after the window start date and after the valuation date. Each window payment date repays the par outstanding divided by the number of window payment dates left, that one included. A one-date window is a bullet. Its payment is reported as scheduled principal rather than as a separate balloon. Nothing is paid after the window end date.

| Structure | What differs |
|---|---|
| CMBS | A WAC coupon is held at its current coupon rate, as a fixed coupon. Balloon extension may apply to the window: tested once at the window end on the whole par left, the extended share paid in equal parts on the payment dates up to the window end plus the extension months. A blank refinance term is 10 years. |
| CLO | With a reinvestment end date, the window starts at the first payment date after it, or at the window start date if that is later. |
| ABS | Collateral is a label (auto, card, student, equipment, other). A card ABS with no window start is a bullet at the window end. |
| Any structure with an expected call date | The par left is repaid at par on the first payment date on or after the expected call date. It is a fixed date, part of the expected schedule, not a test on rates. |

A CMBS balloon extension that would run past the legal final date pays as extended up to that date and the rest on it. With the legal final date in the month of the window end, nothing extends. The legal final date has no other effect. A tranche takes no call prices and no prepayment rate.

A tranche rated below A loads and runs with one warning: "rated below A: this approximation can misstate cash flows under severe credit stress; externally projected cash flows are recommended". Below A is any letter rating but AAA, AA and A, any NAIC designation but 1, and a blank rating. No number reads the warning.

### 3.4 Debt-like alternatives

A private credit loan or note, a collateral loan, or other debt with contractual principal and coupon terms is entered in the Schedule BA debt class, which holds bond records with statement schedule BA. A mortgage loan on Schedule BA is entered in the commercial mortgage loan class with statement schedule BA. Either projects exactly as the same record on Schedule D or B. The sector private credit groups such holdings in the outputs.

Assets with no contractual principal and coupon terms are not entered as records. They are brought in as external cash flows: common and preferred stock, private equity and other fund interests, real estate funds, hedge funds, joint venture equity, agency and non-agency RMBS and CMOs, residual and equity tranches, esoteric ABS such as aircraft, whole business and timeshare, and private credit funds that report as a fund.

## 4. External cash flows

The file holds one row per holding, month and scenario: interest, and principal either as one total or as scheduled principal and prepayment. It may also hold a default loss (par written off with no cash), a recovery (cash received on defaulted par) and the vendor's par, book and market balances, which are compared with the projected balances and do not drive them. A row is dated, or numbered by projection month. Rows of the same holding, month and scenario add up. A month with no row is 0. A wide file, with a column for each month, is refused under File formats, which names the script that converts it: `tools/convert_asset_cashflows.py`.

A holding has either one path, used in every scenario, or a path for every scenario. With "Cash flows for every scenario" switched on, a holding with one path is refused in a run of more than one scenario. The vendor's scenario numbers are not matched to the projection's beyond the count. The file's principal, recovery and default loss must add up to the opening par within 0.01%. A shortfall is written off as a default loss with the last flow. An overage is principal rounding on the last flow: income in net investment income, and a principal rounding column in the asset cash flow output, written only when some holding has one. A negative interest payment, scheduled principal or prepayment in the file is refused.

Apply defaults says whether the flows are before or after defaults:

| Apply defaults | The flows are taken as | Defaults |
|---|---|---|
| No, or blank | Net of defaults | None added. A default loss in the file is written off par and book value and is the month's default loss. |
| Yes | Before defaults | Each payment is cut by the survival from defaults since the valuation date, `(1 − monthly rate of default)^(projection month)` at a level rate, at the holding's own default rate or the class's net default rate. The file gives no default loss. |

A blank Apply defaults takes the vendor's flows as they are, with no default cost added. Under Apply defaults the payments are cut whichever way the portfolio takes defaults on its other holdings.

| Item | Each month |
|---|---|
| Interest accrued | Each interest payment spread evenly over the months since the payment before; the first since the valuation date, less the opening accrued interest |
| Book yield | The monthly rate that equates opening book value to the present value of interest accrual, scheduled and prepaid principal, recovery and default losses. If no rate between −0.04 and 0.10 a month solves, book value amortizes in a straight line, with a warning. |
| Book value | Amortizes at the book yield, falls by principal, recovery and default loss, and reaches the remaining principal at the last flow |
| Cash | Interest, principal and recovery received, less the investment expense |

Reported principal includes scheduled principal and prepayments. Recovery is shown separately. Default losses are not cash receipts.

A file that holds a fixed bond's own coupons and principal reproduces that bond. Holdings rolled forward from a run to a later month keep an external holding's split of principal into scheduled and prepaid.

External holdings are never sold. A strategy counts them in total assets and skips them in every sale and every rebalancing bucket. Any option model is the vendor's, in its flows. Durations are measured on the flows as given, so they are not option-adjusted.

## 5. Valuing a holding

Book value at the valuation date is entered. A fixed-rate holding's monthly book yield is solved at the valuation date so that book value equals the present value of its monthly accruals and its expected principal, scheduled and prepaid. Book value then rolls at that yield. The book yield reported is annual: `(1 + monthly book yield)^12 − 1`.

The market spread is the constant annual spread over the scenario curve at which the holding's expected flows are worth its market value plus accrued interest at the valuation date. Each month-end market value discounts the remaining expected flows at that month's curve plus the same spread, less accrued interest. A floating coupon that resets later is valued at the curve's forward rate for the index tenor plus the holding's spread over the index, held between the floor and the cap. A floating mortgage loan is valued on its payment as last re-solved. If no spread between −0.5 and 2.0 reproduces the market value, the holding is refused at load. The message gives the curve's lowest and highest spot rates over the holding's payments, with their terms. An external holding's spread is solved on the first scenario's curve and flows and used in every scenario.

The expected flows are contractual. Market value takes no account of defaults, and the spread solved to the market value carries the market's view of them.

A callable bond's value does not allow for the call: it discounts the contractual flows to maturity. A balloon extension is not valued before it happens.

The asset analytics use the same flows and spread: present value, effective duration and convexity for a 10 basis point shift, key rate durations and cash flow gaps. Rates are annual effective, so the durations are modified durations.

## 6. Strategies

At the end of each month, after the month's asset and liability flows have reached cash, the strategy trades in three rounds: sales, then purchases, then reinvestment. Trades settle at the month-end market value. Each holding is traded at the market value struck that month. A bond bought at the end of a month starts accruing in the next month.

| Kind | What it does |
|---|---|
| Hold to maturity | Buys and sells nothing. Cash from coupons and maturities stays in cash. A borrowing rate given on the strategy is charged on negative cash, though the page does not show the field for this kind. |
| Invest new money by weight | Invests each month's spare cash across the bonds it buys by fixed shares, cash included. The shares may change from a later projection year. With a maximum cash share, shares that put everything in cash are refused. |
| Rebalance to a target mix | Invests spare cash as Invest new money by weight does, and every set number of months sells and buys to bring buckets of holdings back to their targets |

Cash is kept between a floor and a cap, set from total assets at the month end before the trades (book value plus accrued interest plus cash):

| Item | Formula |
|---|---|
| Floor | The larger of the minimum cash and `minimum cash share × total assets` |
| Cap | The larger of the floor and `maximum cash share × total assets`. No cap without a maximum cash share. |
| Spare cash | `cash − floor` |

A bought bond is a bullet at par. Its term is a whole number of its coupon periods: the strategy page refuses any other. Its spread is its own, or the new money spread table's for its rating at its term, read in a straight line between rows and flat beyond the first and last. The table has one row per rating and years to maturity, under the headings rating, years_to_maturity and value. Its rows may be in any order, and each rating may give its own years to maturity: one row is a flat spread. Letter, NAIC and CM1 to CM5 ratings may share one table. A rating on none of those scales is refused. Rating is its only key column and years to maturity its only index, so a spread cannot vary by sector. With a long-term spread table the table's spread moves to the long-term one in a straight line over the months given. Months given with no long-term table grade nothing. Where Costs of what it buys is blank, a bought bond takes the investment expense and default rate of the holdings of the projection's first portfolio. In a purchase file, the coupon type is fixed or float, in any letter case, and a blank is fixed. Any other value is refused, naming the row. A fixed coupon is set so that the bond is worth par at the curve plus its spread. A floating bond pays the index plus a margin solved the same way. After purchase it is valued each month at its own spread, or at the table's spread for its rating and years left.

Each purchase spends `par × (1 + trading cost rate)`. Spare cash is split by the shares, and the share kept in cash builds up month by month. Cash above the cap is invested in the bonds by their shares even where the cash share would keep it. Purchases below the smallest trade size are skipped.

When cash is below the floor, the shortfall is covered by the rule chosen:

| When cash runs short | Sales |
|---|---|
| Sell a slice of everything | The same fraction of par for each sale. Slices below the smallest trade size are left out and the fraction is recalculated. |
| Sell the shortest first | Whole holdings by years to the final principal date, shortest first, the last in part |
| Sell the longest first | The same, longest first |
| Sell the biggest losses first | By `(market value − book value) / par`, largest loss first, ties pro rata |
| Sell the biggest gains first | The same, largest gain first |
| Borrow | Cash goes negative at the borrowing rate in place of a sale. With a borrowing limit, a share of total assets, the Beyond the limit choice names one of the other sale rules to raise what is needed past the limit. A borrowing limit with Beyond the limit blank is refused at load, and so is Beyond the limit with no borrowing limit. With no borrowing limit, borrowing is unlimited and nothing is sold. |

A sale of a fraction of a holding receives that fraction of market value plus accrued interest, less trading costs on the par sold. It realizes that fraction of `market value − book value`. If a shortfall remains after the sale rule, the remaining holdings are sold shortest first, or longest first under that rule. The last sale covers only the shortfall and can be smaller than the smallest trade size. If every sellable holding together cannot cover the shortfall, all are sold and the rest is borrowed where borrowing is allowed. Where borrowing is not allowed (a run-off solve, or asset rules that refuse borrowing), a negative opening cash balance is met at the valuation date by the shortfall rule's sales, so it pays no borrowing cost.

Sale priority gives each holding a tier: 1 is sold first, then 2 and so on, and never is not sold. A whole tier is sold before the next, and the sale rule orders the holdings within a tier. A holding that is never sold is treated as an external holding is. With no sale priority every holding is in one tier. If one portfolio gives sale priority, every portfolio and the bonds the strategy buys must give it too.

Rebalance to a target mix assigns each holding to the first bucket that matches its rating and its years left to the final principal date. A bucket's share is its value over the total value, `holdings + spare cash`, at market value or book value as chosen. On a rebalance month, a bucket more than the tolerance above target sells its excess, tier by tier under sale priority. A bucket more than the tolerance below target then buys its bonds in equal amounts, all purchases scaled down together if spare cash cannot pay for them. A bucket of CM ratings buys nothing, because mortgage loans are never bought. Holdings in no bucket, external holdings and holdings that are never sold count in the total and are not traded to target. Between rebalances spare cash is invested by weight.

With First trade set to Also at the valuation date, the strategy trades once at the valuation date, so that opening cash does not wait a month.

## 7. Default costs by valuation basis

These calculations have not been vetted. Do not rely on them for valuation reporting. Every EBS and US statutory basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation.

On the Bermuda EBS scenario-based approach, the default cost of holdings other than external flows taken as net is replaced by the Bermuda Monetary Authority's senior unsecured bond default and downgrade cost tables, shipped with the model, applied by rating as its method of adjusting the nominal amount. A holding at the valuation date reads the tables by projection year. A bond bought during the projection reads them from year 1 at its purchase. Each block's downgrade phase-in scales the downgrade table only. The yearly cost is turned into a monthly rate and written off the balance. Borrowing is not allowed. The valuation's Assets section may choose the alternative method in place of the tables: one annual default rate for each rating, with a rate for any other rating. A holding that carries its own default rate then keeps it, and there is no downgrade cost. An external holding without Apply defaults keeps its vendor's flows. Default and downgrade costs read from tables need at least one of the two tables: a setting that names neither is refused. A table given in place of the shipped ones is by projection year or by weighted average life. A table by projection year is read as average annual rates over the years to each one, as the shipped tables are, unless it is marked as not annualized. A table by weighted average life is read at the holding's life at the valuation date, or at purchase for a bond bought later, and that rate applies in every year. Under the SBA asset rules, a purchase the strategy marks as not eligible is not made. Its amount stays in cash, and the close says so once. An override of the spreads in a valuation's asset rules changes only the parts it names. The rest comes from the asset rules before it, or from the segment's own spreads. The [EBS document](ebs.md) describes the basis.

On US statutory VM-20, the annual default cost is the sum of three parts (VM-20 Section 9.F). The baseline cost and the spread-related cost are read by the holding's principle-based reserving (PBR) credit rating at its weighted average life. For the first-year spread-related cost, the formula is `0.25 × (current benchmark spread − long-term benchmark spread)`. The spreads are read by PBR rating at the holding's weighted average life at valuation or purchase. Each table is read at the nearest weighted average life it has, at most 30 years, the longer one when halfway. The spread-related cost is bounded by the negative of the baseline cost and twice that cost. The maximum net spread cost is one figure for the segment's starting assets. Bought assets never take it. A holding's own default rate takes priority unless the basis overrides it. Holdings that keep their own rate are left out of the maximum net spread calculation. The spread-related and maximum net spread parts are graded by projection year: in full in year 1, two thirds in year 2, one third in year 3 and zero from year 4. The baseline cost applies in every year. The cost is written off the balance monthly. The table that converts agency ratings and NAIC designations to PBR credit ratings is shipped. The NAIC's baseline and spread tables are not shipped: until they are named, their parts are zero, and the run's notes say so.

A holding's PBR credit rating, 1 to 21, is set in this order (VM-20 Section 9.F.3):

| Holding | PBR credit rating |
|---|---|
| Commercial mortgage loan | Its CM category's |
| NAIC designation not derived solely from agency ratings, or with no agency rating | The second least favorable PBR rating of its designation |
| Rated by agencies | The average of its agency ratings' PBR ratings, rounded to a whole number, halves up. Each agency counts once. Under letters, the rating column is read as S&P's, and a separate S&P rating takes precedence, also when it is NR or WR. |
| No rating, or NR | None |

On VM-20 the spreads on new purchases are the NAIC's current benchmark tables in projection year 1 and the long-term tables from year 4, in equal yearly steps between. A purchase reads the row of its PBR credit rating at the nearest weighted average life in the table, at most 30 years, the longer one when halfway. A purchase rated by its PBR credit rating reads that rating's own maturities. A purchase rated on the portfolio's scheme reads its PBR rating's spread at the nearest of the maturities that any rating's rows give. The [US statutory document](us_statutory.md) describes the basis.

## 8. What it does not do

- A solve for the assets of several segments together needs one projection horizon for all of them. Different horizons are refused.
- A stress of one portfolio, or a strategy variant, stores the rules it changes, and the rules left on Base read each asset class's own figure, or the strategy's, when the run loads. A scale or an addition is not offered where a class of the portfolio gives no value to apply it to.
- A stress is checked at Save over the portfolios of every sensitivity that names its file, in the open projection and in others. A valuation that names the sensitivity runs it alone, and Save does not check that use.
- A sensitivity's shares by bond or bucket, and an earned rate for each product, take a typed number only.
- A stress that extends another stress runs right, but a rule both leave on Base shows on its page as each class's own, not as the class's figure.

- Prepayment does not depend on rates. Agency and non-agency RMBS and CMOs are brought in as external cash flows.
- Calls and balloon extensions are not valued as options. Market value and the analytics discount the contractual flows.
- A call is tested only on coupon dates, so a bond callable at any time is called on its next coupon date. Notice periods are ignored. A make-whole spread loads and is ignored, with a note in the load report.
- A balloon extends at most once.
- A tranche has no deal waterfall: no sequential pay, no loss allocation from the collateral, no interest shortfalls and no coverage tests. A CLO has no reinvestment period extension, refinancing or reset.
- An ABS has no collateral prepayment speed or loss model. A CMBS WAC coupon does not drift.
- Default rates are net of recoveries. There is no loss severity, no recovery lag and no rating migration. Loan to value, debt service coverage and property type are labels and affect no default rate.
- A floating coupon resets with no lag, lookback or day count.
- A strategy buys only bullet bonds. Duration matching and key rate matching strategies are not available.
- External holdings are never sold.
- A holdings field's table interpolates between rows only along years to maturity or tenor.
- Realized gains and losses are recognized in income at once. They are not deferred.

## 9. How it was checked

Two independent calculations rebuild the asset projection month by month from the holdings files, the assumptions, the scenario curves and the liability cash flows. They share no code with the engine and fail when a difference exceeds their tolerance.

The first runs a 20-year projection of whole life and fixed deferred annuity liabilities with three portfolios:

- invest new money by weight, with shortfalls sold pro rata;
- rebalance to a target mix, yearly, with shortfalls sold shortest first;
- invest new money by weight with two external holdings, one with a path per scenario and one with a single path and Apply defaults.

It compares every month's asset cash flows and trades, the analytics at two year-ends, and the external holdings' book yields, spreads, book values, market values and income. A fourth run is the invest-by-weight run with every policy left lapsing at the end of the last month: its last month's liability cash flow must differ from the invest-by-weight run's by the payment at the horizon alone, and the portfolio is rebuilt on it the same way.

Before it compares, the calculation checks its own bond and curve arithmetic against two reference figures. The price of a 10-year 6% semiannual bond at an 8% yield, 86.4097 per 100, is from Fabozzi's bond market texts. The margin of 0.9092% on a 5-year quarterly floater at a 1.00% spread, with its resets at forward rates, is the project's own earlier calculation, not an outside source.

The second runs the scheduled holdings on three scenarios (base, rates down, rates up) four ways: held to maturity with defaults that cut each payment, the same with accrued interest supplied, held with defaults that come off the balance, and investing new money by weight with pro rata sales. It covers sinking funds, principal schedules, calls, level-payment, interest-only and floating mortgage loans, prepayment and its penalties, balloon extension, the CMBS, CLO and ABS windows, book yields, market values, the analytics and net investment income. It also checks that the test holdings behave as described: the callable bond is called only when rates fall, the balloons extend only when rates rise, and only the tranche rated below A carries the warning.

Engine tests compare a closed form, month by month, for a sinking fund bond, a par call, a level-payment mortgage loan, mortgage prepayment, yield maintenance, balloon extension, a structured window, a CMBS window extension and a CLO with its reinvestment period and expected call. A card ABS with no window start is tested to equal the same bond as a bullet, and an external holding with a fixed bond's flows to reproduce that bond. The EBS default and downgrade cost method is tested against the Bermuda Monetary Authority's published example. Two VM-20 checks recompute the VM-20 default costs on made-up tables in place of the NAIC's. One rebuilds the projected par over three years for the nine shipped test holdings and three holdings with an option adjusted spread, on 12-row synthetic tables. It also recomputes the maximum net spread for the starting assets and the new money spread's grading at months 1, 13, 25 and 37. The other runs one zero-coupon bond over one year in a one-policy VM-20 reserve case. Both say they do not vet the basis. The scenario generators that produce the curves have their own independent check.

Among the features no independent check runs:

- selling longest first, or by gains or losses;
- the borrowing shortfall rule;
- sale priority tiers;
- the first trade at the valuation date;
- shares of spare cash that change by projection year;
- the long-term spread table for bought bonds;
- a target mix measured at book value;
- the multiplier of default rates by projection year;
- the EBS default cost tables in a full run.

Last reviewed: 2026-12-25, 0.3.1.
