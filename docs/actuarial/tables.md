# Tables

The mortality tables and improvement scales shipped in `tables/`, with their sources. They are
examples for the test fixtures and the worked examples, not recommendations: every table a
projection reads is the user's input. The SHA-256 lets a reviewer confirm a file is the one listed.

| File | Source | SHA-256 of rate block |
|---|---|---|
| `tables/USA_Mortality/2015_preneed_basic_alb.csv` | SOA `preneed-mortality-report.xls`, sheets "Male" (the `M` block) and "Female" (the `F` block); layout `sex,issue_age,dur1,…,dur10,ultimate` | `270703fcbcef10c89d6a60dd4b35d90c619b1d81db570e5c5ef3ba214f13e6e0` (whole file) |
| `tables/USA_Mortality/2012_iam_period_anb.csv` | SOA table database (mort.soa.org), tables 2585 (2012 IAM Period Table – Male, the `male` column) and 2586 (– Female, the `female` column), ANB, ages 0–120 (the 2012 IAR base table); layout `age,male,female` | `394c97c01b099d9e4d58dcefd02c611568ef01d498dc6c739aae81582b412fbb` (whole file) |
| `tables/USA_Improvements/scale_g2_anb.csv` | SOA table database (mort.soa.org), tables 2583 (Projection Scale G2 – Male, the `male` column) and 2584 (– Female, the `female` column), ANB (XTbML), ages 0–105; layout `age,male,female` (a one-year scale) | `47b73a35698dee8c7902be1d6fcd62dccd4e87bb5d43fbe317ffb972fc625242` (whole file) |
| `tables/USA_Mortality/2017_cso_loaded_anb.csv` | SOA table database (mort.soa.org), 2017 Loaded CSO, ANB, select (25 years, issue ages 0–95 or 18–95) and ultimate (to age 120): composite tables 3287 (male) and 3288 (female), the blocks with blank `smoker` and `uw_class`; smoker distinct tables 3291, 3293 (male nonsmoker, smoker) and 3292, 3294 (female), the blocks with blank `uw_class`; preferred structure tables 3299–3301 (male nonsmoker super preferred, preferred, residual standard: `super_preferred`, `preferred`, `residual`), 3305–3306 (male smoker preferred, residual standard), 3302–3304 and 3307–3308 (the same for female); layout `sex,smoker,uw_class,issue_age,dur1,…,dur25,ultimate`, 16 blocks | `10917f87f975835a02c5ef07603d6c8caf0de1ea34219b3bbd154d7e4145ac37` (whole file) |
| `tables/USA_Mortality/2015_vbt_anb.csv` | SOA table database (mort.soa.org), 2015 VBT base tables, ANB, select (25 years) and ultimate (to age 120): unismoke tables 3273 (male) and 3274 (female), issue ages 0–95, the blocks with a blank `smoker`; smoker distinct tables 3265, 3267 (male nonsmoker, smoker) and 3266, 3268 (female), issue ages 18–95; no relative risk tables; layout `sex,smoker,issue_age,dur1,…,dur25,ultimate`, 6 blocks | `9b1f11ba7c495506f00f7486ad0f71966a3ea81b6cba76a3b79c3ba957cf5438` (whole file) |
| `tables/USA_Mortality/1980_cso_ultimate_alb.csv` | SOA table database (mort.soa.org), table 41 (male) and table 35 (female), 1980 CSO ALB; layout `age,male,female` | `96f5321426f14ce9ac7b9ed9fbb2809c875ad89bc38ddf425ae83072116c921e` |
| `tables/USA_Mortality/2001_cso_anb.csv` | SOA table database (mort.soa.org), 2001 CSO select and ultimate, ANB, select 25 years, ultimate to age 120: composite tables 1136 (male) and 1139 (female), the blocks with blank `smoker` and `uw_class`, select issue ages 0–95; smoker distinct tables 1137, 1138 (male nonsmoker, smoker) and 1140, 1141 (female), the blocks with blank `uw_class`; preferred structure tables 1076–1078 (male nonsmoker super preferred, preferred, residual standard: `super_preferred`, `preferred`, `residual`), 1079–1080 (male smoker preferred, residual standard), 1081–1083 and 1084–1085 (the same for female); smoker distinct and preferred select issue ages 16–95. Not carried: the SOA's select rows for issue ages 96–99 (they stop at age 120, so have no ultimate rate at issue age + 25) and, in the smoker distinct and preferred tables, issue ages 0–15 (they start at the duration that reaches age 16); layout `sex,smoker,uw_class,issue_age,dur1,…,dur25,ultimate`, 16 blocks | `190ecace927960b2280f8356bdcb3258cc142d191d58468f72bf42c44a360b0a` (whole file) |
| `tables/USA_Mortality/2001_cso_alb.csv` | As the ANB file, from the ALB tables: composite 1514 (male), 1515 (female); smoker distinct 1516, 1518 (male nonsmoker, smoker), 1517, 1519 (female); preferred structure 1096–1105 in the ANB file's order; the same issue ages carried and left out | `dee7a32f1a553719d09ba677830638b2777c902b330ad167e46dbda83cd439e9` (whole file) |
| `tables/USA_Mortality/2017_cso_loaded_alb.csv` | SOA table database (mort.soa.org), 2017 Loaded CSO, ALB, select 25 years, ultimate to age 120: composite 3289 (male), 3290 (female), issue ages 0–95; smoker distinct 3295, 3297 (male nonsmoker, smoker), 3296, 3298 (female); preferred structure 3309–3311 (male nonsmoker super preferred, preferred, residual standard), 3315–3316 (male smoker preferred, residual standard), 3312–3314 and 3317–3318 (the same for female); smoker distinct and preferred issue ages 18–95; layout as the ANB file, 16 blocks | `ed35be8d81613a766aa59969f0d6510817312256e3f1afb7f1e053a44f27a412` (whole file) |
| `tables/USA_Mortality/1980_cso_alb.csv` | SOA table database (mort.soa.org), 1980 CSO ALB, ultimate only: composite 41 (male), 35 (female), ages 0–99, the blocks with a blank `smoker`; nonsmoker 43, 37 and smoker 45, 39, ages 15–99; q = 1 at 99 in every block; layout `sex,smoker,age,ultimate`, 6 blocks. The composite blocks equal `1980_cso_ultimate_alb.csv`, which stays as it is | `36eb6b01de03f1e1f276f2ffc32fe3cb472bbf228a3a85f95d1b37669586898b` (whole file) |
| `tables/USA_Mortality/1980_cso_anb.csv` | As the ALB file, from the ANB tables: composite 42 (male), 36 (female); nonsmoker 44, 38; smoker 46, 40 | `e2cb696767cfccd9e9553323a7fb5d81f380892e00f27511e65781328fb77bf7` (whole file) |
| `tables/USA_Mortality/1980_cet_alb.csv` | SOA table database (mort.soa.org), 1980 CET (extended term) ALB, ultimate only: composite 29 (male), 23 (female), ages 0–99; nonsmoker 31, 25 and smoker 33, 27, ages 15–99; q = 1 at 99; layout `sex,smoker,age,ultimate`, 6 blocks. The SOA's separate "1987 Addendum Variant" male nonsmoker tables (55, 56) are not shipped | `542032218304cdf2e0676eff17a319d215c37a8803270c100675170123ce89bd` (whole file) |
| `tables/USA_Mortality/1980_cet_anb.csv` | As the ALB file, from the ANB tables: composite 30 (male), 24 (female); nonsmoker 32, 26; smoker 34, 28 | `baeee6b80c5f7865e122fbb409b69bd87bf9c77400570f57944005db94e8e5be` (whole file) |
| `tables/USA_Mortality/1980_cso_selection_factors.csv` | SOA table database (mort.soa.org), 1980 CSO ten-year selection factors (multiples of the 1980 CSO rate, not rates of death), tables 48 (male, issue ages 0–65, "65 and over") and 47 (female, 0–70); the `ultimate` column is 1.00, from the SOA record's note "for policy years 11 and over the selection factor is always 100%"; layout `sex,issue_age,dur1,…,dur10,ultimate`, 2 blocks; not read by any method yet (Regulation XXX is deferred) | `68dbaff690e9ce442714295f41c82eff650ac4b642a4f648f28ed46ee7158d9a` (whole file) |
| `tables/USA_Mortality/annuity_2000.csv` | SOA table database (mort.soa.org), Annuity 2000 (the loaded valuation table, not the basic table), tables 887 (male, the `male` column) and 886 (female), ages 5–115, q = 1 at 115; the SOA's record does not state an age basis, so the file name gives none; layout `age,male,female` | `4d22cf5de27c0851f3fc252b4a2c2d0edcb7409a3ace5819220e7ab5c6a7942a` (whole file) |
| `tables/USA_Mortality/1983_table_a.csv` | SOA table database (mort.soa.org), 1983 Individual Annuity Mortality table (the SOA's record: "also known as 1983 Table 'a'"; the loaded table, not the basic), tables 830 (male) and 829 (female), ages 5–115, q = 1 at 115; no age basis stated, as for Annuity 2000; layout `age,male,female` | `c0c8cec78742961e43cb8e89b611ac4fe7ca07e15da004151a941c4dd4bd32f3` (whole file) |
| `tables/USA_Mortality/ssa_2023_period_alb.csv` | US Social Security Administration, Office of the Chief Actuary, Actuarial Life Table: period life table for 2023, as used in the 2026 Trustees Report (https://www.ssa.gov/oact/STATS/table4c6.html, certified 2026-05-28; the undated URL moves to the next edition each year): death probability q_x, male (the `male` column) and female (the `female` column) at exact age x, ages 0–119 (US general population, not insured lives). Checked against the page's published lives and life expectancies at ages 0, 40, 65 and 100 | `c64d263665507493e8477019c01e3369f4fa76829c4bfc554ff88150126bd927` (whole file) |
| `tables/no_mortality.csv` | Not a published table: q = 0 at ages 0–120, for products tested without deaths (the GUI's default for a new product) | `9ff49a0be4fec5ae1673df179dd4eff476832dc632500f747f9e8a0dcca9f8e0` (whole file) |
| `testdata/ul_coi_select_ultimate.csv` | Not a published table: made-up COI rates per 1,000 a year (select 3 years, ultimate to age 120) for the UL and ISWL test fixtures and the UL, IUL and ISWL worked examples (the same rates as the starter IUL's `coi_select_ultimate.csv`); read as the guaranteed basis on an ISWL; a COI charge, not a mortality table | — |
| `testdata/ulsg_coi.csv` | Not a published table: made-up shadow account COI rates per 1,000 a year (select 3 years, ultimate) for the ULSG fixtures and the UL and IUL worked examples | — |
| `testdata/ul_sc_per_1000.csv` | Not a published table: a made-up surrender charge per 1,000 of face by issue age and policy year (10 years) for the UL fixtures and the UL, IUL and ISWL worked examples (the same as the starter IUL's `surrender_charge_per_1000.csv`) | — |
| `testdata/par/pua_purchase_rate.csv` | Not a published table: a made-up single premium per 1 of paid-up whole life by attained age 0 to 130 (a whole life net single premium at 4% on 40% of the 2015 Preneed Basic male ultimate rates, all dead at 130; `testdata/par/README.md`), for the participating and ISWL fixtures and the ISWL worked example's increased sum assured purchase rate | — |
| `testdata/par/pua_cash_value_rate.csv` | Not a published table: 95% of the purchase rate to age 89 and 100% from 90, for the same fixtures and the ISWL worked example's increased sum assured cash value | — |

The four combined files (the preneed, 2012 IAM, Scale G2 and SSA 2023 tables) were built from the
one-sex files listed here before with `tools/combine_tables.py`, which copies every rate as written
and checks that splitting the result back gives the original rates exactly; split back
(`tools/combine_tables.py split`), each gives its one-sex file byte for byte. The 2017 CSO and 2015 VBT files were
built from the SOA's XTbML files for the tables listed, with `tools/combine_tables.py keyed`
(a `.xml` cell): each select row is the issue age's 25 select rates and the ultimate rate at issue
age + 25, every rate copied as written (including the XTbML's `9E-05` style), and the script checks
that the rows give back every select rate and every ultimate rate a life on the table reaches
(ultimate rates below the first issue age + 25, which no life on the table reaches, are not
carried). The XTbML files were the SOA's as bundled in MortalityTables.jl v0.12.0
(`src/tables/SOA/t<number>.xml`, 2020; the 2017 CSO files say "Data verified: 07/2018", the 2015
VBT files "Data Certified: 07/2018"), as mort.soa.org could not be reached from the build
environment; compare the SHA-256s above after rebuilding from a fresh mort.soa.org download before
relying on the files. The preneed tables
are © 2017 American Academy of Actuaries and Society of Actuaries. The SSA tables are US
government works (public domain).

The tables added on 2026-11-04 (USL01_1d: the 2001 CSO, the 2017 CSO ALB, the 1980 CSO smoker
distinct and ANB, the 1980 CET, the selection factors, Annuity 2000 and the 1983 Table "a") were built
from XTbML files downloaded from mort.soa.org on 2026-11-04, with `tools/combine_tables.py keyed`
(a `.xml` cell; `FILE.xml@16-95` and `@0-95` for the 2001 CSO's carried issue ages) or `columns`.
Every rate in each file was then checked, by a script that reads the XTbML directly, to equal the
SOA's text exactly. The same check found `1980_cso_ultimate_alb.csv` equal to tables 41 and 35.
These are reference copies of published tables, not defaults: every valuation basis names its table.

## Made-up tables in the fixtures and examples

Not published tables, made up for testing or illustration, and labelled so where they are used:

| File | What it is |
|---|---|
| `testdata/plt_tables/made_up_uw_{male,female}_{nonsmoker,smoker}_anb.csv` | The post-level term fixture's underwritten tables: 25-year select and ultimate, age nearest birthday, issue ages 0 to 95. Ultimate rate at age a = 0.00035 + 0.0000185 × e ^ (0.0935 × a), × 0.8 female, × 2.0 smoker, capped at 1, and 1 from age 120; select rate at issue age x, duration d = (0.40 + 0.60 × (d − 1) / 25) × the ultimate rate at x + d − 1. They stood in for the 2015 VBT before it was shipped. SHA-256: female nonsmoker `21162a7fa2bd7290966c140cd19c8fb050d91de60c919b795017906b5163d361`, female smoker `4caf6dfa415265d9f3cec689e912b16a15644739865a6761f8d08e50dcf68a4a`, male nonsmoker `39d3936d5a079c7e6e541da57944b2f090240597192972241b3efc4fecc09a9d`, male smoker `7aaa2352c0d86e2b9dcb64e1a94ebf51c128c7119209cc05fc0df4767b57d0d8` |

The post-level term fixture's shock lapse table takes its points at jump ratios 1.5 (16.6%) and 2.5
(30.6%) from the 2014 SOA post-level term study's T10 duration-10 rates at the band midpoints, as
the term illustration review quotes them (not yet checked against the report); its later points
are made up.

Last reviewed: 2026-11-04 (USL01_1d's tables); before that 2026-10-22, main at 16bc03e (the ISWL worked example's tables; the whole life and IUL example tables at 390c539).
