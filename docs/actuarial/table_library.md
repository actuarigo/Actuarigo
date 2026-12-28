# Tables

A model's tables are CSV files: mortality, improvement, lapse and other rates that inputs read by name. This document covers where a model's tables are, what a table file holds, the tables shipped with the program, and how tables go to and from Excel.

Rates are decimals: 0.045 is 4.5%.

## 1. A model's tables

The model's tables are every table file the model names and every CSV file in the model's tables folder. A table is named by a product's assumptions, a treaty, an asset class, a reinvestment strategy, a sensitivity, a reserve or nonforfeiture basis, or a valuation's files. A table named by a file that a product's assumptions extend counts too. A close is never read.

The Tables view, under Liabilities › Tables and Assets › Tables (the same page), lists them in four columns, each narrowing the next:

| Column | Holds |
|---|---|
| Where | This model, and the Library of shipped tables |
| Group | The tables' tags: each kind, with what its tables are for under it |
| Table | The tables in the group, each with a small label |
| Details | The name, the source, Tagged, Folder, Shape, Used by and the first rows |

A search box at its head searches every table of every place, by name, file name, tag, source and folder. Its head also counts the tables in the model and in the library.

A table's small label is its kind, or one of these:

| Label | Meaning |
|---|---|
| In use here | The table the input names now (from an input only) |
| In this model | A library table the model has a copy of |
| Not used | A file in the tables folder that nothing names |
| File not found | A file the model names that is not on the disk |

Used by lists every place that names the table, each a link where a page shows it. Open the full table opens the table's page from the first place that uses it. A table used in more than one place says so first: "A change here applies to both places that use this table." A table that a product's legacy US statutory settings file reads is used by that product, as "<product> › Legacy US statutory settings", and links to the Settings file row of its Valuation settings. A table used only where no page shows it, such as a reserve basis's table, says it is changed in its file.

### Choosing a table for an input

Every Table… in a field's source menu, and the pick on a table's page, opens the same browser over the page, headed "Choose a table" with the input's place beside it. Its Where column has This folder (the folder the input's file is in), This model and the Library. An input that takes a table of a set shape has Tables of this kind in place of This folder. The browser opens on the table the input names now. With none, it opens on the first place that has a table, else on the Library at the kind of table the input takes. The mortality, improvement scale and lapse inputs each declare a kind. The browser lists that kind first and never hides another.

At the foot of the Where column are New table… and Choose a file…. A table picked on a sensitivity's page is named relative to the sensitivity's file. At the foot of the details are Open the full table and Use this table. Using a library table copies it into the model first, as section 3 describes.

A table picked outside the model's folder is copied into the model's tables folder, and the input names the copy. The run reads the copy, so a later change to the original does not reach the model until the table is picked again. The same table picked again uses the copy already there, and a different table of the same name is copied under a new name. A file larger than 100 MB, one that is not a CSV file and one that cannot be read as a table are not copied, and the page says why. An input that already names a table outside the model still reads it there. Only tables are copied: an in-force file, a holdings file, a scenario set, a strategy's file and a valuation's supplied file are named where they are.

The arrow beside a table opens the table of that part alone: one scale of a mortality improvement, one rate of a rider, or the table of one rule. Where a rider's rate varies by rules, its table picker does not offer Open the full table, and the arrow beside the rule does. On a sensitivity, a table opens read only until Change it in this sensitivity copies it.

A table is named by a path from the file that names it, with forward slashes, on Windows and on a Mac. A backslash in a relative path is read as a folder separator on both. A full Windows path is not found on a Mac: the message says the path is on a Windows computer, and the table is chosen again.

### Tags

A table may carry two tags: its kind and what it is for. Neither changes a run.

| Tag | Values |
|---|---|
| Kind | Mortality, Mortality improvement, Lapse, Asset, Margin or Other. A blank, or a word not on the list, is Other. |
| For | Free text, such as life, annuity or VM-20 |

