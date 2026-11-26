# US statutory

These calculations have not been vetted. Do not rely on them for valuation reporting.

One statutory valuation per legal entity (US_overview D1, D4). Its chapters sit side by side:
legacy formula reserves (`legacy/`), VM-20 (`vm20/`) and, in a later version, VM-22. The rule
table `methods.csv` gives each in-force record its chapter by the line's product, the record's
issue date and the entity's elections; inside a chapter, its own steps value it. Every row of the
rule table is to be confirmed against VM Section II, which is not in the reference library (open
question 2).

This folder is the program's: it is built into Actuarigo (`regimes/regimes.go` embeds it), and a
valuation names it as `basis: us_stat`. Nothing is copied into the model; the program writes these
files into the model's run store and a close snapshots them like any input.

- **Legacy** values its records on each line's own statutory formula basis (the line's
  `reserves:` file): CRVM, CARVM, the payout and preneed methods the line is set up with. The
  block's legacy reserve is the sum of its lines'; the entity's is the sum of its blocks'.
- **VM-20** values its records as VM-20 Section 2.A sets out (below).
- **VM-22** is not available in this version. Its contracts issued 2026 to 2028 read legacy while
  the entity has not elected VM-22 early (the transition, VM-22 2.B); a record VM-22 must value
  is a requirement.

The model supplies its inputs only: each entity's elections (`settings: elections`, a list per
entity; blank: none, every transition taken), and under the valuation file's `us_stat:` key the
asset split driver and the VM-20 subgroups, exclusion-test groups and test elections (blank:
each block alone; the tests run).

## Coverage

These calculations have not been vetted. Do not rely on them for valuation reporting.

Each supported chapter has a method for every product the rule table sends to it
(`TestRuleTableHasAMethod`), and one model holding them all values every record
(`testdata/reporting/us_stat_all_products`, `TestUSStatAllProducts` and `TestUF4ValuesAllProductsTogether`). Each method is unvetted.

| Product | Legacy formula reserve | VM-20 net premium reserve (2020 issues on; 2017-2019 by election) |
|---|---|---|
| Term | CRVM, Model 830 (XXX) | Term (3.B.4), with the cash surrender value restrictions below |
| Whole life, endowment | CRVM or net level, with the SVL deficiency reserve and cash value floor | All Other (3.B.6), the CRVM basic reserve on VM-20's table |
| Preneed | CRVM or net level on the preneed bases | Legacy applies to every rule-table row |
| Universal life with a secondary guarantee | Model 585, Model 830 §7 and AG 38 Method I for supported designs | ULSG (3.B.5), including the specified amount plus fund death benefit |
| Universal life without a secondary guarantee | Model 585, including the specified amount plus fund death benefit | All Other, Model 585 on VM-20's table and rate |
| Indexed universal life | Model 585 on AG 36's CRVM with updated market values, with or without a supported secondary guarantee. Hold at least the Model 585 reserve without indexed benefit | All Other (3.B.6) without a secondary guarantee and ULSG (3.B.5) with one. The net premium reserve uses the close's option market for named indices |
| Interest-sensitive whole life | Model 585 as fixed-premium universal life, including the specified amount plus fund death benefit | All Other, the same method on VM-20's table and rate |
| Payout annuity | Payout reserve (AG IX series) | Legacy while the VM-22 transition applies |
| Fixed deferred annuity | CARVM (AG 33) for single or flexible premiums, market value adjustment, a single-life GLWB, and change-in-fund with fund by deposit year, including combinations | Legacy while the VM-22 transition applies |
| Fixed indexed annuity | AG 35 CARVM-UMV for supported single or combined strategies, monthly average or monthly sum, free withdrawals with a guaranteed minimum, market value adjustment, change-in-fund, and a single-life GLWB with a benefit-base or account-value fee | Legacy while the VM-22 transition applies |

Participating paid-up additions use the base policy's reserve basis. CARVM and AG 35 test immediate annuitization on policy anniversaries, including issue. The statutory methods leave out records on extended term cover or eligible to elect it, and records with attached term riders on either life. For other attached riders, they retain the base policy reserve and count the affected records once per line. Term VM-20 also leaves out records with a nonzero cash surrender value from issue or a cash surrender schedule that cannot be inspected through its required horizon. Mid-terminal timing is refused when the reserve basis loads while its accompanying unearned premium reserve is unavailable.

