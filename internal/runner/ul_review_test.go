package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// runULBasis runs the UL test fixtures on the fixture basis with edit
// applied, every policy in detail, and returns the output directory.
func runULBasis(t *testing.T, edit func(string) string) string {
	t.Helper()
	p := writeULProjection(t, false)
	basis := filepath.Join(filepath.Dir(p), "basis.yaml")
	src, err := os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(basis, []byte(edit(string(src))), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// columnOf is a column of a CSV file read with readCSV, by name: nil when the
// file has none.
func columnOf(rows [][]string, name string) []float64 {
	i := slices.Index(rows[0], name)
	if i < 0 {
		return nil
	}
	var out []float64
	for _, r := range rows[1:] {
		x, _ := strconv.ParseFloat(r[i], 64)
		out = append(out, x)
	}
	return out
}

// SPEC_3a item 4: UL_A_M45_LOWPREM, whose account value runs out, pays two
// more months of death benefits (each the face less the arrears) under a
// 2-month grace period before it lapses. No cell whose account value does
// not run out moves, and the six others that run out (four late, at 83 to
// 93; UL_A_F86_STOP in month 155, since its annual premium due 2026-01-15
// was paid before the start, SPEC_28; UL_A_M35_NEW at once, issued on the
// valuation date with no account value and so in force with none, SPEC_42)
// move only from the month they do.
// The keys at their defaults are today's outputs, and only a line with a
// grace period has the grace columns.
func TestULGracePeriodFixture(t *testing.T) {
	base := runULBasis(t, func(s string) string { return s })
	explicit := runULBasis(t, func(s string) string {
		return strings.Replace(s, "  corridor: gpt\n", "  corridor: gpt\n  lapse_trigger: account_value\n  grace_period_months: 0\n", 1)
	})
	grace := runULBasis(t, func(s string) string {
		return strings.Replace(s, "  corridor: gpt\n", "  corridor: gpt\n  grace_period_months: 2\n", 1)
	})
	read := func(dir, name string) [][]string { return readCSV(t, filepath.Join(dir, "ul", name)) }
	ids := []string{}
	for _, r := range readCSV(t, "../../testdata/modelpoints_ul.csv")[1:] {
		ids = append(ids, r[0])
	}
	for _, name := range append([]string{"aggregate_cashflows.csv", "policy_summary.csv"}, func() (out []string) {
		for _, id := range ids {
			out = append(out, id+"_cashflows.csv")
		}
		return
	}()...) {
		a, b := read(base, name), read(explicit, name)
		if !slices.EqualFunc(a, b, slices.Equal) {
			t.Errorf("%s: lapse_trigger account_value and grace_period_months 0 differ from the keys left out", name)
		}
	}
	if columnOf(read(base, "aggregate_cashflows.csv"), "grace_in_force") != nil {
		t.Error("a line without a grace period has grace columns")
	}

	const id = "UL_A_M45_LOWPREM"
	was, now := read(base, id+"_cashflows.csv"), read(grace, id+"_cashflows.csv")
	inforce, deaths, db := columnOf(was, "inforce_bom"), columnOf(now, "deaths"), columnOf(now, "death_benefits")
	d := slices.Index(inforce, 0) - 1 // the month of default: the last in force today
	if d < 0 {
		t.Fatalf("%s never lapses on the fixture basis", id)
	}
	if got := columnOf(now, "inforce_bom"); got[d+2] == 0 || got[d+3] != 0 {
		t.Fatalf("with grace, in force from month %d: %v, want in force to month %d", d+1, got[d:d+4], d+3)
	}
	inGrace, arrears := columnOf(now, "grace_in_force"), columnOf(now, "grace_arrears")
	if inGrace == nil || columnOf(read(grace, "aggregate_cashflows.csv"), "grace_arrears") == nil {
		t.Fatal("no grace columns on a line with a grace period")
	}
	for m := d; m <= d+1; m++ {
		per := arrears[m] / inGrace[m]
		if want := deaths[m] * (300000 - per); per <= 0 || !near(db[m], want, 1e-7) { // arrears from 10-decimal columns
			t.Errorf("month %d: death benefits %v, want deaths × (face − arrears %v) = %v", m+1, db[m], per, want)
		}
	}
	if db[d+2] <= 0 || db[d+2] >= deaths[d+2]*300000 {
		t.Errorf("month %d: death benefits %v, want the face less the arrears", d+3, db[d+2])
	}
	// Every other cell is unchanged up to the month its account value runs
	// out on the fixture basis (all months for one that never does).
	moved := 0
	for _, other := range ids {
		if other == id {
			continue
		}
		// Without the items' columns, last: b's grace columns follow a's.
		a, b := withoutItemRows(read(base, other+"_cashflows.csv")), withoutItemRows(read(grace, other+"_cashflows.csv"))
		in, av, exp, dead := columnOf(a, "inforce_bom"), columnOf(a, "account_value_eom"), columnOf(a, "expiries"), columnOf(a, "deaths")
		out := len(in) // the month the account value runs out, as a row of the file
		for m := range in {
			// (Not the month the mortality table ends: every life dies then.)
			if in[m] > 0 && av[m] == 0 && exp[m] == 0 && dead[m] < in[m] {
				out = m + 1
				break
			}
		}
		if out < len(in) {
			moved++
		}
		for i := 0; i < out; i++ {
			if !slices.Equal(a[i], b[i][:len(a[i])]) || slices.ContainsFunc(b[i][len(a[i]):], func(x string) bool { return i > 0 && x != "0.0000000000" }) {
				t.Errorf("%s moved with a grace period in month %d, before its account value runs out (month %d)", other, i, out)
				break
			}
		}
	}
	if moved != 6 {
		t.Errorf("%d other cells run out of account value on the fixture basis, want the 6 the test describes", moved)
	}
}
