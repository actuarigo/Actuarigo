package projection

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The secondary life changes mortality matching only. Insured-only expense
// rules must remain resolved for the insured even when spouse attributes differ.
func TestRepairSecondaryMortalityLookup(t *testing.T) {
	for _, product := range []string{ProductTerm, ProductWholeLife} {
		for _, sexSpecific := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/sexSpecific%t", product, sexSpecific), func(t *testing.T) {
				base, err := filepath.Abs("../testdata/liability_assumptions_term.yaml")
				if err != nil {
					t.Fatal(err)
				}
				mortalityScalar := "1"
				spouseAnnual := .03
				if sexSpecific {
					mortalityScalar = "[{sex: female, value: 2}, {sex: male, value: 1}]"
					spouseAnnual = .06
				}
				var table strings.Builder
				table.WriteString("attained_age,rate\n")
				for age := 0; age <= 120; age++ {
					fmt.Fprintf(&table, "%d,%g\n", age, float64(age)/1000)
				}
				tablePath := writeTemp(t, "mortality.csv", table.String())
				file := writeTemp(t, "basis.yaml", fmt.Sprintf(`format_version: 2
extends: %q
mortality:
  table: %q
  scalar: %s
  improvement: {rate: 0, type: generational, base_year: 2026}
expenses:
  items:
    - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 150}
    - {name: "Acquisition per 1,000 of face", counts_as: acquisition, charged_on: per_1000_face, rate: 0.5}
    - {name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: 0.05}
    - {name: Maintenance per policy, charged_on: per_policy, rate: [{issue_age: [40, 45], value: 120}]}
    - {name: Maintenance share of premium, charged_on: premium, rate: 0.025}
riders:
  - {name: SPOUSE, kind: term, life: secondary, term_years: 20}
`, base, tablePath, mortalityScalar))
				b, err := assumptions.LoadBasis(file)
				if err != nil {
					t.Fatal(err)
				}
				mp := ModelPoint{ID: "insured40-spouse30", Sex: assumptions.Male, IssueAge: 40, Face: 1000,
					PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 100}
				if product == ProductTerm {
					mp.Traditional.CoverageYears = 20
				}
				plain, err := Project(mp, b, Config{Product: product, HorizonMonths: 2})
				if err != nil {
					t.Fatal(err)
				}
				mp = attach(mp, "SPOUSE", ptr(500.0), &SecondaryLife{Sex: assumptions.Female, IssueAge: 30})
				r, err := Project(mp, b, Config{Product: product, HorizonMonths: 2})
				if err != nil {
					t.Fatal(err)
				}
				wantClaims := 100 * (1 - math.Pow(1-spouseAnnual, 1.0/12)) * 500
				if !near(r.Flows.Riders.ByRider[0].Claims[0], wantClaims, 1e-8) {
					t.Fatalf("spouse claims %g want age30 claims %g", r.Flows.Riders.ByRider[0].Claims[0], wantClaims)
				}
				if r.Flows.MaintenanceExpenses[0] != 1000 || r.Flows.MaintenanceExpenses[0] != plain.Flows.MaintenanceExpenses[0] {
					t.Fatalf("insured expense changed: %g, plain %g", r.Flows.MaintenanceExpenses[0], plain.Flows.MaintenanceExpenses[0])
				}
				// Genuine mortality mismatch keeps policy and rider context;
				// an explicit rider rate still bypasses inherited mortality.
				missingFile := writeTemp(t, "missing.yaml", fmt.Sprintf("format_version: 2\nextends: %q\nmortality:\n  scalar: [{issue_age: [40, 45], value: 1}]\n", file))
				missing, err := assumptions.LoadBasis(missingFile)
				if err != nil {
					t.Fatal(err)
				}
				_, err = Project(mp, missing, Config{Product: product, HorizonMonths: 2})
				if err == nil || !strings.Contains(err.Error(), mp.ID) || !strings.Contains(err.Error(), "SPOUSE") || !strings.Contains(err.Error(), "mortality.scalar") {
					t.Fatalf("missing spouse mortality context: %v", err)
				}
				missing.Riders[0].Mortality = assumptions.Flat(flatRate(t, ".07", false))
				explicit, err := Project(mp, missing, Config{Product: product, HorizonMonths: 2})
				if err != nil {
					t.Fatal(err)
				}
				if !near(explicit.Flows.Riders.ByRider[0].Claims[0], 100*(1-math.Pow(1-.07, 1.0/12))*500, 1e-8) {
					t.Fatalf("explicit rider mortality ignored")
				}
			})
		}
	}
}
