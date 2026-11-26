package gui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
)

// extendsCurvesFixture is the EBS fixture copy with the close of
// 2026-01-31 reading a curves file that extends the fixture's own
// (reporting/market_close.yaml over reporting/market.yaml), giving nothing
// of its own but its date: every curve it reads is inherited. The base's
// risk-free curve is continuously compounded, so a convention lost on a
// save shows. sets: the base also names the nine scenarios' file.
func extendsCurvesFixture(t *testing.T, sets bool) (s *Server, dir, child string, c *ebsCloses) {
	t.Helper()
	s, dir = valuationServer(t, false)
	base := filepath.Join(dir, "reporting", "market.yaml")
	raw, _ := os.ReadFile(base)
	next := strings.Replace(string(raw), "{name: rf, source: synthetic fixture, values:", "{name: rf, source: synthetic fixture, rates: {compounding: continuous}, values:", 1)
	if next == string(raw) {
		t.Fatal("the fixture's risk-free curve moved")
	}
	if sets {
		next += "shock_sets:\n  bma_sba: {file: ../assets/interest_scenarios.yaml}\n"
	}
	if err := os.WriteFile(base, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	child = filepath.Join(dir, "reporting", "market_close.yaml")
	if err := os.WriteFile(child, []byte("# The close's curves: the fixture's.\nformat_version: 1\nextends: market.yaml\nvaluation_date: 2026-01-31\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reporting.SetCloseMarket(filepath.Join(dir, "reporting", "setup.yaml"), "2026-01-31", child); err != nil {
		t.Fatal(err)
	}
	c = newEBSCloses(t, dir)
	c.newClose("2026-01-31", "", "")
	return s, dir, child, c
}

// curvesRead is every curve the engine reads from a curves file, by name:
// its tenors, rates, rate type and compounding and extrapolation.
func curvesRead(t *testing.T, path string) map[string]string {
	t.Helper()
	snap, err := scenarios.LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range snap.Curves {
		ex := "none"
		if c.Extrapolation != nil {
			ex = fmt.Sprintf("%+v", *c.Extrapolation)
		}
		out[c.Name] = fmt.Sprintf("%v %v %+v %s", c.Tenors, c.Values, c.Rates, ex)
	}
	return out
}

// Saving one curve of a close whose curves file extends another leaves
// every other curve, inherited or its own, and every convention reading as
// the engine read it before; only the edited curve changes. A table of the
// risk-free curve's own rates saved for it moves no number of the close;
// a new standard approach discount curve moves only what reads it.
func TestValuationCurveSavedOverExtends(t *testing.T) {
	s, dir, child, c := extendsCurvesFixture(t, false)
	before := curvesRead(t, child)
	if len(before) != 2 || !strings.Contains(before["rf"], "continuous") {
		t.Fatalf("the fixture's curves: %v", before)
	}
	balBefore := c.run("2026-01-31")

	// The risk-free curve, saved from a table of its own rates.
	rf := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	writeCurve(t, rf, "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf}})
	if page["refused"] != nil {
		t.Fatalf("refused: %v", page["refused"])
	}
	if m, _ := valuationSetupOf(t, dir).Market("2026-01-31"); m != child {
		t.Fatalf("the close's curves file moved: %s", m)
	}
	after := curvesRead(t, child)
	// The risk-free curve took its own name (rf is the risk margin curve's
	// too); rf and sa read as they did.
	for _, name := range []string{"rf", "sa"} {
		if after[name] != before[name] {
			t.Fatalf("curve %s moved:\n%s\n%s", name, before[name], after[name])
		}
	}
	if after["risk_free"] != before["rf"] {
		t.Fatalf("the saved risk-free curve, its compounding kept:\n%s\nwant\n%s", after["risk_free"], before["rf"])
	}
	if text, _ := os.ReadFile(child); !bytes.Contains(text, []byte("extends: market.yaml")) || !bytes.HasPrefix(text, []byte("# The close's curves")) {
		t.Fatalf("the close's file no longer extends its base:\n%s", text)
	}
	if bal := c.run("2026-01-31"); bal != balBefore {
		t.Fatalf("the close's numbers moved:\n%s\n--\n%s", balBefore, bal)
	}

	// The standard approach discount curve, a new table: only it changes.
	sa := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "sa_discount.csv")
	writeCurve(t, sa, "1y,0.05", "30y,0.05")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sa_curve": sa}})
	last := curvesRead(t, child)
	for _, name := range []string{"rf", "risk_free"} {
		if last[name] != after[name] {
			t.Fatalf("curve %s moved:\n%s\n%s", name, after[name], last[name])
		}
	}
	if last["sa"] == after["sa"] {
		t.Fatal("the standard approach discount curve did not change")
	}
	bal := c.run("2026-01-31")
	// The standard approach block's best estimate liability moves (and the
	// risk margin, which reads every block's); the scenario-based block's
	// best estimate liability and lapse cost, which read the risk-free
	// curve, do not.
	var moved []string
	was := strings.Split(balBefore, "\n")
	for _, l := range strings.Split(bal, "\n") {
		if !slices.Contains(was, l) {
			f := strings.Split(l, ",")
			moved = append(moved, f[0]+","+f[1])
		}
	}
	if !slices.Contains(moved, "general,bel") || slices.Contains(moved, "deal_7,bel") || slices.Contains(moved, "deal_7,lapc") {
		t.Fatalf("what moved: %v\n%s\n--\n%s", moved, balBefore, bal)
	}
	t.Logf("moved with the standard approach discount curve: %v", moved)
}

// A scenario file the close's curves file inherits through extends reads
// as From a scenario file; saved as built from the risk-free curve, the
// engine reads no scenario file for the set (the extending file says so,
// the base untouched), and back to the file again.
func TestValuationInheritedScenarioFile(t *testing.T) {
	s, dir, child, _ := extendsCurvesFixture(t, true)
	file := filepath.Join(dir, "assets", "interest_scenarios.yaml")
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if v := valuationRowOf(page, "close:scenarios")["value"]; v != "file" {
		t.Fatalf("an inherited scenario file reads %v", v)
	}
	if v := valuationRowOf(page, "close:scenario_file")["value"]; v != file {
		t.Fatalf("the scenario file row: %v", v)
	}
	base := filepath.Join(dir, "reporting", "market.yaml")
	baseText, _ := os.ReadFile(base)
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "built"}})
	if page["refused"] != nil {
		t.Fatalf("refused: %v", page["refused"])
	}
	snap, err := scenarios.LoadSnapshot(child)
	if err != nil {
		t.Fatal(err)
	}
	if set, ok := snap.ShockSet("bma_sba"); ok {
		t.Fatalf("built, the engine still reads a scenario file: %+v", set)
	}
	if v := valuationRowOf(page, "close:scenarios")["value"]; v != nil {
		t.Fatalf("built reads %v", v)
	}
	if raw, _ := os.ReadFile(base); !bytes.Equal(raw, baseText) {
		t.Fatal("the base curves file was written")
	}
	if len(curvesRead(t, child)) != 2 {
		t.Fatal("the inherited curves went")
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"close:scenarios": "file", "close:scenario_file": file}})
	snap, err = scenarios.LoadSnapshot(child)
	if err != nil {
		t.Fatal(err)
	}
	if set, ok := snap.ShockSet("bma_sba"); !ok || set.File != file {
		t.Fatalf("the file again: %+v %v", set, ok)
	}
	if v := valuationRowOf(page, "close:scenarios")["value"]; v != "file" {
		t.Fatalf("from the file reads %v", v)
	}
}
