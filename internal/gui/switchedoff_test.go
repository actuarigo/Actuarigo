package gui

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A feature switched off over a base is its block set to ~
// (switchedoff.go): its keys read as none; a save that leaves them at none
// keeps the ~, Base removes it, and a value typed removes it first.
func TestSwitchedOffBlock(t *testing.T) {
	td := copyTree(t)
	os.WriteFile(filepath.Join(td, "endow_ia.yaml"), []byte("format_version: 2\n\nextends: endowment_par.yaml\ndividends:\n  interest_adjustment: {dividend_rate: 0.05, scale_rate: 0.04}\n"), 0o644)
	p := filepath.Join(td, "sens", "endow_off.yaml")
	const off = "format_version: 2\n\nextends: ../endow_ia.yaml\ndividends:\n  interest_adjustment: ~\n"
	s := sensServer(t, td, p)
	ia := func(k string) bool { return strings.HasPrefix(k, "dividends.interest_adjustment.") }

	// Opened and saved with nothing changed: the same bytes. Saved with
	// its keys blanked (as the page sends a key it opens at none): the ~ kept.
	os.WriteFile(p, []byte(off), 0o644)
	d := apiGetDoc(t, s, docLiability, p, "endowment")
	req := reqFrom(d, "endowment")
	req.Blanked = slices.DeleteFunc(slices.Clone(req.Overrides), func(k string) bool { return !ia(k) })
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if raw, _ := os.ReadFile(p); string(raw) != off {
		t.Errorf("an unchanged save wrote:\n%s", raw)
	}

	// Base: the keys left out; the ~ goes.
	req.Overrides, req.Blanked = []string{}, nil
	for k := range req.Values {
		if ia(k) {
			req.Values[k] = d.BaseValues[k]
		}
	}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "dividends") {
		t.Errorf("Base left the block:\n%s", raw)
	}

	// On with one rate typed: the ~ goes, the rate is written alone (the
	// others equal the base's).
	os.WriteFile(p, []byte(off), 0o644)
	d = apiGetDoc(t, s, docLiability, p, "endowment")
	req = reqFrom(d, "endowment")
	for k := range req.Values {
		if ia(k) {
			req.Values[k] = d.BaseValues[k]
		}
	}
	req.Values["dividends.interest_adjustment.scale_rate"] = []any{map[string]any{"when": map[string]any{}, "value": 0.03}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	own := ownOf(t, p)
	got, _ := json.Marshal(own["dividends"])
	if string(got) != `{"interest_adjustment":{"scale_rate":0.03}}` {
		raw, _ := os.ReadFile(p)
		t.Errorf("one rate typed:\n%s", raw)
	}
}

// An every-product file's block set to ~ reads as none: the feature off
// (walk finding 139), every key still the file's own.
func TestSwitchedOffEveryProduct(t *testing.T) {
	td := copyTree(t)
	all := filepath.Join(td, "sens", "all_plt_off.yaml")
	os.WriteFile(all, []byte("format_version: 2\n\npost_level_term: ~\ncash_values: ~\n"), 0o644)
	s := &Server{}
	rec := httptest.NewRecorder()
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?all_lines=1&path="+url.QueryEscape(all), nil))
	var d docResp
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	n := 0
	for _, k := range d.Overrides {
		if strings.HasPrefix(k, "post_level_term.") || k == "cash_values" {
			n++
			if d.Values[k] != nil {
				t.Errorf("%s reads %v, want none", k, d.Values[k])
			}
		}
	}
	if n < 2 {
		t.Errorf("the switched-off keys are not the file's own: %v", d.Overrides)
	}
}

