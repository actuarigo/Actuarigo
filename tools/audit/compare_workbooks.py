"""Compares two audit workbooks member by member, all but their timestamp (docProps/core.xml): the test that
a refactor of the builder leaves a workbook byte-identical.

Usage: python3 compare_workbooks.py A.xlsx B.xlsx

Prints the members that differ and exits 1, or says the two are identical apart from the timestamp.
"""
import sys
import zipfile


def main():
    a, b = zipfile.ZipFile(sys.argv[1]), zipfile.ZipFile(sys.argv[2])
    na, nb = sorted(a.namelist()), sorted(b.namelist())
    if na != nb:
        print("the files hold different members:", sorted(set(na) ^ set(nb)))
        sys.exit(1)
    bad = [n for n in na if n != "docProps/core.xml" and a.read(n) != b.read(n)]
    if bad:
        print("members that differ:", ", ".join(bad))
        sys.exit(1)
    print("identical apart from the timestamp (docProps/core.xml)")


if __name__ == "__main__":
    main()
