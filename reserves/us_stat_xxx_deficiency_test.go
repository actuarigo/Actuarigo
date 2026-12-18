package reserves

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditModel830DeficiencyIncludesLaterSegments(t *testing.T) {
	mp := xxxPoint(t, []float64{0, .01, .01, .10, .10})
	pb := xxxBasis(t, "0", "", "deficiency: svl", &mp)
	value, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if segsString(value.segs) != "(1-2),(3-4)" {
		t.Fatalf("fixture does not have segments (1-2),(3-4): %s", segsString(value.segs))
	}
	// Model 830 §§4H(4),6B and A-830 ¶¶11(d),22: at the end of
	// year 1, the segmented CRVM basic reserve is zero (the year-2
	// net premium is .36; the full second segment breaks even).
	// The unitary reserve is negative. At 0% and with all remaining
	// net premiums capped, quantity A is the sum of each year's
	// death benefit less capped premium, weighted by survival:
	// (.36-.01) + .99964*(1.61-.10)
	//             + .99964*.99839*(1.70-.10).
	const want = (.36 - .01) + .99964*(1.61-.10) + .99964*.99839*(1.70-.10)
	check(t, "end-of-year-1 deficiency", value.D[1], want, 1e-9)
}

func TestAuditModel830DeficiencyUsesUnitaryBasis(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 1, .10, .50, .01})
	pb := xxxBasis(t, "0", "", "deficiency: svl", &mp)
	value, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Model 830 §6B(1) and A-830 ¶22(a): when the unitary basis
	// binds, cap the premiums on that basis. At 0% with q1=.0002,
	// q2=.00036, q3=.00161, q4=.00170, the weights at year 1
	// are 1, .99964, and .99964*.99839. The unitary reserve is
	// $2.049766747208 under the configured CRVM method and the
	// segmented reserve is only $.294550810015 (see below).
	const renewalBenefits = .36 + .99964*1.61 + .99964*.99839*1.70
	const renewalGross = .1 + .99964*.5 + .99964*.99839*.01
	// Reconstruct the configured unitary CRVM basic. Its year-2
	// renewal amount for the allowance is proportional to $.10.
	const unitaryK = (.2 + .9998*renewalBenefits +
		(.10*renewalBenefits/renewalGross - .2)) / (1 + .9998*renewalGross)
	const unitary = renewalBenefits - unitaryK*renewalGross
	const segmented = .36 - (.2+.9998*.36+(.1*.36/.1-.2))/(1+.9998*.1)*.1
	if unitary <= segmented {
		t.Fatal("the hand-calculated unitary reserve must bind")
	}
	check(t, "unitary basic reserve", value.cands[1].V[1], unitary, 1e-9)
	// The factor is greater than 1, so all remaining gross
	// premiums replace the net premiums on the unitary method.
	const want = renewalBenefits - renewalGross - unitary
	check(t, "end-of-year-1 unitary deficiency", value.D[1], want, 1e-9)
}

// Appendix A-830 ¶22(a)(iii) uses segmented premiums when both methods
// give the same basic reserve. Their computed values can differ by ulps.
func TestModel830DeficiencyTieUsesSegmentedBasis(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 20, 20, 40, 40})
	mp.Face = 100
	table := filepath.Join(t.TempDir(), "tied.csv")
	var rows strings.Builder
	rows.WriteString("sex,smoker,attained_age,rate\n")
	for age := 40; age <= 120; age++ {
		q := .1
		if age >= 43 {
			q = .9
		}
		if age == 120 {
			q = 1
		}
		fmt.Fprintf(&rows, "M,NS,%d,%g\n", age, q)
	}
	if err := os.WriteFile(table, []byte(rows.String()), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, table, "0", "crvm", "deficiency: svl"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	got, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if segsString(got.segs) != "(1-2),(3-4)" || len(got.cands) != 2 {
		t.Fatalf("need two segments and a unitary candidate, got %s and %d candidates", segsString(got.segs), len(got.cands))
	}
	// Both CRVM reserves are $0 after year 1. The year-2 segmented
	// net premium equals its $10 death cost. Capping years 3 and 4
	// at $40 produces .9 × [($10−$40)+.9 × ($90−$40)] = $13.50.
	check(t, "segmented basic", got.cands[0].V[1], 0, 1e-9)
	check(t, "unitary basic", got.cands[1].V[1], 0, 1e-9)
	check(t, "segmented deficiency on a tie", got.D[1], 13.50, 1e-9)
}

func TestModel830DeficiencyKeepsSection7Scope(t *testing.T) {
	mp := xxxPoint(t, []float64{0, .01, .01, .10, .10})
	pb := xxxBasis(t, "0", "", "deficiency: svl", &mp)
	pb.section7 = true // run the same synthetic term as a UL guarantee window
	value, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The existing Step 2 calculation is local to this segment:
	// its next annual death benefit costs $.36, capped premium $.01.
	check(t, "Section 7 Step 2 deficiency remains in scope", value.D[1], .35, 1e-9)
}
