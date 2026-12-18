# Workbook fixtures (XL1a)

The reader's tests (`internal/xlsx/book_test.go`) and the tab format's tests (`internal/tablebook`)
read these. No copy of Excel or Google Sheets was available where they were made: **no file here
was saved by Excel or by Google Sheets.** Each file's maker:

| File | Made by | What it holds |
|---|---|---|
| `libreoffice_values.xlsx` | LibreOffice 24.2.7.2, saved as "Calc Office Open XML" through its Python UNO bridge (`libreoffice_fixtures.py`) | shared strings, numbers, formulas with saved values (number, text, `""`, `#N/A`, `#DIV/0!`, TRUE), a date in a `YYYY-MM-DD` format; a second sheet that is not a table |
| `libreoffice_1904.xlsx` | the same, with the document's null date set to 1904-01-01 | the same cells in the 1904 date system (`date1904="true"`) |
| `libreoffice_external_link.xlsx` | the same | a formula pulling from another workbook (`[1]Sheet1!A1`, `xl/externalLinks/`) |
| `libreoffice_old.xls` | the same, saved as "MS Excel 97" | an old `.xls` workbook |
| `libreoffice_encrypted.xlsx` | the same, saved with a password | an encrypted (password-protected) workbook |
| `libreoffice_resaved_tablebook.xlsx` | a workbook `internal/tablebook` wrote (`internal/tablebook`'s `TestWriteResaveFixture`), opened in LibreOffice 24.2.7.2 and saved again as "Calc Office Open XML" (`libreoffice_resave.py`) | the table tabs and their hidden sheet-scoped defined names after a LibreOffice save |
| `openpyxl_no_saved_values.xlsx` | openpyxl 3.1.5 (`openpyxl_fixture.py`) | formulas a script wrote and nothing ever calculated: no saved values |
| `handbuilt_excel_structure.xlsx` | **hand-built** by `handbuilt.py`, part by part, to the XML structure Excel 365 writes | shared strings with rich text runs and a phonetic guide, numbers in 17 significant digits, shared formulas, a string formula's saved `""`, all seven error values, booleans, dates in the built-in format 14 and a custom `yyyy\-mm\-dd;@`, a percent format, `calcPr calcMode="manual"`, an external link part and a `[1]` reference, a hidden sheet-scoped defined name and a workbook-scoped one, a calcChain |
| `handbuilt_excel_structure_1904.xlsx` | **hand-built**, the same, with `date1904="1"` | the 1904 date system |
| `handbuilt_google_sheets_structure.xlsx` | **hand-built** by `handbuilt.py` to the structure of a Google Sheets export as recalled (empty `workbookPr`, `calcPr` and `definedNames`; numbers written as `60.0` and `6.1E-4`) | shared strings, formulas with saved values, a `""` formula, a date |

Manual calculation is covered by the hand-built file only: LibreOffice 24.2 does not write
`calcMode="manual"` to an `.xlsx`, even with automatic calculation turned off.

Whether Excel and Google Sheets keep a sheet's hidden defined names when they save is not
checked here (LibreOffice's save is: `libreoffice_resaved_tablebook.xlsx`).

The zip bombs for the reader's limits are built by the tests themselves, not kept here.
