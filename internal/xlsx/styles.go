package xlsx

// StyleID is a cell's style: an index into styles, which is the workbook's
// cellXfs, in the same order.
type StyleID int

// The workbook's styles, declared once. Fonts are Georgia throughout; there
// are no fills, and no color but the company name's.
const (
	Default             StyleID = iota
	Company                     // the company name: bold, accent color, centered
	Title                       // 14 pt bold, centered
	Subtitle                    // centered
	HeaderNote                  // italic, centered, a 2 pt rule below (the header block's last row)
	ColumnSpan                  // bold, centered, a thin rule below (a spanning column header)
	ColumnHeader                // bold, right (a period's header)
	SectionHeading              // bold, flush left
	ItemLabel                   // a line item's label
	ItemLabelIndent             // a line item's label, indented
	Amount                      // an amount
	SubtotalLabel               // bold
	SubtotalLabelIndent         // bold, indented
	SubtotalAmount              // an amount with a thin rule above
	TotalLabel                  // bold
	TotalLabelIndent            // bold, indented
	TotalAmount                 // an amount with a thin rule above and a double rule below
	MemoLabel                   // italic
	MemoAmount                  // an italic amount
	Footnote                    // 8.5 pt
	FootnoteItalic              // 8.5 pt italic
	NoteKey                     // bold (the notes sheet's first column)
	NoteValue                   // plain (the notes sheet's second column)
	// The extra styles: written into the styles part (with the light fill)
	// only by a workbook that uses one (usesExtra), so a workbook without
	// them is byte for byte what it was before they were added.
	ShadedAmount // an amount on a light fill (a cell that sets its line's result)
	ShadedText   // text on a light fill, right
	RightText    // text, right (a dash or a reason in an amount's place)
)

// firstExtra is the first extra style: the styles before it are every
// workbook's.
const firstExtra = ShadedAmount

// font is a font of the styles part.
type font struct {
	size         string
	bold, italic bool
	color        string // ARGB, "" for automatic
}

var fonts = []font{
	{size: "10"},                                // 0 body
	{size: "10", bold: true},                    // 1 bold
	{size: "14", bold: true},                    // 2 title
	{size: "11", bold: true, color: "FF1F3A5F"}, // 3 company name
	{size: "10", italic: true},                  // 4 italic
	{size: "8.5"},                               // 5 footnote
	{size: "8.5", italic: true},                 // 6 footnote italic
}

// border is a border of the styles part: the top and bottom rules.
type border struct{ top, bottom string }

var borders = []border{
	{},                              // 0 none
	{top: "thin"},                   // 1 a single rule above
	{top: "thin", bottom: "double"}, // 2 a single rule above, a double rule below
	{bottom: "medium"},              // 3 a 2 pt rule below
	{bottom: "thin"},                // 4 a thin rule below
}

// style is a cellXfs entry.
type style struct {
	name     string // for the cell dump
	font     int
	border   int
	fill     int    // 0 none, 2 the light fill (the shaded styles)
	amount   bool   // the workbook's amount number format; else General
	align    string // horizontal alignment, "" for general
	indent   int
	wrapText bool
}

var styles = []style{
	Default:             {name: "default"},
	Company:             {name: "company", font: 3, align: "center"},
	Title:               {name: "title", font: 2, align: "center"},
	Subtitle:            {name: "subtitle", align: "center"},
	HeaderNote:          {name: "header_note", font: 4, border: 3, align: "center"},
	ColumnSpan:          {name: "column_span", font: 1, border: 4, align: "center"},
	ColumnHeader:        {name: "column_header", font: 1, align: "right"},
	SectionHeading:      {name: "heading", font: 1, align: "left"},
	ItemLabel:           {name: "item", align: "left"},
	ItemLabelIndent:     {name: "item_indent", align: "left", indent: 1},
	Amount:              {name: "amount", amount: true},
	SubtotalLabel:       {name: "subtotal", font: 1, align: "left"},
	SubtotalLabelIndent: {name: "subtotal_indent", font: 1, align: "left", indent: 1},
	SubtotalAmount:      {name: "subtotal_amount", border: 1, amount: true},
	TotalLabel:          {name: "total", font: 1, align: "left"},
	TotalLabelIndent:    {name: "total_indent", font: 1, align: "left", indent: 1},
	TotalAmount:         {name: "total_amount", border: 2, amount: true},
	MemoLabel:           {name: "memo", font: 4, align: "left"},
	MemoAmount:          {name: "memo_amount", font: 4, amount: true},
	Footnote:            {name: "footnote", font: 5, align: "left"},
	FootnoteItalic:      {name: "footnote_italic", font: 6, align: "left"},
	NoteKey:             {name: "note_key", font: 1, align: "left"},
	NoteValue:           {name: "note_value", align: "left"},
	ShadedAmount:        {name: "shaded_amount", fill: 2, amount: true},
	ShadedText:          {name: "shaded_text", fill: 2, align: "right"},
	RightText:           {name: "text_right", align: "right"},
}

// usesExtra reports whether a cell of the workbook has an extra style.
func (w *Workbook) usesExtra() bool {
	for _, s := range w.Sheets {
		for _, row := range s.Rows {
			for _, c := range row {
				if c.Style >= firstExtra {
					return true
				}
			}
		}
	}
	return false
}

// Name is the style's name, as the cell dump shows it.
func (s StyleID) Name() string {
	if s < 0 || int(s) >= len(styles) {
		return "unknown"
	}
	return styles[s].name
}

// Amount number formats by the units amounts are shown in. The trailing
// commas scale the display only: the cells hold the exact amounts.
// Negatives are in parentheses, nil is a dash.
const (
	FormatThousands = `#,##0,;(#,##0,);"–"`
	FormatUnits     = `#,##0;(#,##0);"–"`
	FormatMillions  = `#,##0.0,,;(#,##0.0,,);"–"`
)

// amountFmtID is the amount format's numFmtId: the first custom id.
const amountFmtID = 164