A table's page has a Kind row and a For row. A tag the table's own header leaves blank is taken from its folder inside the model's tables folder, and the page shows "from its folder" beside it:

| Folder | Gives |
|---|---|
| First folder named for a kind (such as lapse) | The kind |
| First folder with any other name | What the table is for |
| Second folder, under a folder named for a kind | What the table is for |

A tag written in the header always wins, each tag on its own. The folder never changes the file.

## 2. What a table file holds

A table file is a CSV file. Header lines may come before its first row. They start with a line that declares the table, and each later line sets one setting. Free comment lines are kept as the table's notes and are not read.

| Setting | What it holds | Changes a run |
|---|---|---|
| Name | The name a page and a workbook show | No |
| Kind | One of the kinds in section 1 | No |
| For | What the table is for | No |
| Source | Where the rates come from | No |
| Table date | The date the rates apply at | Only as below |
| Prescribed | yes for a table a regulation prescribes | No |
| Units | rate, per 1,000, multiple or amount | It is checked |
| Between rows | Step or Interpolate on supported axes. Step when no eligible axis remains. A table by both attained age and issue age interpolates along attained age only and steps along issue age. | Yes |
| Index across columns | yes for a table of one index drawn across the columns on its page. The file is still one row per index value. An export to Excel does not carry it, and an import keeps it. | No |
| Past last row | hold | Yes |
| Past last column | hold, or continue by attained age | Yes |

A setting the table's input sets for itself wins over the file's reading rules. A blank setting leaves the input's own default in force. For a mortality table, Hold keeps the last policy-year rate for later durations. When a continuation setting is changed from Tables, the applicable table reference is updated.

A table imported from Excel also records the workbook's file name, the date of the import and a fingerprint of its rows, settings and notes. None of these changes a run. The table's page and the Tables view show them in one line: "Imported from Q3 assumptions.xlsx on 2026-11-30."

Where prudent-estimate mortality has no date for its company or industry table, the rates are improved from that table's own table date. Of the shipped tables, only the 2015 VBT has one, 2015-07-01.

### Checks when a table is read

- A setting with a misspelled name, or a value outside its choices, is an error that names the line.
- The units are checked against the input that reads the table: mortality, cost of insurance, yearly renewable term, lapse and withdrawal rates, the standard assumption tables, spreads, default costs and curves, and any table read for a field declared as a rate or a multiplier. A table that declares other units is refused. A table that declares none is read in the input's usual units. Values are read as written and never converted.
- Every number must be finite.
- A policy year must be a whole number from 1. Rates by policy year run 1, 2, 3 and on with no gap.
- A table picked for one number needs the column its input reads, headed value.
- A table saved from its page is checked as the product or asset class that names it reads it. If the save would stop that file from loading, it is refused and the table is put back.
- Text that is not a number in a heading, an index or a value refuses the save, which names the cell, also when the file already held it. A blank or repeated index is left out, and the page says so. A rate or year emptied in the middle of a list is refused, and the last one emptied goes with its row.
- When something else keeps the product from being read far enough to check a table, the table is saved and the page says it could not be checked, and why.
- A block pasted from a spreadsheet fills down and across from the cell it is pasted in, and adds rows. A block with more columns than the table has from that cell is not pasted.
- A table the input cannot read, because of its units or because it is empty, shows the reason and no grid.
- A table that already holds a number its input cannot take opens with one note that says so. A valuation's and a treaty's table pages do not have the note.
- Rows of one combination written with two spellings of a sex, underwriting class or smoker status, such as M and male, are an error naming both lines.

### Indexes and key columns

A table's index columns are found by their headings: policy year, attained age, issue age, calendar year and projection year. A table may step along one index, or two in long form with one row for every pair. A row applies from its index value until the next row's. Before the first row the first applies, and past the last row the last holds. Attained age is issue age + policy year − 1, and it steps at the policy anniversary.

