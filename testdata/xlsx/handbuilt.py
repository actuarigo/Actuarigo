#!/usr/bin/env python3
"""Writes the hand-built fixture workbooks in this folder (see README.md).

No Excel or Google Sheets was available where these were made, so these files
are built by hand, part by part, to the XML structure those tools write. They
were NOT saved by Excel or Google Sheets. Run from this folder:

    python3 handbuilt.py
"""
import zipfile

CT = "http://schemas.openxmlformats.org/package/2006/content-types"
REL = "http://schemas.openxmlformats.org/package/2006/relationships"
OD = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
MAIN = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
HDR = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\r\n'


def write(name, parts):
    with zipfile.ZipFile(name, "w", zipfile.ZIP_DEFLATED) as z:
        for part, body in parts:
            info = zipfile.ZipInfo(part, date_time=(1980, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, HDR + body)


def content_types(sheets, extra=""):
    s = (f'<Types xmlns="{CT}"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
         '<Default Extension="xml" ContentType="application/xml"/>'
         '<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>')
    for i in range(1, sheets + 1):
        s += f'<Override PartName="/xl/worksheets/sheet{i}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>'
    s += ('<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>'
          '<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>')
    return s + extra + '</Types>'


ROOT_RELS = (f'<Relationships xmlns="{REL}"><Relationship Id="rId1" Type="{OD}/officeDocument" Target="xl/workbook.xml"/></Relationships>')

# --- Excel 365 structure -----------------------------------------------------
# Shared strings with a rich-text item (runs with run properties) and a
# phonetic guide (rPh, which is not part of the text); a custom date format
# (164) and the built-in one (14); numbers in 17 significant digits as Excel
# writes them; shared formulas; a string formula's saved "" ; errors; a
# boolean; a sheet-scoped hidden defined name; calcPr calcMode="manual"; an
# external link part with a [1] reference; a calcChain.

EXCEL_SST = (f'<sst xmlns="{MAIN}" count="9" uniqueCount="8">'
             '<si><t>Actuarigo table</t></si>'              # 0
             '<si><t>Smoker</t></si>'                       # 1
             '<si><r><rPr><b/><sz val="11"/><rFont val="Calibri"/></rPr><t>Issue </t></r>'
             '<r><rPr><sz val="11"/><rFont val="Calibri"/></rPr><t>age</t></r></si>'  # 2 rich
             '<si><t>年齢</t><rPh sb="0" eb="2"><t>ネンレイ</t></rPh><phoneticPr fontId="1"/></si>'  # 3 phonetic
             '<si><t xml:space="preserve"> padded </t></si>'  # 4
             '<si><t>number</t></si>'                       # 5
             '<si><t>date</t></si>'                         # 6
             '<si><t>Notes</t></si>'                        # 7
             '</sst>')

EXCEL_STYLES = (f'<styleSheet xmlns="{MAIN}"><numFmts count="1"><numFmt numFmtId="164" formatCode="yyyy\\-mm\\-dd;@"/></numFmts>'
                '<fonts count="1"><font><sz val="11"/><name val="Calibri"/><family val="2"/><scheme val="minor"/></font></fonts>'
                '<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>'
                '<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>'
                '<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>'
                '<cellXfs count="4"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>'
                '<xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>'
                '<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>'
                '<xf numFmtId="10" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs>'
                '<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>')


def excel_sheet1(date_serial):
    return (f'<worksheet xmlns="{MAIN}" xmlns:r="{OD}" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" '
            'xmlns:x14ac="http://schemas.microsoft.com/office/spreadsheetml/2009/9/ac" mc:Ignorable="x14ac">'
            '<dimension ref="A1:D9"/><sheetViews><sheetView tabSelected="1" workbookViewId="0"/></sheetViews>'
            '<sheetFormatPr defaultRowHeight="15" x14ac:dyDescent="0.25"/><sheetData>'
            '<row r="1" spans="1:4" x14ac:dyDescent="0.25"><c r="A1" t="s"><v>0</v></c></row>'
            '<row r="2" spans="1:4"><c r="A2" t="s"><v>1</v></c><c r="B2" t="s"><v>2</v></c><c r="C2" t="s"><v>3</v></c><c r="D2" t="s"><v>4</v></c></row>'
            '<row r="3" spans="1:4"><c r="A3" t="s"><v>5</v></c><c r="B3"><v>3.5E-4</v></c><c r="C3"><f t="shared" ref="C3:D3" si="0">B3*2</f><v>6.9999999999999999E-4</v></c><c r="D3"><f t="shared" si="0"/><v>1.4E-3</v></c></row>'
            '<row r="4" spans="1:4"><c r="A4" t="str"><f>CONCATENATE("N","S")</f><v>NS</v></c><c r="B4" t="str"><f>IF(1,"","x")</f><v></v></c><c r="C4" t="e"><f>NA()</f><v>#N/A</v></c><c r="D4" t="e"><f>1/0</f><v>#DIV/0!</v></c></row>'
            f'<row r="5" spans="1:4"><c r="A5" t="s"><v>6</v></c><c r="B5" s="1"><v>{date_serial}</v></c><c r="C5" s="2"><v>{date_serial}</v></c><c r="D5" s="3"><v>0.25</v></c></row>'
            '<row r="6" spans="1:4"><c r="A6" t="b"><f>1=1</f><v>1</v></c><c r="B6" t="b"><v>0</v></c><c r="C6"><f>[1]Sheet1!$A$1</f><v>42</v></c><c r="D6" t="e"><v>#REF!</v></c></row>'
            '<row r="7" spans="1:4"><c r="A7" t="e"><v>#VALUE!</v></c><c r="B7" t="e"><v>#NAME?</v></c><c r="C7" t="e"><v>#NUM!</v></c><c r="D7" t="e"><v>#NULL!</v></c></row>'
            '<row r="9" spans="1:4"><c r="A9" s="1"/><c r="B9" t="s"><v>1</v></c></row>'
            '</sheetData><pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/></worksheet>')


EXCEL_SHEET2 = (f'<worksheet xmlns="{MAIN}" xmlns:r="{OD}"><dimension ref="A1"/><sheetViews><sheetView workbookViewId="0"/></sheetViews>'
                '<sheetFormatPr defaultRowHeight="15"/><sheetData><row r="1" spans="1:1"><c r="A1" t="s"><v>7</v></c></row></sheetData>'
                '<pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/></worksheet>')


def excel_workbook(date1904):
    pr = '<workbookPr date1904="1" defaultThemeVersion="202300"/>' if date1904 else '<workbookPr defaultThemeVersion="202300"/>'
    return (f'<workbook xmlns="{MAIN}" xmlns:r="{OD}" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" mc:Ignorable="x15">'
            '<fileVersion appName="xl" lastEdited="7" lowestEdited="7" rupBuild="28429"/>' + pr +
            '<bookViews><workbookView xWindow="-120" yWindow="-120" windowWidth="29040" windowHeight="15720"/></bookViews>'
            '<sheets><sheet name="2015 VBT ANB" sheetId="1" r:id="rId1"/><sheet name="Notes" sheetId="2" r:id="rId2"/></sheets>'
            '<externalReferences><externalReference r:id="rId3"/></externalReferences>'
            '<definedNames><definedName name="actuarigo_file" localSheetId="0" hidden="1">"tables/2015_vbt_anb.csv"</definedName>'
            '<definedName name="Rates">\'2015 VBT ANB\'!$B$3:$D$3</definedName></definedNames>'
            '<calcPr calcId="191029" calcMode="manual"/></workbook>')


EXCEL_WB_RELS = (f'<Relationships xmlns="{REL}">'
                 f'<Relationship Id="rId3" Type="{OD}/externalLink" Target="externalLinks/externalLink1.xml"/>'
                 f'<Relationship Id="rId2" Type="{OD}/worksheet" Target="worksheets/sheet2.xml"/>'
                 f'<Relationship Id="rId1" Type="{OD}/worksheet" Target="worksheets/sheet1.xml"/>'
                 f'<Relationship Id="rId6" Type="{OD}/sharedStrings" Target="sharedStrings.xml"/>'
                 f'<Relationship Id="rId5" Type="{OD}/styles" Target="styles.xml"/>'
                 f'<Relationship Id="rId7" Type="{OD}/calcChain" Target="calcChain.xml"/></Relationships>')

EXT_LINK = (f'<externalLink xmlns="{MAIN}" xmlns:r="{OD}"><externalBook r:id="rId1"><sheetNames><sheetName val="Sheet1"/></sheetNames>'
            '<sheetDataSet><sheetData sheetId="0"><row r="1"><cell r="A1"><v>42</v></cell></row></sheetData></sheetDataSet></externalBook></externalLink>')
EXT_LINK_RELS = (f'<Relationships xmlns="{REL}"><Relationship Id="rId1" Type="{OD}/externalLinkPath" Target="other.xlsx" TargetMode="External"/></Relationships>')


def excel(name, date1904):
    serial = 40724 if date1904 else 42186  # 2015-07-01 in each date system
    ext_ct = ('<Override PartName="/xl/externalLinks/externalLink1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.externalLink+xml"/>'
              '<Override PartName="/xl/calcChain.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.calcChain+xml"/>')
    write(name, [
        ("[Content_Types].xml", content_types(2, ext_ct)),
        ("_rels/.rels", ROOT_RELS),
        ("xl/workbook.xml", excel_workbook(date1904)),
        ("xl/_rels/workbook.xml.rels", EXCEL_WB_RELS),
        ("xl/worksheets/sheet1.xml", excel_sheet1(serial)),
        ("xl/worksheets/sheet2.xml", EXCEL_SHEET2),
        ("xl/externalLinks/externalLink1.xml", EXT_LINK),
        ("xl/externalLinks/_rels/externalLink1.xml.rels", EXT_LINK_RELS),
        ("xl/calcChain.xml", f'<calcChain xmlns="{MAIN}"><c r="C3" i="1"/><c r="D3"/><c r="A4"/><c r="B4"/><c r="C4"/><c r="D4"/><c r="A6"/><c r="C6"/></calcChain>'),
        ("xl/styles.xml", EXCEL_STYLES),
        ("xl/sharedStrings.xml", EXCEL_SST),
    ])


# --- Google Sheets export structure ------------------------------------------
# workbookPr and calcPr empty, definedNames empty, rIds for styles, theme and
# shared strings before the sheets, numbers written like 7.0E-4, a date in a
# custom format, string formulas as t="str".

def google(name):
    wb = (f'<workbook xmlns="{MAIN}" xmlns:r="{OD}" xmlns:mx="http://schemas.microsoft.com/office/mac/excel/2008/main" '
          'xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" xmlns:mv="urn:schemas-microsoft-com:mac:vml" '
          'xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:x14ac="http://schemas.microsoft.com/office/spreadsheetml/2009/9/ac" '
          'xmlns:xm="http://schemas.microsoft.com/office/excel/2006/main"><workbookPr/>'
          '<sheets><sheet state="visible" name="Scale G2 ANB" sheetId="1" r:id="rId4"/><sheet state="visible" name="Sheet2" sheetId="2" r:id="rId5"/></sheets>'
          '<definedNames/><calcPr/></workbook>')
    rels = (f'<Relationships xmlns="{REL}"><Relationship Id="rId1" Type="{OD}/theme" Target="theme/theme1.xml"/>'
            f'<Relationship Id="rId2" Type="{OD}/styles" Target="styles.xml"/>'
            f'<Relationship Id="rId3" Type="{OD}/sharedStrings" Target="sharedStrings.xml"/>'
            f'<Relationship Id="rId4" Type="{OD}/worksheet" Target="worksheets/sheet1.xml"/>'
            f'<Relationship Id="rId5" Type="{OD}/worksheet" Target="worksheets/sheet2.xml"/></Relationships>')
    styles = (f'<styleSheet xmlns="{MAIN}" xmlns:x14ac="http://schemas.microsoft.com/office/spreadsheetml/2009/9/ac" '
              'xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><numFmts count="1"><numFmt numFmtId="164" formatCode="yyyy-mm-dd"/></numFmts>'
              '<fonts count="1"><font><sz val="10.0"/><color rgb="FF000000"/><name val="Arial"/><scheme val="minor"/></font></fonts>'
              '<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="lightGray"/></fill></fills>'
              '<borders count="1"><border/></borders><cellStyleXfs count="1"><xf borderId="0" fillId="0" fontId="0" numFmtId="0" applyAlignment="1" applyFont="1"/></cellStyleXfs>'
              '<cellXfs count="3"><xf borderId="0" fillId="0" fontId="0" numFmtId="0" xfId="0" applyAlignment="1" applyFont="1"><alignment readingOrder="0" shrinkToFit="0" vertical="bottom" wrapText="0"/></xf>'
              '<xf borderId="0" fillId="0" fontId="0" numFmtId="0" xfId="0" applyAlignment="1" applyFont="1"><alignment readingOrder="0"/></xf>'
              '<xf borderId="0" fillId="0" fontId="0" numFmtId="164" xfId="0" applyAlignment="1" applyFont="1" applyNumberFormat="1"><alignment readingOrder="0"/></xf></cellXfs>'
              '<cellStyles count="1"><cellStyle xfId="0" name="Normal" builtinId="0"/></cellStyles><dxfs count="0"/></styleSheet>')
    sst = (f'<sst xmlns="{MAIN}" count="6" uniqueCount="6"><si><t xml:space="preserve">Actuarigo table</t></si><si><t xml:space="preserve">Sex</t></si>'
           '<si><t xml:space="preserve">Attained age</t></si><si><t xml:space="preserve">Rate</t></si><si><t xml:space="preserve">male</t></si><si><t xml:space="preserve">notes</t></si></sst>')
    sheet1 = (f'<worksheet xmlns="{MAIN}" xmlns:r="{OD}"><sheetPr><outlinePr summaryBelow="0" summaryRight="0"/></sheetPr>'
              '<sheetFormatPr customHeight="1" defaultColWidth="12.63" defaultRowHeight="15.75"/><sheetData>'
              '<row r="1"><c r="A1" s="1" t="s"><v>0</v></c></row>'
              '<row r="2"><c r="A2" s="1" t="s"><v>1</v></c><c r="B2" s="1" t="s"><v>2</v></c><c r="C2" s="1" t="s"><v>3</v></c></row>'
              '<row r="3"><c r="A3" s="1" t="s"><v>4</v></c><c r="B3" s="1"><v>60.0</v></c><c r="C3" s="1"><v>0.015</v></c></row>'
              '<row r="4"><c r="A4" s="1" t="str"><f>A3</f><v>male</v></c><c r="B4" s="1"><f>B3+1</f><v>61.0</v></c><c r="C4" s="1"><f>C3/2*2</f><v>0.015</v></c></row>'
              '<row r="5"><c r="A5" s="1" t="str"><f>IF(TRUE,"","x")</f><v></v></c><c r="B5" s="2"><v>42186.0</v></c><c r="C5" s="1"><f>B4*1.0E-5</f><v>6.1E-4</v></c></row>'
              '</sheetData><drawing r:id="rId1"/></worksheet>')
    sheet2 = (f'<worksheet xmlns="{MAIN}" xmlns:r="{OD}"><sheetFormatPr customHeight="1" defaultColWidth="12.63" defaultRowHeight="15.75"/>'
              '<sheetData><row r="1"><c r="A1" s="1" t="s"><v>5</v></c></row></sheetData></worksheet>')
    write(name, [
        ("xl/_rels/workbook.xml.rels", rels),
        ("xl/workbook.xml", wb),
        ("xl/styles.xml", styles),
        ("xl/sharedStrings.xml", sst),
        ("xl/worksheets/sheet1.xml", sheet1),
        ("xl/worksheets/sheet2.xml", sheet2),
        ("xl/theme/theme1.xml", '<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Sheets"><a:themeElements/></a:theme>'),
        ("[Content_Types].xml", content_types(2, '<Override PartName="/xl/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>')),
        ("_rels/.rels", ROOT_RELS),
    ])


if __name__ == "__main__":
    excel("handbuilt_excel_structure.xlsx", False)
    excel("handbuilt_excel_structure_1904.xlsx", True)
    google("handbuilt_google_sheets_structure.xlsx")
