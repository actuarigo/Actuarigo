package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// valuationIndexDir is the index scenarios fixture: an indexed annuity, an
// annuity crediting from returns by policy year only and an indexed
// universal life, one policy each; the model's own file names
// model_index.yaml.
var valuationIndexDir, _ = filepath.Abs("../../testdata/reporting/index_scenarios")

// credits is a line's account value at each month end and its interest
// credited, on scenario 1.
func credits(t *testing.T, m *Model, line string) [2][]float64 {
	t.Helper()
	v, err := m.ProjectLine(context.Background(), LineRun{Line: line, Scenario: 1})
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	tot := v.Total()
	if tot.AV == nil {
		t.Fatalf("%s: no account value", line)
	}
	return [2][]float64{slices.Clone(tot.AccountValue), slices.Clone(tot.AV.InterestCredited)}
}

// projectionOn is a projection of the fixture's lines (their reserves
// left at their default: a projection on a US statutory basis needs inputs
// the fixture does not give, and the credits do not read the reserve)
// naming index (a file of the fixture) as its index scenarios, loaded as a
// projection: no valuation.
func projectionOn(t *testing.T, index string) *Model {
	t.Helper()
	at := func(rel string) string { return filepath.Join(valuationIndexDir, rel) }
	body := fixtureDates + "time_step: monthly\ncash_flow_timing: 0.5\n" +
		"scenarios: {interest: " + at("../../interest_scenarios.yaml") + ", index: " + at(index) + ", run: 1}\nlines_of_business:\n"
	for _, l := range [][4]string{{"fia", "fia", "fia.csv", "fia.yaml"}, {"fia_static", "fia", "fia_static.csv", "fia_static.yaml"}, {"iul", "iul", "iul.csv", "iul.yaml"}} {
		body += "  - {name: " + l[0] + ", product: " + l[1] + ", inforce: " + at(l[2]) + ", inforce_layout: " + at("../../inforce/actuarigo_"+l[1]+".yaml") +
			", assumptions: " + at(l[3]) + "}\n"
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadModel(Options{Projection: p, Nonforfeiture: "none", Financials: "none", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fixtureDates are the fixture's dates, which a file extending it gives
// itself (projection.DateKeys).
const fixtureDates = "valuation_date: 2026-01-31\nhorizon_years: 15\n"

// valuationOn is the fixture's model loaded as a valuation of basis
// (its flags as a close of that basis sets them) naming index ("" none),
// through a file as a close's model is (extending the model's, with its
// dates).
func valuationOn(t *testing.T, basis, index string) *Model {
	t.Helper()
	p := filepath.Join(t.TempDir(), "close.yaml")
	if err := os.WriteFile(p, []byte("extends: "+filepath.Join(valuationIndexDir, "projection.yaml")+"\n"+fixtureDates), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: p, Nonforfeiture: "none", Financials: "none", Workers: 1,
		Valuation: true, ReportingProjectionKeys: true, StatutoryValuation: basis == "us_stat", CommissionYear1: basis == "ifrs17"}
	if index != "" {
		o.ValuationIndex = &ValuationIndex{File: filepath.Join(valuationIndexDir, index)}
	}
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestValuationIndexCredits: a valuation's indexed products credit from
// the index scenario set it names, never the model's own (owner,
// 2026-12-13), on each basis's load:
//   - named: as a projection run on that set (index_up), the model's file
//     naming another (model_index);
//   - blank: a flat index, as a projection run on a set of constant
//     levels (index_flat);
//   - named without an index a strategy names (index_sp_only, no NDX):
//     that strategy flat, as a projection run on SP500 rising and NDX
//     constant (index_sp_up_ndx_flat).
//
// A strategy crediting from returns by policy year (fia_static) credits
// as the projection on the model's own file does.
func TestValuationIndexCredits(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model := projectionOn(t, "model_index.yaml")
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		t.Run(basis, func(t *testing.T) {
			for _, c := range []struct{ chosen, as string }{
				{"index_up.yaml", "index_up.yaml"},
				{"", "index_flat.yaml"},
				{"index_sp_only.yaml", "index_sp_up_ndx_flat.yaml"},
			} {
				v, p := valuationOn(t, basis, c.chosen), projectionOn(t, c.as)
				for _, line := range []string{"fia", "iul"} {
					got, want := credits(t, v, line), credits(t, p, line)
					if !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
						t.Errorf("%s naming %q: credits as it should on %s? account value %v, want %v", line, c.chosen, c.as, got[0][:13], want[0][:13])
					}
					if mine := credits(t, model, line); slices.Equal(got[1], mine[1]) {
						t.Errorf("%s naming %q credits as the model's own index file", line, c.chosen)
					}
				}
				if got, want := credits(t, v, "fia_static"), credits(t, model, "fia_static"); !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
					t.Errorf("fia_static (returns by policy year) naming %q moved", c.chosen)
				}
			}
		})
	}
}