| Input | How a table by calendar year or projection year is read |
|---|---|
| Read month by month | Each month's row |
| Computed once a policy year, such as an annual rate spread over the year's months | The row in force at the policy anniversary |

Decrement rates such as lapse are of the second kind: their calendar year and projection year follow the policy's anniversary.

An input read once for each policy takes the lowest row of its block, whatever the index. The mortality of the statutory reserves, of prudent-estimate mortality and of the Model 805 maturity income takes a table by attained age, or by issue age and policy year, only.

An issue age outside the rows of a mortality or cost of insurance table stops the run.

An index left out of a table reads the same row at every value. These tables read outside their rows as follows. Any other holds its first and last rows.

| Table | Outside its rows |
|---|---|
| Premium rates per 1,000, and a secondary guarantee's minimum premium | An issue age outside stops the run. The last policy year repeats. |
| Dividend scale, the scale for paid-up additions, and the interest adjustment's reserves and net premiums | An age or policy year outside stops the run |
| Purchase and cash value rates of paid-up additions | An attained age outside stops the run |
| Surrender charge per 1,000 | An issue age outside stops the run. Policy years outside charge nothing. |

A policy whose key columns find no row in one of these tables, or in a corridor, withdrawal percentage or improvement table, runs as follows:

| Table | With no row |
|---|---|
| Premium rates, minimum premiums, and the interest adjustment's reserves and net premiums | 0 |
| Dividend scale | No dividend. The scale for paid-up additions takes the dividend scale. |
| Purchase rates of paid-up additions | 1 per 1 of face. Their cash value takes the purchase rates. |
| Cash values of bonuses | None |
| Surrender charge per 1,000, and corridor | None |
| Lifetime withdrawal percentage | No withdrawal |
| Mortality improvement scale | No improvement |

A rate table has at most 1,000,000 rows. A key column whose every cell is a number applies from its value up to the next larger one, and the largest to everything above. Its values form a full grid with the other key columns. A blank key cell is an error.

Every other column but the rate is a key column. Mortality, cost of insurance and yearly renewable term tables may start with sex, smoker and underwriting class columns, one block of rows per combination. A policy reads its own block and never another's. A blank smoker or class cell marks the composite block, which only a policy with no value reads. A policy whose combination has no block stops the run, with an error naming the combination.

A rider's table takes no key columns: one with a sex, smoker or underwriting class column is refused. In a table of any other product or asset class assumption, a policy or holding that matches no row runs at the input's value for a blank. The run log counts them once for each table, with the combinations that have no row.

The underwriting classes are substandard, standard, standard plus, preferred and super preferred, in any letter case, with spaces, hyphens or underscores between words. Residual standard (residual, RS) is read as standard. Smoker status is smoker (S, SM) or nonsmoker (NS).

Where an input takes a table, a number in its place is a flat rate, never a file name. It is the table holding that rate at every age from 0 to 120, every select and policy year, every sex, smoker status and class, in the table's own unit.

## 3. The shipped library

The library is the tables shipped inside the program. Each is listed from its own header lines. They are reference copies of published tables, not defaults: a run reads only the tables its model names, and the prescribed tables below where a valuation basis needs them.

