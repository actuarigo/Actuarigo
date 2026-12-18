"""Builds the audit workbook of one line of the starter model.

Usage: python3 build_workbook.py REPO_ROOT LINE OUT.xlsx [--samples N] [--engine BINARY]

LINE is a line of examples/starter/model/config/projection.yaml whose product has a workbook (PRODUCTS).
Every input on the workbook's sheets is read from the starter's own files. The reference values are the
engine's own per-policy monthly detail for each sample record, from a run of the engine (BINARY, a build
of cmd/actuarigo; built from the repository when not given) on the starter line (engine_ref.py).
"""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import deferred_annuity  # noqa: E402
import indexed_annuity  # noqa: E402
import payout_annuity  # noqa: E402
import traditional_life  # noqa: E402
import universal_life  # noqa: E402
from workbook import Book  # noqa: E402

PRODUCTS = {p: m for m in (deferred_annuity, traditional_life, payout_annuity, universal_life, indexed_annuity) for p in m.PRODUCTS}
# The starter lines with a workbook, in the order they are built.
LINES = ["us_fda", "bm_myga", "us_preneed", "us_wl", "us_term", "bm_spia", "us_ulsg", "bm_fia"]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("root"); ap.add_argument("line"); ap.add_argument("out"); ap.add_argument("--samples", type=int, default=10)
    ap.add_argument("--engine", help="a build of cmd/actuarigo (default: built from the repository)")
    a = ap.parse_args()
    book = Book(a.root, a.line, tuple(PRODUCTS), a.samples, a.engine)
    mod = PRODUCTS[book.line["product"]]
    mps, ncols = mod.build(book)
    book.save(a.out)
    print("wrote", a.out, "| samples", [m["id"] for m in mps], "| columns", ncols, "| months", book.N)


if __name__ == "__main__":
    main()
