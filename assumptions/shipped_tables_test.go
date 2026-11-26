package assumptions

import (
	"strings"
	"testing"
)

// The 2017 CSO and the 2015 VBT ship as one keyed file each (tables/,
// built from the SOA's XTbML with tools/combine_tables.py). Each loads,
// every block covers issue ages 0 to 95 (the smoker-distinct and preferred
// blocks' rows below issue age 18 are OT1d's, TestShippedJuvenileRows), and
// a policy reads its own block: the rates below are the SOA's, copied from
// the XTbML.
func TestShippedCSOAndVBT(t *testing.T) {
	type want struct {
		k              TableKey
		minAge         int
		issueAge, year int
		q              float64
	}
	cases := []struct {
		file   string
		blocks int
		wants  []want
	}{
		{"../tables/USA_Mortality/2017_cso_loaded_anb.csv", 16, []want{
			{TableKey{Sex: Female}, 0, 0, 1, 0.0003},                                              // table 3288
			{TableKey{Sex: Female}, 0, 0, 26, 0.00041},                                            // its ultimate at age 25
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 0, 18, 1, 0.00083},                           // table 3291
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 0, 45, 1, 0.0003},   // table 3299
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 0, 45, 26, 0.01063}, // its ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 0, 60, 10, 0.02343},        // table 3308
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 0, 60, 26, 0.10346},        // its ultimate at age 85
			{TableKey{Sex: Male}, 0, 95, 26, 1},                                                   // table 3287 at age 120
		}},
		{"../tables/USA_Mortality/2015_vbt_anb.csv", 6, []want{
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 0, 40, 1, 0.00017}, // table 3265
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 0, 40, 26, 0.00688},
			{TableKey{Sex: Female}, 0, 10, 1, 7e-05}, // table 3274 (unismoke)
			{TableKey{Sex: Female}, 0, 10, 26, 0.00061},
		}},
	}
	for _, c := range cases {
		tbl, err := LoadSelectUltimateCSV(c.file)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(tbl.Blocks()); n != c.blocks {
			t.Errorf("%s: %d blocks, want %d", c.file, n, c.blocks)
		}
		for _, b := range tbl.Blocks() {
			if b.SelectPeriod != 25 || b.LastAge() != 120 || b.MinIssueAge+len(b.sel)-1 != 95 {
				t.Errorf("%s: a block with select period %d, issue ages %d to %d, last age %d; want 25, to 95, 120",
					c.file, b.SelectPeriod, b.MinIssueAge, b.MinIssueAge+len(b.sel)-1, b.LastAge())
			}
		}
		for _, w := range c.wants {
			b := tableBlock(t, tbl, w.k)
			if b.MinIssueAge != w.minAge {
				t.Errorf("%s %+v: first issue age %d, want %d", c.file, w.k, b.MinIssueAge, w.minAge)
			}
			if q := b.Qx(w.issueAge, w.year); q != w.q {
				t.Errorf("%s %+v issue age %d year %d: q = %g, want %g", c.file, w.k, w.issueAge, w.year, q, w.q)
			}
		}
	}

	// A standard policy reads the residual standard block; a class the 2017 CSO
	// has no block for is an error, not the smoker-distinct rates.
	cso, err := LoadSelectUltimateCSV("../tables/USA_Mortality/2017_cso_loaded_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}
	if b := tableBlock(t, cso, p.TableKey()); b.Qx(40, 1) == tableBlock(t, cso, TableKey{Sex: Male, Smoker: Nonsmoker}).Qx(40, 1) &&
		b.Qx(40, 5) == tableBlock(t, cso, TableKey{Sex: Male, Smoker: Nonsmoker}).Qx(40, 5) {
		t.Error("a standard policy reads the smoker-distinct block's rates")
	}
	if _, err := cso.For("", TableKey{Sex: Male, Smoker: Smoker, UWClass: SuperPreferred}); err == nil || !strings.Contains(err.Error(), "no rates for") {
		t.Errorf("smoker super_preferred on the 2017 CSO: err = %v, want no rates", err)
	}
}
