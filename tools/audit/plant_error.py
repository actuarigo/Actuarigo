"""Plants an error in a copy of an audit workbook, for the check to find: one assumption changed.

Usage: python3 plant_error.py IN.xlsx OUT.xlsx NAME FACTOR

NAME is a named cell of the Assumptions sheet (Disc, MortScalar, Maint, ...); its value is multiplied by
FACTOR (or, for a value of 0, set to FACTOR - 1). check_workbook.py on OUT must then fail.
"""
import sys

import openpyxl


def main():
    src, out, name, factor = sys.argv[1], sys.argv[2], sys.argv[3], float(sys.argv[4])
    wb = openpyxl.load_workbook(src)
    ref = wb.defined_names[name].attr_text  # Assumptions!$B$5
    sheet, cell = ref.split("!")
    c = wb[sheet.strip("'")][cell.replace("$", "")]
    assert isinstance(c.value, (int, float)), f"{name} holds {c.value!r}, not a number"
    old = c.value
    c.value = old * factor if old else factor - 1
    wb.save(out)
    print(f"planted: {name} ({ref}) {old} -> {c.value}")


if __name__ == "__main__":
    main()
