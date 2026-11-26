package reinsurance

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"testing"
)

// yrtLine is a YRT treaty entry with the test table's rates and extra keys.
func yrtLine(name, keys string) string {
	return "  - {name: " + name + ", form: yrt, " + keys + ", rates: {table: yrt.csv, scalar: 1}}\n"
}

// coinsLine is a coinsurance treaty entry with extra keys.
func coinsLine(name, keys string) string {
	return "  - {name: " + name + ", form: coinsurance, " + keys + ", allowance_pct_of_premium_by_policy_year: [0.1]}\n"
}

// bandErr checks the treaty file is refused when the line loads, with
// messages saying each of says.
func bandErr(t *testing.T, body string, says ...string) {
	t.Helper()
	err := mustLoad(t, body).CheckBands("ul_pool")
	if err == nil {
		t.Fatalf("accepted:\n%s", body)
	}
	for _, s := range says {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not say %q", err, s)
		}
	}
}

// bandOK checks the treaty file passes the load-time band check.
func bandOK(t *testing.T, body string) {
	t.Helper()
	if err := mustLoad(t, body).CheckBands("x"); err != nil {
		t.Errorf("refused: %v\n%s", err, body)
	}
}

// A5: a pool of 50%, 30% and 25% above 1,000,000 is refused when the file
// loads, whatever the policies' NAR (a: one reaching the band, b: none
// reaching it; the load reads no policy, so both are this one case), with
// the band and every member's share; c: 0.1 + 0.2 + 0.7, which is
// 1.0000000000000002 in floating point, is all of it, accepted.
func TestBandsPoolOverCommitted(t *testing.T) {
	pool := "treaties:\n" + yrtLine("pool_a", "excess_of_retention: 1000000, quota_share: 0.5") +
		yrtLine("pool_b", "excess_of_retention: 1000000, quota_share: 0.3") + yrtLine("pool_c", "excess_of_retention: 1000000, quota_share: 0.25")
	err := mustLoad(t, pool).CheckBands("ul_pool")
	want := `Line "ul_pool": the treaties cede more than all of the net amount at risk from 1,000,000 up — 105% in total (pool_a 50%, pool_b 30%, pool_c 25%). Lower the shares so they add up to at most 100% in that band.`
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
	bandOK(t, "treaties:\n"+yrtLine("a", "excess_of_retention: 1000000, quota_share: 0.1")+
		yrtLine("b", "excess_of_retention: 1000000, quota_share: 0.2")+yrtLine("c", "excess_of_retention: 1000000, quota_share: 0.7"))
}

// A7: 60% above 500,000 and 50% above 1,500,000 cede the band from
// 1,500,000 up at 110%; placed above 5,000,000 and 6,000,000, where a
// block may never reach, it is refused just the same. Split 60/40 below
// 1,500,000 and 50/50 above, the layers fit.
func TestBandsOverlappingLayers(t *testing.T) {
	bandErr(t, "treaties:\n"+yrtLine("low", "excess_of_retention: 500000, quota_share: 0.6")+yrtLine("high", "excess_of_retention: 1500000, quota_share: 0.5"),
		"from 1,500,000 up — 110% in total (low 60%, high 50%)")
	bandErr(t, "treaties:\n"+yrtLine("low", "excess_of_retention: 5000000, quota_share: 0.6")+yrtLine("high", "excess_of_retention: 6000000, quota_share: 0.5"),
		"from 6,000,000 up — 110% in total (low 60%, high 50%)")
	bandOK(t, "treaties:\n"+
		yrtLine("a1", "excess_of_retention: 500000, layer_limit: 1500000, quota_share: 0.6")+yrtLine("b1", "excess_of_retention: 500000, layer_limit: 1500000, quota_share: 0.4")+
		yrtLine("a2", "excess_of_retention: 1500000, quota_share: 0.5")+yrtLine("b2", "excess_of_retention: 1500000, quota_share: 0.5"))
}