// Switching a feature off in a file over a base (walk finding 38; owner,
// 2026-12-11): where the base does not set the block, its settings leave
// the file and no ~ is written; where the base does, the file states it
// off (block: ~) and the base is untouched. The same whichever writer
// saves it: the patch of the file on disk, the file written whole
// (Rewrite), or a new file that extends the base.
func TestSwitchedOffOnlyWhereInherited(t *testing.T) {
	td := copyTree(t)
	ia := func(k string) bool { return strings.HasPrefix(k, "dividends.interest_adjustment.") }
	s := &Server{}
	// off opens p, switches the adjustment off and saves it by mode:
	// "patch", "rewrite", or "new" (to a new file beside p, which is
	// returned with its text).
	off := func(p, mode string) (string, string) {
		t.Helper()
		d := apiGetDoc(t, s, docLiability, p, "endowment")
		req := reqFrom(d, "endowment")
		for k := range req.Values {
			if ia(k) {
				req.Values[k] = nil
				if !slices.Contains(req.Overrides, k) {
					req.Overrides = append(req.Overrides, k)
				}
			}
		}
		switch mode {
		case "rewrite":
			req.Rewrite = true
		case "new":
			p = strings.TrimSuffix(p, ".yaml") + "_new.yaml"
			os.Remove(p)
			req.Path, req.New = p, true
		}
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("%s (%s): not saved: %v", p, mode, out["errors"])
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return p, string(raw)
	}
	divs := func(p string) (any, bool) {
		t.Helper()
		v, ok := ownOf(t, p)["dividends"]
		return v, ok
	}

	// The file's own adjustment, over a base with none: removed whole,
	// keys an earlier save wrote at none (base: {table: ~}) with it.
	const head = "format_version: 2\n\nextends: endowment_par.yaml\n"
	own := filepath.Join(td, "endow_own_ia.yaml")
	for _, mode := range []string{"patch", "rewrite", "new"} {
		for _, ia := range []string{
			"    dividend_rate: 0.05\n    scale_rate: 0.04\n",
			"    dividend_rate: 0.05\n    scale_rate: 0.04\n    base:\n      kind: cash_value\n      table: ~\n      net_premium:\n        table: ~\n",
		} {
			os.WriteFile(own, []byte(head+"dividends:\n  interest_adjustment:\n"+ia), 0o644)
			p, got := off(own, mode)
			if mode == "patch" && got != head {
				t.Errorf("patch: off over a base with no adjustment wrote:\n%s\nwant:\n%s", got, head)
			}
			if v, ok := divs(p); ok {
				t.Errorf("%s: off over a base with no adjustment left dividends %v:\n%s", mode, v, got)
			}
			if !strings.Contains(got, "extends: endowment_par.yaml") {
				t.Errorf("%s: no longer extends the base:\n%s", mode, got)
			}
		}
	}

	// Inherited from the base: stated off, the base unchanged.
	base := filepath.Join(td, "endow_ia.yaml")
	baseText := head + "dividends:\n  interest_adjustment: {dividend_rate: 0.05, scale_rate: 0.04}\n"
	os.WriteFile(base, []byte(baseText), 0o644)
	child := filepath.Join(td, "endow_child.yaml")
	const stub = "format_version: 2\n\nextends: endow_ia.yaml\n"
	for _, mode := range []string{"patch", "rewrite", "new"} {
		os.WriteFile(child, []byte(stub), 0o644)
		p, got := off(child, mode)
		if want := stub + "dividends:\n  interest_adjustment: ~\n"; mode == "patch" && got != want {
			t.Errorf("patch: off over a base with the adjustment wrote:\n%s\nwant:\n%s", got, want)
		}
		if v, _ := divs(p); fmt.Sprint(v) != "map[interest_adjustment:<nil>]" {
			t.Errorf("%s: off over a base with the adjustment: dividends %v, want interest_adjustment: ~:\n%s", mode, v, got)
		}
		if raw, _ := os.ReadFile(base); string(raw) != baseText {
			t.Errorf("%s: the base was written:\n%s", mode, raw)
		}
	}
}

// On again over an inherited block switched off (walk finding 38; owner,
// 2026-12-11, decision 4): the run takes what the page shows. Keys the
// page leaves out (hidden by a choice: the reserve tables under a cash
// value base) that the base sets are written removed (key: ~), so none of
// the base's block comes back; a value the page gives (a rate with no
// floor) replaces the base's whole. The patch and the whole rewrite agree.
func TestSwitchedOnAgainOverBase(t *testing.T) {
	td := copyTree(t)
	base := filepath.Join(td, "endow_ia_res.yaml")
	baseText := "format_version: 2\n\nextends: endowment_par.yaml\ndividends:\n  interest_adjustment:\n" +
		"    dividend_rate: {rate: 0.055, floor: 0.02}\n    scale_rate: 0.035\n" +
		"    base: {kind: reserve_table, table: par/div_reserve_wl.csv, net_premium: {table: par/div_np_wl.csv}}\n    pua_base: pua_cash_value\n"
	os.WriteFile(base, []byte(baseText), 0o644)
	child := filepath.Join(td, "endow_res_child.yaml")
	const stub = "format_version: 2\n\nextends: endow_ia_res.yaml\n"
	s := &Server{}
	// What the page sends on again with nothing typed: the fields'
	// defaults, the tables hidden under a cash value base (nil).
	page := map[string]any{
		"dividends.interest_adjustment.dividend_rate":          []any{map[string]any{"when": map[string]any{}, "value": 0.05}},
		"dividends.interest_adjustment.scale_rate":             []any{map[string]any{"when": map[string]any{}, "value": 0.05}},
		"dividends.interest_adjustment.base.kind":              "cash_value",
		"dividends.interest_adjustment.base.table":             nil,
		"dividends.interest_adjustment.base.net_premium.table": nil,
		"dividends.interest_adjustment.pua_base":               "none",
	}
	for _, rewrite := range []bool{false, true} {
		os.WriteFile(child, []byte(stub+"dividends:\n  interest_adjustment: ~\n"), 0o644)
		d := apiGetDoc(t, s, docLiability, child, "endowment")
		req := reqFrom(d, "endowment")
		for k, v := range page {
			req.Values[k] = v
			if !slices.Contains(req.Overrides, k) {
				req.Overrides = append(req.Overrides, k)
			}
		}
		req.Rewrite = rewrite
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("rewrite %v: not saved: %v", rewrite, out["errors"])
		}
		raw, _ := os.ReadFile(child)
		b, err := assumptions.LoadBasis(child)
		if err != nil {
			t.Errorf("rewrite %v: the saved file does not load: %v\n%s", rewrite, err, raw)
			continue
		}
		ia := b.Dividends.InterestAdjustment
		if ia == nil || ia.BaseKind != "cash_value" || ia.Reserve != nil || ia.NetPremium != nil || ia.PUABase != "none" {
			t.Errorf("rewrite %v: the run's adjustment %+v, want the page's (cash value, no tables, PUA none):\n%s", rewrite, ia, raw)
		} else if r := ia.DividendRate.Values()[0]; r.Floor != nil || r.Source.Rate != 0.05 {
			t.Errorf("rewrite %v: the dividend rate %+v, want 0.05 with no floor:\n%s", rewrite, r, raw)
		}
		if now, _ := os.ReadFile(base); string(now) != baseText {
			t.Errorf("rewrite %v: the base was written", rewrite)
		}
	}
}
