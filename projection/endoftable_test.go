package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A8: an FDA with a mortality scalar below 1 keeps the table's terminal
// rate: none in force, and no GLWB payments, past the table's last age.
func TestFDAEndsWithItsTable(t *testing.T) {
	line, mps := glwbLine(t, ProductFDA, 600, func(*assumptions.GLWB) {})
	b := *line.basis
	b.MortalityScalar, b.MortalityAdditive = assumptions.Flat(0.9), assumptions.Flat(0.0005)
	e, err := NewEngine(&b, line.cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, mp := range mps {
		pb, err := e.basis.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		last := pb.Mortality.LastAttainableAge(mp.IssueAge)
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		f, reached := &r.Flows, false
		for m := range f.InForce {
			age := mp.IssueAge + (mp.DurationMonths+m)/12
			if age == last {
				reached = true
			}
			if age > last && (f.InForce[m] != 0 || f.AnnuityPayments[m] != 0) {
				t.Fatalf("%s month %d: age %d past the table's %d with %v in force, paid %v", mp.ID, m+1, age, last, f.InForce[m], f.AnnuityPayments[m])
			}
		}
		if mp.ID == "EXHAUST_M78" && !reached {
			t.Fatalf("%s: never reaches the table's last age %d", mp.ID, last)
		}
	}
}

// A8: a life annuity on a table whose last rate is below 1: each life
// leaves at the age after the table ends, the second life of a joint
// annuity too.
func TestAnnuityLivesEndWithTheirTable(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("attained_age,rate\n")
	for a := 60; a <= 70; a++ {
		sb.WriteString(itoa(a) + ",0.05\n")
	}
	sb.WriteString("71,0.875\n")
	tbl, err := assumptions.ReadSelectUltimateCSV("short", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	b := basisWith(tbl)
	b.DiscountRate = 0.05
	b.MortalityScalar = assumptions.Flat(1.1) // a substandard life (0.875 × 1.1 < 1)
	single := spia(AnnuityLife, 0, 0)
	joint := single
	joint.Annuity.Joint, joint.Annuity.JointSex, joint.Annuity.JointIssueAge = true, assumptions.Female, 63
	for _, mp := range []ModelPoint{single, joint} {
		r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 240})
		if err != nil {
			t.Fatal(err)
		}
		f := &r.Flows
		for m := range f.InForce {
			age := mp.IssueAge + m/12
			switch {
			case age == 72 && f.QxAnnual[m] != 1:
				t.Fatalf("joint %v month %d: primary q %v at 72, the age after the table, want 1", mp.Annuity.Joint, m+1, f.QxAnnual[m])
			case age < 72 && f.QxAnnual[m] >= 1:
				t.Fatalf("joint %v month %d: primary q %v at %d, inside the table", mp.Annuity.Joint, m+1, f.QxAnnual[m], age)
			}
			if age2 := mp.Annuity.JointIssueAge + m/12; mp.Annuity.Joint && age2 > 71 && f.Annuity.SecondaryQx[m] != 1 {
				t.Fatalf("month %d: second life q %v at %d, past the table", m+1, f.Annuity.SecondaryQx[m], age2)
			}
		}
		// Both lives are past the table by the primary's age 72 + 3 (the
		// second life is 3 years younger): nobody in force after.
		if r.EndInForce != 0 || f.InForce[12*(75-mp.IssueAge)] != 0 {
			t.Fatalf("joint %v: in force %v at 75, %v at the end", mp.Annuity.Joint, f.InForce[12*(75-mp.IssueAge)], r.EndInForce)
		}
		if f.InForce[12*(72-mp.IssueAge)] == 0 {
			t.Fatalf("joint %v: nobody in force at 72", mp.Annuity.Joint)
		}
	}
}

func TestTermClaimsWithHeldMortalityColumn(t *testing.T) {
	tbl, err := assumptions.ReadSelectUltimateCSV("hold", strings.NewReader(`# actuarigo table: 1
# past last column: hold
issue_age,policy_year,rate
40,1,0.01
40,2,0.02
41,1,0.03
41,2,0.04
`))
	if err != nil {
		t.Fatal(err)
	}
	mp := limitedPayTerm
	mp.DurationMonths, mp.PolicyCount = 36, 1000
	r, err := Project(mp, basisWith(tbl), Config{Product: ProductTerm, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	// The held annual rate is 2%. Twelve months at 1 - 0.98^(1/12)
	// leave 0.98 × 1,000 = 980 survivors. The 20 deaths each pay
	// $100,000, for $2 million in claims with no competing decrements.
	if got := r.EndInForce; !near(got, 980, 1e-9) {
		t.Errorf("ending in force = %g, want 980", got)
	}
	var claims float64
	for _, x := range r.Flows.DeathBenefits {
		claims += x
	}
	if !near(claims, 2_000_000, 1e-6) {
		t.Errorf("annual death claims = %g, want 2 million", claims)
	}
}