## The VM-20 chapter

These calculations have not been vetted. Do not rely on them for valuation reporting.

The chapter (`vm20/plan.yaml`) follows VM-20 of the Valuation Manual (Jan. 1, 2026 edition) in
these steps:

1. **Reserving categories** (2.A): each record is Term, ULSG (a universal life or indexed universal life record with a secondary guarantee) or All Other (`vm20/categories.yaml`).
2. **Exclusion test groups** (6): the groups the valuation names (`us_stat: vm20:
   exclusion_groups`), blank each category within each block.
3. **Net premium reserve** (3): each policy's NPR on the chapter's own basis
   (`vm20/reserves/vm20_npr.template.yaml`: Term 3.B.4, ULSG 3.B.5, All Other 3.B.6; the 2017 CSO,
   3.C.1), its interest rate (3.C.2) set from the Moody's averages and seed the valuation gives
   (`npr_rates`). The policy minimum NPR is the NPR less the credit for reinsurance ceded (3.E,
   8.B), both at the valuation date; the due and deferred premium asset is 2.A.1.c's.
4. **Prudent estimate** (9): each product's own assumptions, with the valuation's overlay of
   margins (`prudent_estimate`: mortality by 9.C's grading and margins, lapse and expense margins
   as the company sets them; VM-20 prescribes no lapse or expense numbers, so none ship).
5. **Exclusion tests** (6): the stochastic exclusion ratio test on the 16 prescribed scenarios
   (6.A.2), using starting assets less each scenario's discounted terminal asset value, with the same
   discount convention
   as the deterministic reserve, and the deterministic exclusion test (6.B; never for Term, 6.B.1.b), each group on its
   own. A group certified through a test, or a test the valuation does not run, is the election. The valuation explains why it sets aside deterministic certification for a group with a material secondary guarantee or indexed universal life. A material guarantee requires the deterministic reserve. Indexed universal life can still pass the net premium test.
6. **Deterministic reserve** (4.A, 7.G.1): scenario 12 starting assets less the discounted terminal asset value,
   with the starting assets within the
   collar of the reserve (7.D.3: no less than 98% of it,
   no more than the largest of 102% of it, the group's net premium reserve net of its due and
   deferred premium asset, and zero), less the allocated PIMR;
   for every group that does not pass both tests (6.B.1.a: a group not excluded from the
   stochastic reserve is deemed to fail the deterministic test).
7. **Stochastic reserve** (5, 7.G.2): the prescribed stochastic scenarios, discounted at the
   1-year Treasury rate × 1.05 (7.H.4), CTE 70 of the scenario reserves (5.D), plus the additional
   amount (5.E) less the allocated PIMR (5.F); for every group that does not pass the stochastic
   exclusion test.
8. **The alternative investment strategy** (7.E.1.g): the deterministic and stochastic reserves
   each also under reinvestment in public non-callable corporates, half A and half AA, at the
   company strategy's weighted average life (`vm20/alternative.yaml`), the larger taken; not run when the valuation elects
   the demonstration (`elections: alt_strategy_demonstrated`).
9. **By category** (4.C, 5.G): in a group of two or more categories, each category's deterministic
   reserve on its own (the group's allocated to them in proportion) and its stand-alone stochastic
   reserve under the company and available alternative strategies, with the greater amount used.
10. **Minimum reserve** (2.A): per group and category, the sum of the policy minimum NPRs plus the
    excess, if any, of the deterministic reserve (or the greater of the deterministic and
    stochastic reserves) over the NPR less the due and deferred premium asset; the categories
    summed to the entity.
11. **Before reinsurance** (8.D): the same steps with the gross projections, each with its own
    exclusion tests; the credit for reinsurance is the pre-reinsurance reserve less the minimum
    reserve.
12. **Allocation** (2.C): each group's category reserve to its policies in proportion to their
    minimum NPRs, the excess only within the group that produced it; written per policy in the
    close's `vm20_reserves.csv` and summed to each block (the block's statutory reserve is legacy
    plus VM-20) and entity (balances `vm20_<category>`, `vm20_<category>_pre`,
    `vm20_reserve_pre`, `vm20_credit`).