// A3: coinsurance of 50% and a pool of 60% and 40% above 2,000,000 on the
// whole NAR: the band from 2,000,000 up is ceded at 150%. On the retained
// NAR (applies_to_retained) the pool fits.
func TestBandsCoinsuranceAndWholeNARPool(t *testing.T) {
	coins := coinsLine("coins", "quota_share: 0.5")
	bandErr(t, "treaties:\n"+coins+yrtLine("pool_a", "excess_of_retention: 2000000, quota_share: 0.6")+yrtLine("pool_b", "excess_of_retention: 2000000, quota_share: 0.4"),
		`Line "ul_pool": the treaties cede more than all of the net amount at risk from 2,000,000 up — 150% in total (coins 50%, pool_a 60%, pool_b 40%)`,
		"applies_to_retained: true")
	bandOK(t, "treaties:\n"+coins+yrtLine("pool_a", "excess_of_retention: 2000000, quota_share: 0.6, applies_to_retained: true")+
		yrtLine("pool_b", "excess_of_retention: 2000000, quota_share: 0.4, applies_to_retained: true"))
	// Over-full on the retained NAR.
	bandErr(t, "treaties:\n"+coins+yrtLine("a", "excess_of_retention: 2000000, quota_share: 0.6, applies_to_retained: true")+
		yrtLine("b", "excess_of_retention: 2000000, quota_share: 0.6, applies_to_retained: true"),
		"the net amount at risk the coinsurance and modco leave the company from 2,000,000 up — 120% in total (a 60%, b 60%)")
}

// A share that varies by policy is checked at the largest value its rules
// give; one read from the in-force file at all of it. A layered
// coinsurance cedes at most its share of the NAR (share × the face in its
// layer ÷ the face, largest at its upper edge, or with no limit on the
// face for a layer with no upper edge).
func TestBandsLargestShare(t *testing.T) {
	byPlan := coinsLine("coins", "quota_share: [{plan: MP5, value: 0.5}, {value: 0.2}]")
	bandOK(t, "treaties:\n"+byPlan+yrtLine("y", "quota_share: 0.5"))
	bandErr(t, "treaties:\n"+byPlan+yrtLine("y", "quota_share: 0.6"), "from 0 up — 110% in total (coins 50%, y 60%)")
	bandErr(t, "treaties:\n"+coinsLine("c", "quota_share: {from_inforce: share, default: 0.1}")+yrtLine("y", "quota_share: 0.1"), "(c 100%, y 10%)")

	bandErr(t, "treaties:\n"+coinsLine("band", "layer_limit: 600")+yrtLine("y", "quota_share: 0.5"), "150% in total (band 100%, y 50%)")
	bandErr(t, "treaties:\n"+coinsLine("above", "excess_of_retention: 600")+yrtLine("y", "quota_share: 0.5"), "150% in total (above 100%, y 50%)")
	bandOK(t, "treaties:\n"+coinsLine("half", "layer_limit: 1000000, quota_share: 0.5")+yrtLine("y", "quota_share: 0.5"))
	// The average over the face: half of the first 1,000,000 and all above
	// 2,000,000 averages at most 1/2 at a face of 1,000,000 or 2,000,000 and
	// tends to all of it.
	bandErr(t, "treaties:\n"+coinsLine("low", "layer_limit: 1000000, quota_share: 0.5")+coinsLine("top", "excess_of_retention: 2000000")+yrtLine("y", "quota_share: 0.1"),
		"110% in total (top 100%, y 10%)")
}

// Treaties that never cede the same policy in the same month are not
// compared: in force only and new business only; recaptured at a date and
// effective from it. A recapture after a policy year still cedes a policy
// issued later.
func TestBandsScopesAndDates(t *testing.T) {
	bandOK(t, "treaties:\n"+yrtLine("old", "quota_share: 1, applies_to: inforce_only")+yrtLine("new", "quota_share: 1, applies_to: new_business_only"))
	bandErr(t, "treaties:\n"+yrtLine("old", "quota_share: 1")+yrtLine("new", "quota_share: 0.5, applies_to: new_business_only"),
		"from 0 up (on new business) — 150% in total (old 100%, new 50%)")
	bandOK(t, "treaties:\n"+yrtLine("old", "quota_share: 1, recapture_date: 2030-06-30")+yrtLine("new", "quota_share: 1, effective: 2030-06-30"))
	bandErr(t, "treaties:\n"+yrtLine("old", "quota_share: 1, recapture_date: 2030-06-30")+yrtLine("new", "quota_share: 1, effective: 2029-01-01"),
		"from 0 up (from 2029-01-01, until 2030-06-30) — 200% in total")
	bandErr(t, "treaties:\n"+yrtLine("old", "quota_share: 1, recapture_after_policy_year: 5")+yrtLine("new", "quota_share: 1, effective: 2030-06-30"),
		"(from 2030-06-30) — 200% in total")
}

