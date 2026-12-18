# Saves the LibreOffice fixtures for internal/xlsx's reader tests.
# Run: soffice --headless --accept="socket,host=localhost,port=2002;urp;" & python3 lo_fixtures.py OUTDIR
import sys, time, os, uno
from com.sun.star.beans import PropertyValue
from com.sun.star.util import Date as UDate

out = os.path.abspath(sys.argv[1])
local = uno.getComponentContext()
resolver = local.ServiceManager.createInstanceWithContext("com.sun.star.bridge.UnoUrlResolver", local)
for i in range(60):
    try:
        ctx = resolver.resolve("uno:socket,host=localhost,port=2002;urp;StarOffice.ComponentContext")
        break
    except Exception:
        time.sleep(1)
smgr = ctx.ServiceManager
desktop = smgr.createInstanceWithContext("com.sun.star.frame.Desktop", ctx)

def prop(n, v):
    p = PropertyValue(); p.Name = n; p.Value = v; return p

def new():
    return desktop.loadComponentFromURL("private:factory/scalc", "_blank", 0, (prop("Hidden", True),))

def save(doc, name, filt="Calc Office Open XML", extra=()):
    url = uno.systemPathToFileUrl(os.path.join(out, name))
    doc.storeToURL(url, (prop("FilterName", filt),) + tuple(extra))
    doc.close(True)

def values_sheet(doc):
    sh = doc.Sheets.getByIndex(0)
    sh.Name = "Values"
    c = sh.getCellRangeByName
    c("A1").String = "Actuarigo table"
    c("A2").String = "text"; c("B2").String = "Smoker"
    c("A3").String = "number"; c("B3").Value = 0.00035
    c("A4").String = "formula"; c("B4").Formula = "=B3*2"
    c("A5").String = "text formula"; c("B5").Formula = '=CONCATENATE("N";"S")'
    c("A6").String = "blank formula"; c("B6").Formula = '=IF(1;"";"x")'
    c("A7").String = "na"; c("B7").Formula = "=NA()"
    c("A8").String = "div0"; c("B8").Formula = "=1/0"
    c("A9").String = "bool"; c("B9").Formula = "=1=1"
    c("A10").String = "date"; c("B10").Formula = "=DATE(2015;7;1)"
    nf = doc.NumberFormats
    loc = uno.createUnoStruct("com.sun.star.lang.Locale")
    key = nf.queryKey("YYYY-MM-DD", loc, False)
    if key == -1:
        key = nf.addNew("YYYY-MM-DD", loc)
    c("B10").NumberFormat = key
    c("A11").String = "repeat"; c("B11").String = "Smoker"
    return sh

# 1. values: shared strings, numbers, formulas with saved values, errors, a date.
doc = new(); values_sheet(doc)
s2 = doc.Sheets; s2.insertNewByName("Notes", 1)
s2.getByName("Notes").getCellRangeByName("A1").String = "not a table"
save(doc, "libreoffice_values.xlsx")

# 2. manual calculation: not saved. LibreOffice 24.2 does not write calcMode="manual"
# to an .xlsx even with automatic calculation off, so the manual-calculation
# fixture is hand-built (handbuilt.py).

# 3. an external link: a formula pulling from another workbook.
src = new(); src.Sheets.getByIndex(0).getCellRangeByName("A1").Value = 42
srcpath = os.path.join(out, "_linked_source.xlsx")
src.storeToURL(uno.systemPathToFileUrl(srcpath), (prop("FilterName", "Calc Office Open XML"),)); src.close(True)
doc = new(); sh = doc.Sheets.getByIndex(0); sh.Name = "Linked"
sh.getCellRangeByName("A1").String = "Actuarigo table"
sh.getCellRangeByName("B2").Formula = "='" + uno.systemPathToFileUrl(srcpath) + "'#$Sheet1.A1"
doc.calculateAll()
doc.Sheets.insertNewByName("Plain", 1)
doc.Sheets.getByName("Plain").getCellRangeByName("A1").Value = 1
save(doc, "libreoffice_external_link.xlsx")
os.remove(srcpath)

# 4. the 1904 date system.
doc = new()
d = UDate(); d.Day, d.Month, d.Year = 1, 1, 1904
doc.NullDate = d
values_sheet(doc)
save(doc, "libreoffice_1904.xlsx")

# 5. old .xls and 6. encrypted .xlsx.
doc = new(); values_sheet(doc); save(doc, "libreoffice_old.xls", "MS Excel 97")
doc = new(); values_sheet(doc); save(doc, "libreoffice_encrypted.xlsx", "Calc Office Open XML", (prop("Password", "secret"),))
print("done")