| Name | Kind | For | Prescribed |
|---|---|---|---|
| 1980 CET, age last birthday | Mortality | Life | |
| 1980 CET, age nearest birthday | Mortality | Life | |
| 1980 CSO, age last birthday | Mortality | Life | |
| 1980 CSO, age nearest birthday | Mortality | Life | |
| 1980 CSO selection factors | Mortality | Life | |
| 1980 CSO ultimate, age last birthday | Mortality | Life | |
| 1983 Table a | Mortality | Annuity | |
| 2001 CSO, age last birthday | Mortality | Life | |
| 2001 CSO, age nearest birthday | Mortality | Life | |
| 2012 IAM period, age nearest birthday | Mortality | Annuity | |
| 2015 Preneed Basic, age last birthday | Mortality | Preneed | |
| 2015 VBT, age nearest birthday | Mortality | Life | |
| 2017 CSO loaded, age last birthday | Mortality | Life | |
| 2017 CSO loaded, age nearest birthday | Mortality | Life | Yes |
| Annuity 2000 | Mortality | Annuity | |
| Social Security 2023 period, age last birthday | Mortality | Population | |
| No mortality | Mortality | | |
| Scale G2, age nearest birthday | Mortality improvement | Annuity | |
| VM-20 net premium reserve shock lapse | Lapse | VM-20 | |
| VM-20 Table K, rating conversion | Asset | VM-20 | Yes |
| VM-20 grading table | Margin | VM-20 | Yes |
| VM-20 mortality margins, company experience, Buhlmann | Margin | VM-20 | Yes |
| VM-20 mortality margins, company experience, limited fluctuation | Margin | VM-20 | Yes |
| VM-20 mortality margins, industry table | Margin | VM-20 | Yes |

The 1980 CSO selection factors are multiples of the 1980 CSO rate, not rates of death. No mortality is not a published table: its rate is 0 at every age.

The VM-20 tables serve the US statutory basis, which is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

A run reads the six prescribed tables from the program's own copy, with no file named in the model, in these cases:

| Prescribed table | Read when |
|---|---|
| VM-20 grading table | Prudent-estimate mortality grades toward an industry table by VM-20's weights at a credibility of 20% or more |
| The three VM-20 mortality margin tables | Prudent-estimate mortality takes VM-20's margins |
| VM-20 Table K | VM-20 default costs or spreads name no rating table of their own |
| 2017 CSO loaded, age nearest birthday | A US statutory valuation's VM-20 net premium reserve |

### Putting a library table into a model

Add to this model, in the Tables view, or Use this table, from an input, copies the table into the model's tables folder, in the subfolder it has in the library. The input then names the copy, and the copy is the model's own to change.

| Already in the model at that place | What happens |
|---|---|
| Nothing | The table is copied: "Copied 2015 VBT, age nearest birthday into this model's tables folder." |
| The same file | That copy is used, and every input that uses the table shares it |
| A different file | The model's own version is used as it is and never overwritten. Before the table is used, the picker says: "This model has its own version of <name> in its tables folder, with other rates than the shipped table's: that version is used, as it is." |

A shipped table is read only in the Library. The model's copy is changed on its own page.

### Adding CSV files

Add CSV files…, at the foot of the Where column of the Tables view, copies a CSV file from the disk into the model's tables folder. It picks one file at a time. The file is copied, never linked.

| Case | What happens |
|---|---|
| A new name | Copied under its own name |
| The same file is there under that name | That copy is used |
| A different file has that name | Copied with _2 (then _3) added to its name. The file there is never replaced. |
| Not a CSV file the table readers can open, larger than 100 MB, or no rows | Refused, with the reason. Nothing is copied. |

An older mortality, cost of insurance, yearly renewable term or rider table with select columns is converted to one rate per row, in a copy of the source code, by `go run ./tools/convert_select_ultimate <file.csv>`. `-dry-run` reports the files that would change, and `-units` and `-source` supply what the file does not say.

A CSV file with no header lines is copied as it is. Nothing asks for a name or a kind.

## 4. Export to Excel

Export to Excel…, at the foot of the Where column of the Tables view, writes every table the model uses to one workbook, one tab per table. The tables a model uses are those its documents name (section 1) and the prescribed tables its runs read. A file in the tables folder that nothing names is not exported. A prescribed table that a named file already is, the same file or the same name and rows, is exported once, as that file.

The folder browser opens on the model's folder and offers the name "<model folder's name> tables.xlsx". The export never writes over a file: a taken name gets " (2)". The one line after it says how many tables went where, with Show in folder. A named file that is not on the disk, or that is not a table the program reads, is left out and said on a line of its own. Nothing in the model changes.

