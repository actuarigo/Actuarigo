Audit workbooks
===============

One Excel workbook for each of six lines of the starter model beside this folder (config/):
us_fda and bm_myga (deferred annuities), us_preneed, us_wl and us_term (traditional life) and bm_spia
(payout annuity). Each follows one record of its line through the projection month by month, in live
formulas, and compares every month with the program's own figures.

How to use one: open it and start at its Read me sheet. On the Policy sheet the yellow cell selects one of
about ten sample records; the Check sheet then says whether the workbook matches the program for that
record. Blue figures are inputs, read from the starter model's files; change one and the projection
recalculates (the Check sheet then shows a difference, since the program's figures are for the inputs as
shipped).

The figures the workbooks compare with (each workbook's Reference sheet) are this build's own output:
the program in this package, version @VERSION@, run on the starter model as shipped. They are not a
separate calculation, and they are not a valuation: the reserves shown are the projection's own (account
value, cash value, and the present value of future cash flows), not the statutory or EBS valuations.

To rebuild them, from a copy of the source repository at the same version (Python 3 with openpyxl and
pyyaml, Go, and LibreOffice to check them):

    tools/audit/check_workbooks.sh

which writes them to output/audit/. The repository's tools/audit/README.md says more.
