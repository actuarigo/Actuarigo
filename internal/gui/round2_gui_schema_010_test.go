package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

const probeBase = `basis_name: base
discount_rate: 0.05
lapse_by_policy_year: []
paid_up_lapse_by_policy_year: []
rpu_election: 0.0
expenses:
  items:
    - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 100}
    - {name: "Acquisition per 1,000 of face", counts_as: acquisition, charged_on: per_1000_face, rate: 1}
    - {name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: 0.1}
    - {name: Maintenance per policy, charged_on: per_policy, rate: 10}
    - {name: Maintenance share of premium, charged_on: premium, rate: 0.02}
commissions:
  items:
    - {name: First-year commission, rate: 0.9, to_policy_year: 1}
    - {name: Renewal commission, rate_by_policy_year: [0.05, 0.02], from_policy_year: 2}
mortality:
  table: TABLE
  scalar: 1.00
  improvement:
    rate: 0.00
    type: generational
    base_year: 2000
dividends:
  scale:
    table: scale.csv
  pua_purchase_rate: {table: purchase.csv}
  accumulation_rate: 0.03
  scale_scalar_by_calendar_year: {2027: 0.90, 2030: 0.80}
`

// A child that extends a base and changes a name: number map
// (scale_scalar_by_calendar_year, kindMap): an entry the user deletes on the
// page stays in force from the base after the save.
func TestAuditOverrideMapEntryRemoved(t *testing.T) {
	dir := t.TempDir()
	table, _ := filepath.Abs("../../testdata/tables/2015_preneed_basic_male_alb.csv")
	os.WriteFile(filepath.Join(dir, "scale.csv"), []byte("issue_age,policy_year,rate\n35,1,0\n35,2,2.5\n35,3,3.0\n36,1,0\n36,2,2.6\n36,3,3.1\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "purchase.csv"), []byte("attained_age,rate\n35,0.25\n36,0.26\n37,0.27\n"), 0o644)
	base := filepath.Join(dir, "base.yaml")
	os.WriteFile(base, []byte(fmt.Sprintf("%s", replaceTable(probeBase, table))), 0o644)
	child := filepath.Join(dir, "child.yaml")
	os.WriteFile(child, []byte("extends: base.yaml\nbasis_name: child\n"), 0o644)
	raw, _ := os.ReadFile(child)
	ov, err := readOverrides(child, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	key := "dividends.scale_scalar_by_calendar_year"
	t.Logf("opened: %v", ov.values[key])
	// The user deletes the 2030 entry and sets 2027 to 0.85.
	vals := jsonRoundMap(ov.values)
	vals[key] = map[string]any{"2027": 0.85}
	set := map[string]bool{key: true}
	for _, k := range ov.overrides {
		set[k] = true
	}
	out, err := emitOverrides(vals, set, nil, base, dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(child, out, 0o644)
	t.Logf("saved:\n%s", out)
	raw, _ = os.ReadFile(child)
	ov2, err := readOverrides(child, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(ov2.values[key])
	t.Logf("reopened: %s; loader: %v", got, b.Dividends.ScaleByCalendarYear)
	// The 2027 change multiplies the dividend by 0.85 from 2027 onward.
	// With no 2030 entry, 2030 also pays 0.85 times the unscaled dividend.
	if y := b.Dividends.CalendarScalar(2030); y != 0.85 {
		t.Errorf("2030 dividend scalar = %v, want 0.85", y)
	}
	if len(b.Dividends.ScaleByCalendarYear) != 1 {
		t.Errorf("saved {2027: 0.85}; the engine reads %v (the base's 2030 entry kept)", b.Dividends.ScaleByCalendarYear)
	}
}

func replaceTable(s, table string) string {
	out := []byte{}
	for i := 0; i < len(s); i++ {
		if i+5 <= len(s) && s[i:i+5] == "TABLE" {
			out = append(out, table...)
			i += 4
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}
