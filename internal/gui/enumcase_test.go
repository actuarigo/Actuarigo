package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The loaders read enums trimmed and in any case, so form: Coinsurance
// loads. The page opens such a file with the option selected (the canonical
// value), and a save with no edit leaves the text as written.
func TestEnumCaseRoundTrip(t *testing.T) {
	td := copyTree(t)
	s := &Server{}

	// A treaty's form, inside a list item.
	p := filepath.Join(td, "reinsurance_loans.yaml")
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "form: coinsurance") {
		t.Fatal("test setup: no coinsurance treaty")
	}
	os.WriteFile(p, []byte(strings.Replace(string(raw), "form: coinsurance", "form: Coinsurance", 1)), 0o644)
	if _, err := reinsurance.Load(p); err != nil {
		t.Fatalf("form: Coinsurance does not load: %v", err)
	}
	before, _ := os.ReadFile(p)
	d := apiGetDoc(t, s, docReinsurance, p, "")
	items, _ := d.Values["treaties"].([]any)
	if len(items) == 0 || items[0].(map[string]any)["form"] != "coinsurance" {
		t.Errorf("treaties opens as %v, want the first form coinsurance", d.Values["treaties"])
	}
	if out := apiSaveDoc(t, s, reqFrom(d, "")); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Errorf("a save with no edit changed %q", changedLines(before, after))
	}

	// A liability choice, at the top level.
	p = filepath.Join(td, "liability_assumptions_wl.yaml")
	raw, _ = os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("\neti_amount: \" Face \"\n")...), 0o644)
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatalf("eti_amount: Face does not load: %v", err)
	}
	if b.ETIAmount != assumptions.ETIFace {
		t.Errorf("eti_amount = %q, want face", b.ETIAmount)
	}
	before, _ = os.ReadFile(p)
	d = apiGetDoc(t, s, docLiability, p, projection.ProductWholeLife)
	if d.Values["eti_amount"] != "face" {
		t.Errorf("eti_amount opens as %v, want face", d.Values["eti_amount"])
	}
	if out := apiSaveDoc(t, s, reqFrom(d, projection.ProductWholeLife)); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Errorf("a save with no edit changed %q", changedLines(before, after))
	}
}