// Every over-full band of a line is reported, each once.
func TestBandsEveryBand(t *testing.T) {
	err := mustLoad(t, "treaties:\n"+coinsLine("a", "excess_of_retention: 1000")+coinsLine("b", "excess_of_retention: 1000")+
		yrtLine("x", "quota_share: 0.7")+yrtLine("y", "quota_share: 0.7")).CheckBands("l")
	if err == nil {
		t.Fatal("accepted")
	}
	msg := err.Error()
	for _, s := range []string{"the face from 1,000 up — 200% in total (a 100%, b 100%)", "the net amount at risk from 0 up"} {
		if strings.Count(msg, s) != 1 {
			t.Errorf("%q is not said once in %q", s, msg)
		}
	}
}

// The ladder is the same whichever order the treaties are listed in: the
// same bands, totals (to rounding) and treaties in each.
func TestLadderOrder(t *testing.T) {
	entries := []string{
		coinsLine("coins", "quota_share: 0.3"),
		"  - {name: mod, form: modco, quota_share: 0.2, allowance_pct_of_premium_by_policy_year: [0.1], modco_rate: 0.04}\n",
		yrtLine("l1a", "applies_to_retained: true, excess_of_retention: 250000, layer_limit: 1000000, quota_share: 0.6"),
		yrtLine("l1b", "applies_to_retained: true, excess_of_retention: 250000, layer_limit: 1000000, quota_share: 0.4"),
		yrtLine("l2", "applies_to_retained: true, excess_of_retention: 1000000"),
		yrtLine("w", "excess_of_retention: 3000000, quota_share: 0.1"),
	}
	type band struct {
		amount       LadderAmount
		lower, upper float64
		total        float64
		names        string
	}
	ladderOf := func(order []int) []band {
		body := "treaties:\n"
		for _, i := range order {
			body += entries[i]
		}
		var out []band
		for _, l := range mustLoad(t, body).Ladders() {
			for _, b := range l.Bands {
				var names []string
				for _, tr := range b.Treaties {
					names = append(names, tr.Name)
				}
				slices.Sort(names)
				out = append(out, band{l.Amount, b.Lower, b.Upper, b.Total, strings.Join(names, ",")})
			}
		}
		slices.SortFunc(out, func(a, b band) int {
			if c := strings.Compare(string(a.amount), string(b.amount)); c != 0 {
				return c
			}
			return cmp.Compare(a.lower, b.lower)
		})
		return out
	}
	want := ladderOf([]int{0, 1, 2, 3, 4, 5})
	if len(want) == 0 {
		t.Fatal("no bands")
	}
	for _, order := range [][]int{{5, 4, 3, 2, 1, 0}, {2, 0, 4, 1, 5, 3}, {1, 3, 5, 0, 2, 4}} {
		got := ladderOf(order)
		if len(got) != len(want) {
			t.Fatalf("order %v: %d bands, want %d", order, len(got), len(want))
		}
		for i := range got {
			g, w := got[i], want[i]
			if g.amount != w.amount || g.lower != w.lower || g.upper != w.upper || g.names != w.names || math.Abs(g.total-w.total) > 1e-15 {
				t.Errorf("order %v: band %+v, want %+v", order, g, w)
			}
		}
	}
}

// The band calculator: bands between every edge, the covering shares
// added up, over-full above 1 with the share tolerance.
func TestLadder(t *testing.T) {
	bands := Ladder([]BandLayer{
		{Name: "a", Layer: Layer{Lower: 0, Upper: 100, Share: 0.5}},
		{Name: "b", Layer: Layer{Lower: 50, Upper: math.Inf(1), Share: 0.6}},
	})
	want := []struct{ lo, hi, total float64 }{{0, 50, 0.5}, {50, 100, 1.1}, {100, math.Inf(1), 0.6}}
	if len(bands) != len(want) {
		t.Fatalf("%d bands, want %d", len(bands), len(want))
	}
	for i, w := range want {
		b := bands[i]
		if b.Lower != w.lo || b.Upper != w.hi || math.Abs(b.Total-w.total) > 1e-15 || b.OverFull() != (w.total > 1) {
			t.Errorf("band %d: %+v, want %+v", i, b, w)
		}
	}
	if lo, hi, total, ok := OverFullBand(2, func(i int) Layer { return []Layer{{0, 100, 0.5}, {50, math.Inf(1), 0.6}}[i] }); !ok || lo != 50 || hi != 100 || math.Abs(total-1.1) > 1e-15 {
		t.Errorf("over-full band %v %v %v %v", lo, hi, total, ok)
	}
	if FormatAmount(1234567.5) != "1,234,567.5" || FormatAmount(100) != "100" || FormatAmount(-1000) != "-1,000" {
		t.Errorf("FormatAmount: %s %s %s", FormatAmount(1234567.5), FormatAmount(100), FormatAmount(-1000))
	}
}
