package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// CheckParTerms is the projection's own check of a record's participating
// terms against its line's dividends: the GUI's save reads it, so the two
// cannot disagree.
func TestCheckParTerms(t *testing.T) {
	scale := &assumptions.Dividends{Method: assumptions.DividendMethodScale}
	bonus := &assumptions.Dividends{Method: assumptions.DividendMethodBonus, Bonus: &assumptions.Bonus{}}
	for _, c := range []struct {
		name string
		par  ParTerms
		d    *assumptions.Dividends
		want string
	}{
		{"no terms, no block", ParTerms{}, nil, ""},
		{"terms, no block", ParTerms{PUAFace: 100}, nil, "need a line with a dividends block"},
		{"option, no block", ParTerms{DividendOption: DividendCash}, nil, "need a line with a dividends block"},
		{"terms, scale", ParTerms{DividendOption: DividendPUA, PUAFace: 100, DividendAccumulations: 5}, scale, ""},
		{"no terms, bonus", ParTerms{PUAFace: 100}, bonus, ""},
		{"option, bonus", ParTerms{DividendOption: DividendPUA}, bonus, `dividend_option "pua" is for scale dividends`},
		{"accumulations, bonus", ParTerms{DividendAccumulations: 5}, bonus, "are for scale dividends"},
	} {
		mp := &ModelPoint{ID: "P1", Participating: c.par}
		err := mp.CheckParTerms(c.d)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "P1: ")) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
