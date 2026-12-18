# Opens a workbook internal/tablebook wrote and saves it again from LibreOffice:
#   TABLEBOOK_RESAVE_SOURCE=/tmp/src.xlsx go test ./internal/tablebook -run TestWriteResaveFixture
#   soffice --headless --accept="socket,host=localhost,port=2002;urp;" &
#   python3 libreoffice_resave.py /tmp/src.xlsx libreoffice_resaved_tablebook.xlsx
import sys, os, time, uno
from com.sun.star.beans import PropertyValue

def prop(n, v):
    p = PropertyValue(); p.Name = n; p.Value = v; return p

local = uno.getComponentContext()
resolver = local.ServiceManager.createInstanceWithContext("com.sun.star.bridge.UnoUrlResolver", local)
for i in range(60):
    try:
        ctx = resolver.resolve("uno:socket,host=localhost,port=2002;urp;StarOffice.ComponentContext")
        break
    except Exception:
        time.sleep(1)
desktop = ctx.ServiceManager.createInstanceWithContext("com.sun.star.frame.Desktop", ctx)
doc = desktop.loadComponentFromURL(uno.systemPathToFileUrl(os.path.abspath(sys.argv[1])), "_blank", 0, (prop("Hidden", True),))
doc.storeToURL(uno.systemPathToFileUrl(os.path.abspath(sys.argv[2])), (prop("FilterName", "Calc Office Open XML"),))
doc.close(True)
