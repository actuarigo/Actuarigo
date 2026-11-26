package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// OT1d: a juvenile nonsmoker whole life reserves on the shipped 2001 CSO
// and 2017 CSO, reading its own row (issue age 5 of the nonsmoker block:
// composite rates below the block's first published issue age, the
// nonsmoker rates from there), not the nearest one. Its net level reserve
// satisfies the retrospective identity on that row's rates, and is neither
// the composite juvenile's reserve nor the reserve the block's first
// published row gives.
func TestUSStatJuvenileNonsmokerReserves(t *testing.T) {
	const issueAge = 5
	for _, c := range []struct {
		table string
		first int // the nonsmoker block's first published issue age
	}{{"../tables/USA_Mortality/2001_cso_anb.csv", 16}, {cso17, 18}} {
		juvenile := func(age int, smoker assumptions.SmokerStatus) lifeCase {
			mp := projection.ModelPoint{IssueAge: age, Sex: assumptions.Male, Smoker: smoker, PayYears: 100 - age, ModalPremium: 5}
			return valueLife(t, projection.ProductWholeLife, c.table, "0.04", "net_level", "timing: terminal_interpolated", mp)
		}
		ns := juvenile(issueAge, assumptions.Nonsmoker)
		for _, yr := range []int{1, 10, 20, 40, 80} {
			v := ns.v[12*yr]
			if math.IsNaN(v) || v <= 0 || v >= 1000 {
				t.Errorf("%s: V(%d) = %v, want a reserve between 0 and the face", c.table, yr, v)
			}
			if r := retrospective(ns.lv, yr); math.Abs(r-v) > 1e-9 {
				t.Errorf("%s: V(%d) = %.12f, retrospective %.12f", c.table, yr, v, r)
			}
		}
		if comp := juvenile(issueAge, ""); comp.v[12*40] == ns.v[12*40] {
			t.Errorf("%s: the nonsmoker's V(40) equals the composite's, %v", c.table, ns.v[12*40])
		}
		if nearest := juvenile(c.first, assumptions.Nonsmoker); nearest.v[12*10] == ns.v[12*10] {
			t.Errorf("%s: issue age %d reads issue age %d's reserve, %v", c.table, issueAge, c.first, ns.v[12*10])
		}
	}
}
