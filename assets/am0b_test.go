package assets

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// AM0b: the holding kinds, the cm rating scale beside the portfolio's
// scheme, statement_schedule, and the new asset class labels.

// A rule on kind mortgages loads (it matches nothing yet); an unknown kind
// fails naming the four.
func TestHoldingKindsAM0b(t *testing.T) {
	d := newPoolDir(t)
	if _, err := loadOldAssumptions(d.write("m.yaml", "investment_expense: [{kind: mortgages, value: 0.002}, {value: 0.001}]\ndefaults: {method: haircut, rate: 0}\n"), nil); err != nil {
		t.Fatalf("kind mortgages: %v", err)
	}
	_, err := loadOldAssumptions(d.write("l.yaml", "investment_expense: [{kind: loans, value: 0.002}, {value: 0.001}]\ndefaults: {method: haircut, rate: 0}\n"), nil)
	if err == nil {
		t.Fatal("kind loans loaded")
	}
	for _, k := range []string{"bonds", "external", "mortgages", "structured"} {
		if !strings.Contains(err.Error(), k) {
			t.Errorf("kind loans: %v does not name %s", err, k)
		}
	}
}

// Rating keys may be in the portfolio's scheme or in cm; a key in neither
// names both scales; a cm key needs no scheme.
func TestRatingKeysAcrossScales(t *testing.T) {
	d := newPoolDir(t)
	load := func(name, scheme, keys string) (*oldAssumptions, error) {
		body := "investment_expense: 0.001\ndefaults: {method: haircut, rate: [" + keys + ", {value: 0.002}]}\n"
		if scheme != "" {
			body = "ratings: {scheme: " + scheme + "}\n" + body
		}
		return loadOldAssumptions(d.write(name, body), nil)
	}
	a, err := load("letters.yaml", "letters", "{rating: AA, value: 0.0003}, {rating: cm2, value: 0.0011}")
	if err != nil {
		t.Fatalf("letters with AA and CM2: %v", err)
	}
	if x, _ := a.forHolding(assumptions.Holding{ID: "M", Kind: "mortgages", Rating: "CM2"}, a.Class, nil); x.defaultRate != 0.0011 {
		t.Fatalf("CM2 rule: %v", x.defaultRate)
	}
	if x, _ := a.forHolding(holding("AA"), a.Class, nil); x.defaultRate != 0.0003 {
		t.Fatalf("AA rule: %v", x.defaultRate)
	}
	_, err = load("cm6.yaml", "letters", "{rating: CM6, value: 0.001}")
	if err == nil || !strings.Contains(err.Error(), "rating CM6 is in neither the letters scheme (AAA … NR) nor the commercial mortgage scale (CM1 … CM5)") {
		t.Fatalf("CM6: %v", err)
	}
	if _, err := load("naic.yaml", "naic", "{rating: 2, value: 0.001}, {rating: CM2, value: 0.002}"); err != nil {
		t.Fatalf("naic with 2 and CM2: %v", err)
	}
	if _, err := load("none.yaml", "", "{rating: CM3, value: 0.001}"); err != nil {
		t.Fatalf("cm key with no scheme: %v", err)
	}
	if _, err := load("noneA.yaml", "", "{rating: A, value: 0.001}"); err == nil || !strings.Contains(err.Error(), "needs ratings.scheme") {
		t.Fatalf("letters key with no scheme: %v", err)
	}
	// A rule by rating takes a cm key too.
	b, err := loadOldAssumptions(d.write("by.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0\ndefaults: {method: haircut, rate: [{rating: A, value: 0.0005}, {rating: cm4, value: 0.003}, {value: 0.002}]}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := b.forHolding(assumptions.Holding{ID: "M", Kind: "mortgages", Rating: "CM4"}, b.Class, nil); x.defaultRate != 0.003 {
		t.Fatalf("by_rating CM4: %v", x.defaultRate)
	}
	if ratingScaleFor("mortgages", RatingsLetters) != RatingsCM || ratingScaleFor("bonds", RatingsNAIC) != RatingsNAIC ||
		ratingScaleFor("structured", RatingsLetters) != RatingsLetters || ratingScaleFor("external", "") != "" {
		t.Fatal("ratingScaleFor")
	}
}

// statement_schedule reads in any case, a bad value is a row error listing
// D, B, BA, a blank bond reads D, a blank external asset stays blank, and a
// rule on it matches.
func TestStatementSchedule(t *testing.T) {
	d := newPoolDir(t)
	head := strings.TrimSuffix(bondHead, "\n") + ",statement_schedule\n"
	extH := strings.TrimSuffix(extHead, "\n") + ",statement_schedule\n"
	assume := d.write("a.yaml", "ratings: {scheme: letters}\ninvestment_expense: [{statement_schedule: BA, value: 0.004}, {value: 0.001}]\ndefaults: {method: par_decrement, rate: 0.002}\n")
	load := func(bonds, ext string) (*Config, error) {
		p := oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("bonds", RecordBondHoldings, head+bonds)}}
		if ext != "" {
			p.Holdings = append(p.Holdings, d.holdings("ext", RecordExternalHoldings, extH+ext))
			p.Cashflows = []FileRef{{File: d.write("flows.csv", flowHead+extFlows("X1")), Layout: d.layout("flows", RecordExternalCashflows, flowHead)}}
		}
		return LoadPool(d.spec(oldSpec(p)), LoadOptions{InterestRates: tradingRates(t)})
	}
	c, err := load("A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,ba\nB1,fixed,500000,520000,515000,0.06,2,2036-03-15,BBB,\n", "X1,100000,100000,99000,AA,\n")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, b := range c.Bonds {
		got[b.ID] = b.StatementSchedule
	}
	if got["A1"] != "BA" || got["B1"] != "D" || got["X1"] != "" || !c.HasStatementSchedule {
		t.Fatalf("schedules %v, has %v", got, c.HasStatementSchedule)
	}
	for _, b := range c.Bonds {
		want := 0.001
		if b.ID == "A1" {
			want = 0.004
		}
		if e := c.expenseRate(&b); !near(e, want, 1e-15) {
			t.Errorf("%s expense %v, want %v", b.ID, e, want)
		}
	}
	if _, err := load("A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,C\n", ""); err == nil ||
		!strings.Contains(err.Error(), `statement_schedule "C" must be D, B or BA`) {
		t.Fatalf("schedule C: %v", err)
	}
	if c, err := load("A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,\n", ""); err != nil || c.HasStatementSchedule || c.Bonds[0].StatementSchedule != "D" {
		t.Fatalf("blank everywhere: %v", err)
	}
	if _, err := loadOldAssumptions(d.write("bad.yaml", "investment_expense: [{statement_schedule: E, value: 0.004}, {value: 0.001}]\ndefaults: {method: haircut, rate: 0}\n"), nil); err == nil ||
		!strings.Contains(err.Error(), "statement_schedule") {
		t.Fatalf("rule on E: %v", err)
	}
}

