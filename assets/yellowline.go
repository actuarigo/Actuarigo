package assets

// The yellow line (AM3d, decision D5): a structured holding (CMBS, CLO or
// ABS) rated below A loads and runs, with one warning that the window
// approximation's tail fit falls off there. Below the line is a rating
// that is not A or better: on the letters scheme anything but AAA, AA and
// A (so BBB, BB, B, CCC and NR); on the NAIC scheme anything but 1; and a
// blank rating, which is not known to be A or better. No other kind is
// checked, and no structure has a rule of its own. A warning, never a
// gate: no number reads it.

// YellowLineMessage is the yellow line's one text, which the load report,
// the run log and the GUI's banner all show.
const YellowLineMessage = "rated below A: this approximation can misstate cash flows under severe credit stress; externally projected cash flows are recommended"

// YellowLineHolding is a holding below the yellow line: its asset ID and
// its rating as loaded ("" for blank).
type YellowLineHolding struct {
	ID, Rating string
}

// BelowYellowLine says whether b is a structured holding below the line
// (the GUI's holdings wizard counts a file's, AM5a).
func (b *Bond) BelowYellowLine() bool { return belowYellowLine(b) }

// belowYellowLine says whether b is a structured holding below the line.
// b's rating is as loaded: checked and in the scheme's case.
func belowYellowLine(b *Bond) bool {
	if b.Kind() != KindStructured {
		return false
	}
	switch b.Rating {
	case "AAA", "AA", "A", "1":
		return false
	}
	return true
}

// The red line (AM3d): what is not an internal record at all. These texts
// are field and record help, read by the layout catalogues and the GUI's
// holdings wizard.
const (
	// StructuredRedLine names the assets no internal record takes, for the
	// structured record's help.
	StructuredRedLine = "Equity and equity-like assets (common and preferred stock, private equity and other LP fund interests, real estate funds, hedge funds, JV equity), agency and non-agency RMBS and CMOs, residual and equity tranches and esoteric ABS are not internal records: use external cash flows (external_holdings with external_cashflows)."
	// MortgageRedLine says where private credit belongs.
	MortgageRedLine = "Private credit funds reporting as a fund (NAV, capital calls, distributions) stay external (external_holdings with external_cashflows); a private credit loan or note can be a bond or mortgage row with statement_schedule BA."
)