### A table's tab

| Rows | Holds |
|---|---|
| A1 | Actuarigo table, the marker of a table tab |
| 2 to 12 | The settings, label in column A and value in column B: Name, Kind, For, Source, Table date, Prescribed, Units, Between rows, Past last row, Past last column and Notes |
| 14 | The table's header row |
| 15 on | The rows |

A tag the table takes from its folder is written in its Kind or For row. Notes holds the comment lines kept above the table. Column names show as words: issue_age shows as Issue age. A name with capitals or spaces is shown as it is.

A table whose last two columns before its rate column are both indexes is written as a grid. The first index runs down, the second runs across row 14, and the corner cell names both: Issue age \ Policy year. Key columns, such as sex, come before the corner. Any other table is written as its columns.

Each cell is typed by its column. An index or a rate is a number: 0.010 comes back as 0.01, 9E-05 as 0.00009, and a policy year written 01 as 1. A plan code is text as written, so plan 2.0 stays 2.0. Any other column is a number when its text reads as one.

Each tab also records the source file and separate fingerprints for rows and settings. The record keeps plan codes as written, so an import can tell a local edit to a plan code from an unchanged table. An import against an older export's record, which does not keep them, still asks for approval. An import uses those records to find the table and see whether it changed since export. A file name too long for a workbook to record is said in the export's lines, and an import then matches that tab by its name.

## 5. Import from Excel

Import from Excel…, at the foot of the Where column, brings a workbook's table tabs into the model. A report comes first and nothing is written until it is applied. A tab without the marker in A1 is skipped.

### What a tab matches

1. The tab's hidden record, where it names a file in the model's folder.
2. Otherwise, the tab's name among the model's tables: a table's name, else its file name. A tab whose Name row is blank goes by its sheet name, and also matches the table whose long name an export cut to a sheet name's 31 characters.

A prescribed tab with no hidden record is not matched by name. It is left out when it is the same as the program's own copy. A tab that matches nothing is a new table, written to the model's tables folder under its name as a file name, with _2 added when the name is taken. A new table is not named by any input until one is pointed at it.

The tables matched are the files the model names and every CSV file in its tables folder. Only a file inside the model's folder is ever matched or written. A shipped table that the model names in the program's own folder is never overwritten: a changed copy of it is added as a new table.

### The report

Each tab is in exactly one section. The sections come in this order:

| Section | Holds |
|---|---|
| Your edits to these tables will be lost | Matched tables whose rates, settings or notes changed in Actuarigo since the last import or export. Also includes a model’s own table, never imported, matched by name with other rows. Each says why, and what the workbook changes. Shown first, in an amber box. |
| The workbook | The workbook was saved with calculation set to manual, or links to other workbooks, with the tabs that pull from them |
| Can't be read | Each tab refused, with its cell and the reason |
| Several matches | A tab whose name the model has two or more tables of, or two tabs that match one table. None is imported. |
| New | Each new table and the file it is added as |
| Reshaped | Tables whose columns change, whose index values change, or whose number of rows changes where there is no index |
| Values changed | Tables whose rows change, with how many |
| Unchanged | How many tables are the same as in the model, rows and settings. Their names are behind Their names. |
| Skipped | Tabs without the marker, and prescribed tables the program ships, left out |
| No longer in the workbook | On a re-import, the tables recorded from the old workbook that the new one does not hold. They are left as they are. |

A table changed only in its settings, such as its Source, is under Values changed, and the line names the settings that change. In the app, each table also says where it is used.

The apply button says what it does: "Import 5 tables". With edited tables in the report it reads "Import and overwrite 3 edited tables". Edited tables are overwritten only by that choice. If a table is edited after the report is shown, nothing is written and the report opens again. With nothing to apply, the report says "Nothing to import: no table in the workbook would change the model."

