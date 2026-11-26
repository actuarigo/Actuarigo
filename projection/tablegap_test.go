package projection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// keyedMortality is a keyed mortality table with blocks for male and female,
// nonsmoker and smoker, and three classes, but no substandard class.
func keyedMortality(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("sex,smoker,uw_class,attained_age,rate\n")
	for _, sex := range []string{"M", "F"} {
		for _, sm := range []string{"NS", "SM"} {
			for _, c := range []string{"super_preferred", "preferred", "standard"} {
				for age := 0; age <= 120; age++ {
					fmt.Fprintf(&sb, "%s,%s,%s,%d,%v\n", sex, sm, c, age, min(0.001+float64(age)*0.0005, 1))
				}
			}
		}
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("tables/keyed.csv", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// A run whose policies' class the keyed mortality table lacks stops with one
// message: the input and the table, the blocks the policy could have meant,
// then the policy, then how many other policies share the combination
// (EM_2a). Policies of another combination are not counted, and the result
// is the same for any batch size or worker count.
func TestRunTableGapOneMessage(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	c := *b
	c.MortalityTable = assumptions.Flat(keyedMortality(t)).Named("mortality.table")
	e := engineFor(t, withEndowment(&c, nil), ProductTerm)
	cells := endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml")
	var mps []ModelPoint
	for i := range 40 {
		mp := cells[i%len(cells)]
		mp.ID = fmt.Sprintf("P%02d", i)
		mp.Sex, mp.Smoker, mp.UWClass = assumptions.Male, assumptions.Nonsmoker, assumptions.Standard
		if i >= 5 && i%3 == 0 { // 12 policies with the class the table lacks
			mp.UWClass = assumptions.Substandard
		}
		if i == 9 { // a smoker substandard: another combination
			mp.Smoker = assumptions.Smoker
		}
		mps = append(mps, mp)
	}
	for _, opt := range []RunOptions{{BatchSize: 1, Workers: 1}, {BatchSize: 4, Workers: 3}, {BatchSize: 100, Workers: 2}} {
		_, err := e.Run(context.Background(), NewSliceSource(mps), opt)
		var g *TableGapError
		if !errors.As(err, &g) {
			t.Fatalf("batch %d: error %v, want a TableGapError", opt.BatchSize, err)
		}
		want := "mortality.table (tables/keyed.csv) has no rates for male nonsmoker, substandard. " +
			"Its male nonsmoker rates are: super preferred, preferred, standard. Policy P06, and 10 more policies with the same combination."
		if err.Error() != want {
			t.Errorf("batch %d:\n got %s\nwant %s", opt.BatchSize, err, want)
		}
		if WithProduct(err, "wl") == nil || !strings.HasSuffix(err.Error(), "Policy P06, product wl, and 10 more policies with the same combination.") {
			t.Errorf("with the product: %s", err)
		}
		g.Product = ""
	}
}

// Another error before the policy whose table has no block is still the
// run's error: the first in input order wins.
func TestRunTableGapEarlierErrorWins(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	c := *b
	c.MortalityTable = assumptions.Flat(keyedMortality(t)).Named("mortality.table")
	e := engineFor(t, withEndowment(&c, nil), ProductTerm)
	cells := endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml")
	var mps []ModelPoint
	for i := range 6 {
		mp := cells[0]
		mp.ID = fmt.Sprintf("P%d", i)
		mp.Sex, mp.Smoker, mp.UWClass = assumptions.Male, assumptions.Nonsmoker, assumptions.Standard
		if i >= 3 {
			mp.UWClass = assumptions.Substandard
		}
		mps = append(mps, mp)
	}
	restore := SetPanicForTest("P1")
	defer restore()
	_, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{BatchSize: 1, Workers: 1})
	var g *TableGapError
	if err == nil || errors.As(err, &g) || !strings.Contains(err.Error(), "P1: internal error") {
		t.Fatalf("error %v, want the earlier policy's", err)
	}
}