// A run with asset classes reports the eight labels before AM0b always and
// a new label only when a holding or template carries it, in AssetClasses
// order; a holding with clo reports in its own class.
func TestNewAssetClassLabels(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, minimum: 1000}\nstrategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, float_3m_5y: 0.5}, shortfall: sell_pro_rata}\n")
	c.Bonds[0].AssetClass = "corporate"
	c.HasAssetClass = true
	liab := make([]float64, 24)
	r := runStrategy(t, c, 24, 5e5, liab)
	classes := func(r *Result) []string {
		var out []string
		for _, cv := range r.ByClass {
			out = append(out, cv.Class)
		}
		return out
	}
	if got := classes(r); !slices.Equal(got, alwaysReportedClasses) {
		t.Fatalf("no new label: %v", got)
	}
	c.Bonds[1].AssetClass = "clo"
	r = runStrategy(t, c, 24, 5e5, liab)
	want := []string{"treasury", "agency", "municipal", "corporate", "private", "mbs", "mortgage", "clo", "other"}
	if got := classes(r); !slices.Equal(got, want) {
		t.Fatalf("with clo: %v", got)
	}
	k := slices.Index(want, "clo")
	if !near(r.OpeningByClass[k].BookValue[0], c.Bonds[1].BookValue, 1e-9) || r.ByClass[k].BookValue[0] <= 0 {
		t.Fatalf("clo opening %v, month 1 %v", r.OpeningByClass[k].BookValue[0], r.ByClass[k].BookValue[0])
	}
	for _, cl := range []string{"cmbs", "clo", "abs", "private_credit"} {
		if c, err := checkClass(strings.ToUpper(cl)); err != nil || c != cl {
			t.Errorf("class %s: %v", cl, err)
		}
	}
	if AssetClasses[len(AssetClasses)-1] != "other" {
		t.Fatal("other is not last")
	}
}
