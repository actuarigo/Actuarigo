# Asset file formats

A file format says how a holdings or cash flow file is written: whether its columns are separated by a
character or fixed width, which column gives each field, and how each value is written. Set one up under
**Assets › File formats › New file format…** from a sample of the file. Each format also says what the file holds.

## What a file can hold

- **Bond holdings:** one record per bond, fixed or floating, at the valuation date.
- **External asset holdings:** one record per asset whose cash flows a vendor projected (a mortgage pool, a
  private placement). Its asset id is the key into the cash flow file.
- **External cash flows:** one record per asset and date (or projection month), and per scenario when the
  vendor gives a path per scenario. See [External cash flow files](#/help/external_cashflows).

**Sector:** a label the asset outputs report by (treasury, agency, municipal, corporate, private, MBS,
mortgage, other). No calculation depends on it.

## The steps

1. **Sample file.** Choose a file in the format. The wizard guesses the separator, the rows to skip and
   whether the first row names the columns; change any guess.
2. **What the file holds.** One of the three records above.
3. **Match the fields.** Each field a run reads, and the column it comes from. Columns whose headers
   name a field are suggested (CUSIP for the asset id, Face or Current Face for par, BV or Amortized Cost
   for book value, MV or Fair Value for market value, Coupon, Maturity, Freq, Rating, Sector). A field may
   be the same for every row instead. Fields Actuarigo does not model (sinking funds, calls) are not
   offered.
4. **How each value is written.** Codes (coupon type: Fixed, FIX, F are fixed; Float, FRN, V are float),
   scales (a coupon written as 5.25 is percent: divide by 100), date formats and ratings.
5. **Columns to vary by.** Other columns the holding rules can vary by, such as issuer type, NAIC
   designation or portfolio manager.
6. **Check and save.** The sample is read as a run reads it: the rows accepted and rejected, why each
   rejected row was, and the holdings by kind and sector with their par, book and market value.

## Ratings

A rating column is read as written, or through a code table onto your portfolio's rating scheme
(letters: AAA, AA, A, BBB, BB, B, CCC, NR; or NAIC 1 to 6). **Use a preset** fills the table:

| Preset | Maps |
|---|---|
| S&P / Fitch → letters | AAA; AA+, AA, AA− → AA; A+, A, A− → A; BBB±, BB±, B± likewise; CCC±, CC, C, D → CCC; NR, WR and blank → NR |
| Moody's → letters | Aaa → AAA; Aa1–3 → AA; A1–3 → A; Baa1–3 → BBB; Ba1–3 → BB; B1–3 → B; Caa1–3, Ca, C → CCC; NR, WR and blank → NR |
| NAIC → naic | 1.A–1.G → 1; 2.A–2.C → 2; 3.A–3.C → 3; 4.A–4.C → 4; 5.A–5.C → 5; 6 → 6; bare 1 to 6 |

Every mapping is shown and can be changed. Notches are combined into the scheme's grades, so
assumptions by rating (defaults, spreads) cannot tell A+ from A−.

## Built-in formats

Holdings and cash flow CSVs whose headers are Actuarigo's own column names, and files of what a strategy
buys written the same way, are read through built-in formats, listed read only on the page.
