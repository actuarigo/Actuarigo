package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A new product started blank is written as it stands: saving the default
// liability document for any product type as a draft writes the file
// (saved) and loads (ok): nothing is required (UI02_2a); without draft,
// nothing is written (unless it loads). Its
// mortality table is never among them: blank is no deaths (SPEC_E1b).
func TestBlankProductSaves(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	for _, p := range projection.ProductTypes {
		path := filepath.Join(td, "liability_assumptions_"+p+".yaml")
		d := apiGetDoc(t, s, docLiability, path, p)
		req := reqFrom(withPath(d, path), p)
		req.Draft = true // the new-product flow's save
		r := apiSaveDoc(t, s, req)
		// Nothing is required (UI02_2a): every blank product loads.
		complete := true
		if r["saved"] != true || r["ok"] != complete {
			t.Errorf("%s: saved %v, ok %v, want saved and ok %v: %v", p, r["saved"], r["ok"], complete, r["errors"])
			continue
		}
		// A file that loads saves without draft too.
		other := filepath.Join(td, "not_draft_"+p+".yaml")
		if r := apiSaveDoc(t, s, reqFrom(withPath(d, other), p)); complete {
			if r["saved"] != true {
				t.Errorf("%s: not a draft: saved %v, want saved", p, r["saved"])
			}
		} else if r["saved"] != false {
			t.Errorf("%s: not a draft: saved %v, want refused", p, r["saved"])
		} else if _, err := os.Stat(other); err == nil {
			t.Errorf("%s: not a draft: the file was written", p)
		}
		errs := fmt.Sprint(r["errors"])
		if strings.Contains(errs, "mortality.table") {
			t.Errorf("%s: the errors name mortality.table: %s", p, errs)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: no file written: %v", p, err)
		}
		// The written file reopens, with the same errors.
		again := apiGetDoc(t, s, docLiability, path, p)
		if len(again.Errors) == 0 && !complete {
			t.Errorf("%s: the reopened file has no errors", p)
		}
		// Saving it again (a patch) keeps it saved.
		if r := apiSaveDoc(t, s, reqFrom(withPath(again, path), p)); r["saved"] != true {
			t.Errorf("%s: a second save: %v", p, r["errors"])
		}
	}
}

// A malformed value still fails the save.
func TestMalformedNumberNotSaved(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "liability_assumptions_term.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	req := reqFrom(withPath(d, path), projection.ProductTerm)
	req.Values["discount_rate"] = "abc"
	if r := apiSaveDoc(t, s, req); r["saved"] != false {
		t.Errorf("a non-number discount rate was saved: %v", r)
	}
}

func withPath(d docResp, path string) docResp {
	d.Path = path
	return d
}

// The GUI's product list names every engine product type exactly once.
func TestProductListMatchesEngine(t *testing.T) {
	seen := map[string]int{}
	for _, p := range products {
		seen[p.ID]++
		if p.Label == "" || p.Group == "" || p.Description == "" {
			t.Errorf("%s: label, group and description are all required", p.ID)
		}
	}
	for _, id := range projection.ProductTypes {
		if seen[id] != 1 {
			t.Errorf("product type %q appears %d times in the GUI's product list (products in assumptions.go), want once", id, seen[id])
		}
		delete(seen, id)
	}
	for id := range seen {
		t.Errorf("the GUI's product list has %q, which is not an engine product type", id)
	}
}

// A new product has no mortality table: a blank file with no product
// (drawn by the fallback layout) saves and loads with nothing entered, as
// no deaths (SPEC_E1b). A product with a layout of its own leaves its
// experience assumptions out too (the mortality table, the lapse rates, a
// UL's share of the planned premium paid), and saving reports none of
// them still needed; its contractual terms still are.
func TestBlankProductNoMortality(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config", "liability_assumptions_t.yaml")
	s := &Server{}
	d := apiGetDoc(t, s, docLiability, path, "")
	if got := fmt.Sprint(d.Values["mortality.table"]); strings.Contains(got, ".csv") {
		t.Fatalf("mortality.table = %s, want blank", got)
	}
	r := apiSaveDoc(t, s, reqFrom(withPath(d, path), ""))
	if r["saved"] != true || r["ok"] != true {
		t.Fatalf("saved %v, ok %v: %v", r["saved"], r["ok"], r["errors"])
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "table:") {
		t.Fatalf("the file names a mortality table:\n%s", raw)
	}
	ul := filepath.Join(root, "config", "liability_assumptions_ul.yaml")
	d = apiGetDoc(t, s, docLiability, ul, projection.ProductUL)
	experience := []string{"mortality.table", "lapse.rates_by_policy_year", "universal_life.premium_persistency_by_policy_year"}
	for _, k := range experience {
		if v := d.Values[k]; v != nil {
			t.Errorf("UL: %s = %v, want blank", k, v)
		}
	}
	req := reqFrom(withPath(d, ul), projection.ProductUL)
	req.Draft = true
	r = apiSaveDoc(t, s, req)
	errs := fmt.Sprint(r["errors"])
	// Nothing is listed: a blank COI or surrender charge table is none
	// (UI02_2a).
	if r["saved"] != true || r["ok"] != true || errs != "[]" {
		t.Fatalf("UL: saved %v, ok %v: %v", r["saved"], r["ok"], r["errors"])
	}
	for _, k := range experience {
		if strings.Contains(errs, k) {
			t.Errorf("UL: the save reports %s: %v", k, errs)
		}
	}
	again := apiGetDoc(t, s, docLiability, ul, projection.ProductUL)
	for _, k := range experience {
		if v := again.Values[k]; v != nil {
			t.Errorf("UL: reopened, %s = %v, want blank", k, v)
		}
	}
}
