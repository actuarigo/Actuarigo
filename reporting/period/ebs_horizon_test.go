package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ebsHorizonInformation runs a close of the EBS fixture at a valuation
// horizon of years (the valuation's own, EB2a, not the model file's) and
// returns the close's horizon information lines.
func ebsHorizonInformation(t *testing.T, years string) []string {
	t.Helper()
	model, _, dir := ebsFixture(t)
	valuation := filepath.Join(dir, "reporting/setup.yaml")
	raw := readText(t, valuation)
	if !strings.Contains(raw, "horizon_years: 15\n") {
		t.Fatal("the fixture's valuation horizon has changed")
	}
	write(t, valuation, strings.Replace(raw, "horizon_years: 15\n", "horizon_years: "+years+"\n", 1))
	// This test is about the horizon, on the two holdings the fixture's
	// coupled solve was built around: with the fixture's holding of a blank
	// SBA category held too (it counts as eligible, EF1d), the earned rate
	// of the 75-year solve does not settle. The holding is marked not
	// eligible here.
	ebsHoldingsCategories(t, dir, func(id string) string {
		switch id {
		case "a":
			return "acceptable"
		case "b":
			return "approval"
		}
		return "not_eligible"
	})
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	if len(run.Open) > 0 {
		t.Fatalf("information holds the close: %v", run.Open)
	}
	var rf requirementsFile
	if _, err := yamlx.Load(filepath.Join(p.Dir, RequirementsFile), &rf); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range rf.Information {
		if strings.Contains(l, "still in force at the horizon") {
			out = append(out, l)
		}
	}
	return out
}

// Business still in force at the horizon (EB2b §3, D10): at the fixture's
// 15-year horizon the close says it once for each line with 1% or more of
// its policies in force, in plain words, and nothing for the others; at a
// 75-year horizon nothing is in force and nothing is said (at 60 years the
// fixture's whole life, issued at 35 and 45, still has 1.6% in force, so
// the spec's 60 would say it, as the run log would).
func TestEBSHorizonInformation(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	lines := ebsHorizonInformation(t, "15")
	said := map[string]string{}
	for _, l := range lines {
		name, _, _ := strings.Cut(l, ":")
		if _, twice := said[name]; twice {
			t.Fatalf("%s said twice: %v", name, lines)
		}
		said[name] = l
	}
	// At 15 years every fixture line keeps 1% or more in force.
	for _, name := range []string{"wl", "term", "fda", "spia"} {
		l, ok := said[name]
		if !ok {
			t.Fatalf("no horizon line for %s: %v", name, lines)
		}
		if !strings.Contains(l, "of policies are still in force at the horizon, 31 Jan 2041") || !strings.HasSuffix(l, "What they would be paid after that date is not in this valuation.") {
			t.Errorf("%s: %q", name, l)
		}
	}
	if !strings.Contains(said["fda"], "31 Jan 2041, with an account value of ") || strings.Contains(said["wl"], " value of ") {
		t.Errorf("fda: %q", said["fda"])
	}
	t.Logf("15 years: %v", lines)
	if none := ebsHorizonInformation(t, "75"); len(none) != 0 {
		t.Fatalf("75 years: %v", none)
	}
}

// withoutHorizon are the information lines but those on business still in
// force at the horizon (EB2b §3), which every close on a long-lived line
// says: for a test about other lines.
func withoutHorizon(lines []string) []string {
	var out []string
	for _, l := range lines {
		if !strings.Contains(l, "of policies are still in force at the horizon") {
			out = append(out, l)
		}
	}
	return out
}
