package gui

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A product's file is always saved (SPEC_E2c): an edit that keeps a file
// that loaded from loading is written, and the answer is {saved: true,
// ok: false} with the loader's error, checked on the product. A Save as (a
// new file) that does not load still writes nothing.
func TestSaveRefusesWhatDoesNotLoad(t *testing.T) {
	td := copyTree(t)
	s := &Server{prefs: prefs{RunFile: filepath.Join(td, "stress", "run.yaml")}}
	path := filepath.Join(td, "stress", "wl_a.yaml")
	before, _ := os.ReadFile(path)
	d := apiGetDoc(t, s, docLiability, path, "whole_life")

	// The collateral's rate, which whole life refuses.
	broken := reqFrom(d, "whole_life")
	broken.Values = map[string]any{}
	for k, v := range d.Values {
		broken.Values[k] = v
	}
	broken.Values["policy_loans.credited_rate_on_collateral"] = flatRule(0.04)
	for _, rewrite := range []bool{false, true} {
		os.WriteFile(path, before, 0o644)
		broken.Rewrite = rewrite
		out := apiSaveDoc(t, s, broken)
		if out["saved"] != true || out["ok"] != false || !messageNames(out, "policy_loans.credited_rate_on_collateral") {
			t.Errorf("rewrite %v: saved %v, ok %v: %v, want saved with the product's error", rewrite, out["saved"], out["ok"], out["errors"])
		}
		if after, _ := os.ReadFile(path); !strings.Contains(string(after), "credited_rate_on_collateral") {
			t.Errorf("rewrite %v: the edit was not written:\n%s", rewrite, after)
		}
	}
	os.WriteFile(path, before, 0o644)

	// Save as: a new file, written whole (for its product: the
	// collateral's rate is left out), with a discount rate the loader
	// refuses.
	copyPath := filepath.Join(td, "stress", "wl_a_copy.yaml")
	broken.Path, broken.Rewrite = copyPath, true
	broken.Values["discount_rate"] = -2.0
	if out := apiSaveDoc(t, s, broken); out["saved"] != false || !messageNames(out, "discount_rate") {
		t.Errorf("Save as: saved %v: %v, want refused with the loader's error", out["saved"], out["errors"])
	}
	if _, err := os.Stat(copyPath); err == nil {
		t.Error("Save as: a copy that does not load was written")
	}
	good := reqFrom(d, "whole_life")
	good.Path, good.Rewrite = copyPath, true
	if out := apiSaveDoc(t, s, good); out["saved"] != true || out["ok"] != true {
		t.Errorf("Save as with no edit: saved %v, ok %v: %v", out["saved"], out["ok"], out["errors"])
	}
}

// An asset class's assumptions file keeps the refusal: an edit that keeps
// it from loading leaves the file as it was.
func TestSavePortfolioRefusesWhatDoesNotLoad(t *testing.T) {
	s, dir := almModel(t)
	path := filepath.Join(dir, "assets", "bonds_assumptions.yaml")
	before, _ := os.ReadFile(path)
	d, err := s.loadDoc(docAssetClass, path, "")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{}
	for k, v := range d.Values {
		values[k] = v
	}
	values["investment_expense"] = -5.0
	out := apiSaveDoc(t, s, docReq{Kind: docAssetClass, Path: path, Values: values})
	if out["saved"] != false || out["ok"] != false || !messageNames(out, "investment_expense") {
		t.Errorf("saved %v, ok %v: %v %v, want refused with the loader's error", out["saved"], out["ok"], out["errors"], out["messages"])
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("a refused save changed the file")
	}
}

// messageNames reports whether a save's answer has a message naming the
// input key (its refs, EM_1: the text says the input's label).
func messageNames(out map[string]any, key string) bool {
	b, _ := json.Marshal(out["messages"])
	var ms []message
	json.Unmarshal(b, &ms)
	for _, m := range ms {
		for _, r := range m.Refs {
			if r.Key == key {
				return true
			}
		}
	}
	return false
}