Applied, each table file is written whole, never in part, with a record of the workbook, the date and a fingerprint of rates, settings and notes. Nothing is deleted, moved or renamed. The line after it says what was done, such as "Imported from Q3 assumptions.xlsx: 2 new tables added, 3 tables updated." The browser then shows the tables written.

### Reading a cell

| Cell | Read as |
|---|---|
| A number | Its saved value, in its shortest form |
| A number stored as text, where a number belongs | The number |
| Text, a date or TRUE or FALSE where a number belongs | Refused |
| A formula | Its saved value. A formula never calculated is refused, so the workbook is opened and saved in Excel first. |
| An error value, such as #N/A | Refused |
| A date | YYYY-MM-DD, in either of Excel's date systems |
| A cell right of the header row's last column | Refused |

A workbook is read only as saved. Password-protected workbooks and old .xls workbooks are refused, each with the reason. A workbook may be at most 100 MB, with at most 1,000 sheets and 1,000,000 cells a sheet.

## 6. Re-import from a workbook

Re-import from a workbook… brings in the next version of a workbook imported before, such as next quarter's copy. It first lists the workbooks the model's tables record, each with how many tables and when it was last imported, and then asks for the new file. A workbook that no table of the model records is refused, with the names of the workbooks the tables do record.

A tab is matched first by name among the tables recorded from the old workbook. A tab not found there is matched as an import matches it. A table already in the model is new only when no table of the model matches it. A table found and unchanged is under Unchanged and nothing is written for it. A matched table with different rows or settings is an update, under the same rule on edits as an import. When an older import recorded only the rates, a difference in settings is listed under Review before overwriting these tables. No tables are written until the overwrite is approved.

The unchanged tables recorded from the old workbook have their record moved to the new one: only the lines that say where they were imported from change. The report says so, and the next re-import then finds every table under the new workbook's name.

## 7. From the command line

The command-line program, built from the source, has the same actions. Each takes the model's projection file. A report or a list is printed, and nothing in the model changes without the flag that applies it.

| Command | Does |
|---|---|
| `actuarigo table add -model PROJECTION.yaml [-folder SUBFOLDER] FILE.csv ...` | Adds CSV files to the model's tables folder, or to a subfolder of it |
| `actuarigo library list [-model PROJECTION.yaml]` | Lists the shipped tables: path, name, kind and what each is for. With a model, also whether the model has each, and whether its copy is the shipped table or its own version |
| `actuarigo library use -model PROJECTION.yaml PATH` | Copies one shipped table into the model, by its path in the list |
| `actuarigo workbook export -model PROJECTION.yaml -out FILE.xlsx [-force]` | Writes every table the model uses to one workbook. An existing workbook is overwritten only with -force. |
| `actuarigo workbook import -model PROJECTION.yaml [-v] [--apply [--overwrite-edits]] FILE.xlsx` | Prints the import's report. With --apply, imports it. |
| `actuarigo workbook reimport -model PROJECTION.yaml [-v] [--apply [--overwrite-edits]] OLD.xlsx [NEW.xlsx]` | The same for a re-import from OLD. With NEW left out, the file named OLD is read as the new copy. |

The import's report is the app's, with the heading of the edits section in capitals and without the Used by lines. -v names the unchanged tables. --overwrite-edits goes with --apply, and an apply that would overwrite edited tables writes nothing without it. The command exits with an error when any tab could not be read.

## 8. What it does not do

- An import or a re-import never points an input at a table. A new table sits in the tables folder until an input names it.
- Nothing is deleted. A table that a re-import no longer finds in the workbook stays as it is.
- An import records its workbook only on the tables it writes. A workbook exported from the model and never imported is brought back with Import from Excel: Re-import refuses it.
- A reserve basis's table and a valuation file's table have no table page. The Tables view lists them and says they are changed in their files.
- The EBS default and downgrade cost tables ship with the EBS basis, not in the library.

Last reviewed: 2026-12-25, 0.3.1.