The asset rules are VM-20's default costs (9.F; `vm20/assets.yaml`, Table K shipped); NAIC Tables
A and F to I are published each quarter and are not shipped: the company names them in its own
asset rules file (`us_stat: vm20: asset_rules`), which is used in place of the built-in one.

What the company supplies, each blank declared: the NPR's Moody's averages and seed (blank: the
NPR cannot be calculated, and the close says so), the prudent-estimate overlay (blank: none), the
asset rules (blank: the built-in), by group the stochastic reserve's additional amount and the
allocated PIMR (blank 0), and the elections (blank: every test runs, both strategies run).

## Limitations

These calculations have not been vetted. Do not rely on them for valuation reporting.

What this version of US statutory does not do, or does with a stated simplification:

- **Unvetted.** Every output (the close's results, its information, `balances.csv`,
  `vm20_reserves.csv`, `movements.csv`) carries the notice above.
- **The rule table is unconfirmed** against VM Section II (scope, the operative date and its
  transition, preneed and the other exclusions), which is not in the reference library: every
  row of `methods.csv` is to be confirmed. New business (a line with no in-force file) falls in no
  chapter and is not valued under US stat.
- **Legacy formula reserves** are each line's own statutory basis on the records the rule table
  sends to legacy, as the line's `reserves:` file values them, before and after reinsurance ceded:
  the credit is the coinsurance ceded reserve plus the one year term reserve on a YRT treaty's
  ceded amount at risk, and the legacy chapter's reserve is after it (balances `legacy_reserve`,
  `legacy_reserve_pre`, `legacy_credit`; the entity's `reserve_pre_entity`).
- **Named indices (UF P3).** Scenarios and rates maps each named index once per valuation to
  a published scenario file's equity fund column. Each VM-20 set compounds that column's monthly
  Price returns and pairs them with the interest paths from the same file. Ordinary, legacy and NPR
  projections use the model's ordinary index input. A blank mapping leaves business crediting on
  that index out of VM-20. A set missing a mapped column leaves the affected group's result
  unavailable for that set. An unavailable exclusion test grants no exclusion. A required missing
  reserve leaves the group's minimum and policy allocations unavailable (VM-20 §§6.A.2, 7.G).
- **Option pricing for IUL (UF P4).** The close supplies a common risk-free rate and a volatility
  and dividend yield for each named index, as annual decimals. A blank common rate or either blank
  index input leaves the affected index at the floor without option cost, reported once. Fixed-growth
  strategies without a named index keep the floor on the generated VM-20 basis. Legacy uses its
  band-wide market inputs unless the band gives a per-index market. AG 36 uses CRVM with updated
  market values, holds valuation-date allocation for later terms, and floors the reserve at Model
  585 without the indexed benefit. The company handles AG 36's option-assumption certification.
- **Free withdrawals and a guaranteed minimum (UF P5, D7).** Each free withdrawal reduces the
  minimum pro-rata, in the proportion the withdrawal bears to the account value immediately before
  withdrawal. A depleted account pays nothing and preserves its minimum. Probability cells average
  the remaining minimum when paths are compressed.
- **Indexed annuity designs (UF P5–P6).** The next monthly average or monthly sum term uses a
  moment-matched conditional option, and later terms use expected credit. Between indexed resets,
  the grid combines monthly proportional charges into an affine adjustment. Several strategies on
  one index and one term are valued together with fixed accounts. Otherwise, each is valued on
  its own at its share of the contract and the values are added. The label states which reading
  applies (AG 35, Attachment 1).
- **Market value adjustments (UF P6, D10).** An indexed annuity uses the fixed account's guaranteed
  reference rate or the contract's explicit rate. If neither applies, the adjustment is zero.
  A blank adjustment period means the guarantee period. The statutory band chooses Plan Type A
  or B (blank: B) and values surrender on one of three readings: adjustment taken as zero (blank),
  held at the valuation-date share during the period in progress, or bounded at the most favorable
  contractual amount (A-820 §8c(v), AG 33).
- **Change in fund.** Benefits are split in proportion to the reported deposit-year fund shares.
  Each share uses its deposit year's rates. The discounted streams are added before selecting the
  greatest. An indexed option is accumulated on each part's rate. Without reported shares the
  issue year applies to the whole fund. The issue-year surrender rate also applies to future minimum
  redeterminations where the rate is unknown (AG 33 §5).
