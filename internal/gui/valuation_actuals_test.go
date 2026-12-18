package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// The valuation file's at_close.<date>.actuals (IF1c) round-trips through
// the valuation document: opened and saved unchanged, the same bytes; an
// actuals file set through the document is the one the close of that date
// reads, and no later close reads it.
func TestValuationActualsKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "valuation.yaml")
	text := "format_version: 1\ncloses: closes\nat_close:\n  2026-01-31:\n    market: market.yaml\n    actuals: actuals/2026-01-31.csv # the period's actuals\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	d := apiGetDoc(t, s, docValuation, path, "")
	at, _ := d.Values["at_close"].(map[string]any)
	entry, _ := at["2026-01-31"].(map[string]any)
	if entry["actuals"] != "actuals/2026-01-31.csv" {
		t.Fatalf("the document's at_close: %#v", d.Values["at_close"])
	}
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if b, _ := os.ReadFile(path); string(b) != text {
		t.Fatalf("open and save changed the file:\n%s", b)
	}
	// A new close's actuals, set through the document.
	entry["actuals"] = "actuals/q1.csv"
	at["2026-04-30"] = map[string]any{"actuals": "actuals/q2.csv"}
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	setup, err := reporting.LoadSetup(path, "v")
	if err != nil {
		t.Fatal(err)
	}
	if got := setup.Actuals("2026-01-31"); got != filepath.Join(dir, "actuals", "q1.csv") {
		t.Errorf("2026-01-31 reads %q", got)
	}
	if got := setup.Actuals("2026-04-30"); got != filepath.Join(dir, "actuals", "q2.csv") {
		t.Errorf("2026-04-30 reads %q", got)
	}
	if got := setup.Actuals("2026-07-31"); got != "" {
		t.Errorf("2026-07-31 reads %q: actuals are never carried", got)
	}
	if !strings.Contains(valuationMeta["at_close"].Help, "actuals") {
		t.Errorf("at_close's help names no actuals file: %q", valuationMeta["at_close"].Help)
	}
}

// A basis switch's save takes the old basis's per-close settings out of
// each at_close entry but keeps the entry's files: its market file and its
// actuals file (IF1c), which are the close's own inputs under any basis.
func TestValuationBasisSwitchKeepsActuals(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "valuation.yaml")
	text := "format_version: 1\nbasis: ebs\ncloses: closes\nat_close:\n  2026-01-31:\n    market: market.yaml\n    actuals: actuals.csv\n    ecr: {entities: {reinsurer_a: 5000}}\n  2026-04-30:\n    actuals: q2.csv\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	setup, err := reporting.LoadSetup(path, "v")
	if err != nil {
		t.Fatal(err)
	}
	if setup.Regime == "" {
		t.Fatal("the setup has no regime: the test needs a basis to switch from")
	}
	t.Chdir(dir) // with no model the built-in plans unpack into ./store
	out, err := (&Server{}).valuationRequest(setup, map[string]any{"bases": []any{"us_stat"}})
	if err != nil {
		t.Fatal(err)
	}
	dropped, _ := out["at_close"].(map[string]any)
	first, _ := dropped["2026-01-31"].(map[string]any)
	if _, ok := first["ecr"]; !ok || len(dropped) != 1 || len(first) != 1 {
		t.Fatalf("the switch's at_close: %#v, want only 2026-01-31's ecr taken out", out["at_close"])
	}
}
