# Writes openpyxl_no_saved_values.xlsx: formulas a script wrote, never calculated.
# Run: python3 openpyxl_fixture.py openpyxl_no_saved_values.xlsx (openpyxl 3.1.5)
import sys
from openpyxl import Workbook
wb = Workbook()
ws = wb.active
ws.title = "Script"
ws["A1"] = "Actuarigo table"
ws["B3"] = 0.00035
ws["C3"] = "=B3*2"
ws["D3"] = '=IF(1,"","x")'
wb.save(sys.argv[1])
