Audit workbooks
===============

There is one Excel workbook for each of the starter model's eight blocks. They cover us_fda and
bm_myga (deferred annuities), us_preneed, us_wl and us_term
(traditional life), bm_spia (payout annuity), us_ulsg (universal life with a secondary guarantee),
and bm_fia (fixed indexed annuity). Each follows one record of its line through the projection
month by month, in live formulas, and compares every month with the program's own figures.

1. The Read me sheet lists what the workbook covers and what it leaves out.
2. The yellow cell on the Policy sheet selects a sample record.
3. The Check sheet shows whether the workbook matches the program for that record.

Blue figures are inputs. A change to an input recalculates the workbook. The program's
figures on the Reference sheet stay as shipped, so Check can then show a difference.

In a deferred annuity workbook, a fixed competitor rate is used for dynamic lapse when one is set.

The figures on each Reference sheet come from a command-line run on the starter model. The
command-line program is built from the same source as package version @VERSION@. A workbook that
compares reserves compares the projection's present value of future cash flows. The fixed indexed
annuity workbook does not compare reserves. The workbooks do not compare US statutory or EBS valuations.

The download does not contain the workbook tools. From the root of the matching source repository,
with Python 3, openpyxl, PyYAML, Go and LibreOffice installed, this command rebuilds and checks the
workbooks.

    AUDIT_REQUIRED=1 tools/audit/check_workbooks.sh

The checked workbooks are written to output/audit/. The repository's tools/audit/README.md lists
the checks and their tolerances.

Last reviewed: 2026-12-03, 0.2.0.