- **Single-life GLWB (UF P7).** A partly withdrawing cell is valued as two pools. Each pool
  elects its own stream and the results are weighted by lives. Income starts at future anniversaries
  or continues for a withdrawing pool, with annual arrears. The fund finances withdrawals at
  the surrender rate until depleted and the remaining payments are valued as a life annuity at
  the Plan A rate. Future fixed deferred credited-interest roll-ups use the current guaranteed
  declaration, then the floor. For change-in-fund the post-grid lifetime payment is converted
  at the issue-year Plan A rate and discounted on the deposit-year shares (AG 33 §§4–5).
- **Several secondary guarantees (UF P8, D8).** Each secondary guarantee's reserve is calculated
  separately and the greatest is held, compared with the fund leg under VM-20 §3.B.5 or the
  applicable legacy Model 585 or AG 36 reserve. VM-20 §3.D.2 floors apply after the comparison.
- **Yearly renewable term ceded on VM-20 ULSG (UF P8, D9).** The credit is a one-year term reserve
  on the ceded amount at risk, using the guarantee leg's §3.C.1 mortality and §3.C.2.b valuation
  rate even when the fund leg produces the greater reserve (VM-20 §§3.E, 8.B).
- **Records still left out.** The close counts and describes each refusal by reason while valuing
  the remaining records. These include AG 38 Method II and guarantee tests involving policy loans
  or unsupported shadow charges or credits, legacy secondary guarantees when the fixed-face
  Model 830 §7 or AG 38 Step 2 stream would need a fund-dependent death benefit, universal life
  death benefit option C, fixed indexed annuity strategies using specified term returns, AG 36
  strategies outside the supported point-to-point option types, an indexed GLWB roll-up on credited
  interest, and GLWB income increases on credited interest. A joint-life GLWB still fails at
  product load. A contract VM-22 must value is counted and reported while the rest of the close
  runs. It remains an open sign-off requirement. During the 2026–2028 transition an eligible
  contract is valued under legacy unless the entity elects early VM-22 use (VM-22 §2.B).
- **Not available:** asset adequacy analysis (VM-30), AVR and IMR, risk-based capital, tax
  reserves, the Blue Book and the statement's packs, the PBR actuarial report and VM-31.
- **The deterministic reserve and the stochastic exclusion ratio test discount at the earned rate**
  (7.H.3). When the monthly earned-rate base is too small, the solve discounts at the borrowing
  rate in the asset rules. The valuation does not compare that rate with the modeled reinvestment
  rate.
- **GOES scenarios are imported**, never generated, and their file layout has not yet been checked
  against a published file; the phase-in of the 2026 scenarios (2.J) is not built.
- **Mortality:** credibility is typed, not calculated (9.C.5); the margin increases for
  uncertainty and the company's own margins where the prescribed ones are not adequately
  conservative (9.C.6.d–e) are not built; the 6.B.5.d mortality in the deterministic exclusion
  test is not applied.
- **Not built:** scenario reduction (2.G), hedging and derivative programs (7.K), revenue sharing
  (9.G), separate accounts (2.F).
- **Simplifications:** the stochastic reserve's aggregation subgroups (5.A) solve together only
  where an exclusion test group spans their blocks. The valuation calculates blocks split across
  exclusion test groups separately and explains the split once. A subgroup of two or more categories gives each
  category its stand-alone stochastic reserve (5.G), so its offset reaches no category's minimum
  reserve; the
  deterministic reserve proportions of 4.C use each category's stand-alone company strategy; amounts and the
  alternative's split by category are in proportion to the categories' NPR; the NAIC tables are
  named in the company's asset rules file, so a new close's tables move the analysis of change's
  model and methodology row, not its economic one.
- **New York** (or any state's) departures from VM-20 are not modelled: an entity's jurisdiction
  is a label.
- **Outside this series:** VM-22, joint-life GLWB, AG 38 Method II, AG 36's implied guaranteed
  rate and updated average market value methods, structural changes on universal life, the
  upper-end starting asset collar as an additional UF change (the existing VM-20 collar is
  described above), the deterministic exclusion test's own mortality (6.B.5.d), stochastic
  reserve aggregation across blocks, sign-off, analysis of change, and a detailed output page.
