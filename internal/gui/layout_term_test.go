package gui

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Term has its own layout, and the post-level term period is a sub-page
// of Product features under its master switch.
func TestTermPostLevelSwitch(t *testing.T) {
	if layoutFor(projection.ProductTerm) != &termLayout {
		t.Fatal("term is drawn by the fallback")
	}
	found := false
	termLayout.walk(func(it layoutItem, _ string) {
		if it.Kind == itemFeature && it.Feature == "post_level_term" && it.Master {
			found = true
		}
	})
	features := termLayout.Sections[2]
	plt := slices.IndexFunc(features.Blocks, func(b layoutBlock) bool { return b.Sub == "post_level_term" && b.Switch == "post_level_term" })
	if !found || plt < 0 || termLayout.sectionOf("post_level_term.art_premium_per_1000") != "Product features" {
		t.Error("the post-level term period is not a switch under Product features")
	}
}

// A new term product starts with its mortality table and lapse rates blank,
// never listed as still needed (blank is none, SPEC_E1b); a lapse takes the cash value, written as
// both elections 0 (the loader requires them).
func TestBlankTermRequired(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "term.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	req := reqFrom(withPath(d, path), projection.ProductTerm)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	doc := parsedDoc(readFile(t, path))
	for _, k := range []string{"mortality.table", "lapse.rates_by_policy_year", "post_level_term"} {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new term writes %s: %v", k, v)
		}
	}
	if v, ok := lookup(doc, "eti_election"); !ok || fmt.Sprint(v) != "0" {
		t.Errorf("eti_election = %v (%v), want 0", v, ok)
	}
	if v, ok := lookup(doc, "rpu_election"); ok {
		t.Errorf("a new term writes rpu_election: %v (reduced paid-up is not supported)", v)
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	if len(again.Errors) != 0 {
		t.Errorf("listed %v, want none: a blank mortality table and lapse rates are none", again.Errors)
	}
}

// Term's file keeps the elections it is saved with.
func TestTermOnStopping(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "term.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	req := reqFrom(withPath(d, path), projection.ProductTerm)
	req.Draft = true
	req.Values["rpu_election"] = flatRule(1.0)
	apiSaveDoc(t, s, req)
	if v, ok := lookup(parsedDoc(readFile(t, path)), "rpu_election"); !ok || fmt.Sprint(v) != "1" {
		t.Errorf("reduced paid-up: rpu_election = %v (%v), want 1", v, ok)
	}
}

func flatRule(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// The guaranteed renewable term scale (Model 830's, DC2b item 1) is drawn
// on the post-level term sub-page beside the current scale, not listed
// under Also set in the file; left blank it writes nothing: a fixture with
// post-level term and no guaranteed scale is the same bytes opened and
// saved, and so is a new file saved with only the current scale. Typed,
// it is saved and read back.
func TestTermGuaranteedScale(t *testing.T) {
	const scale, fee = "post_level_term.guaranteed_art_premium_per_1000", "post_level_term.guaranteed_art_policy_fee_annual"
	var on []string
	termLayout.walk(func(it layoutItem, _ string) {
		if it.Key == "post_level_term.art_policy_fee_annual" || it.Key == scale || it.Key == fee {
			on = append(on, it.Key)
		}
	})
	if !slices.Equal(on, []string{"post_level_term.art_policy_fee_annual", scale, fee}) {
		t.Errorf("post-level term's premium rows %v, want the guaranteed scale and fee after the current fee", on)
	}
	for _, n := range termLayout.NotOnPage {
		if n.Key == scale || n.Key == fee {
			t.Errorf("%s listed under Also set in the file: %s", n.Key, n.Reason)
		}
	}

	s := &Server{}
	td := copyTree(t)
	for _, f := range []string{"liability_assumptions_term_plt.yaml", "liability_assumptions_term.yaml"} {
		path := filepath.Join(td, f)
		before := readFile(t, path)
		d := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
		if r := apiSaveDoc(t, s, reqFrom(d, projection.ProductTerm)); r["saved"] != true {
			t.Fatalf("%s not saved: %v", f, r["errors"])
		}
		if after := readFile(t, path); !bytes.Equal(before, after) {
			t.Errorf("%s opened and saved:\n%s\nwas\n%s", f, after, before)
		}
	}

	path := filepath.Join(t.TempDir(), "term.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	req := reqFrom(withPath(d, path), projection.ProductTerm)
	req.Draft = true
	req.Values["post_level_term.art_premium_per_1000"] = flatRule(map[string]any{"start_age": 45, "rates": []any{2.5, 3.0}})
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	first := readFile(t, path)
	if !bytes.Contains(first, []byte("art_premium_per_1000")) || bytes.Contains(first, []byte("guaranteed_art")) {
		t.Errorf("a blank guaranteed scale is written:\n%s", first)
	}
	d = apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	if r := apiSaveDoc(t, s, reqFrom(d, projection.ProductTerm)); r["saved"] != true {
		t.Fatalf("not saved again: %v", r["errors"])
	}
	if again := readFile(t, path); !bytes.Equal(first, again) {
		t.Errorf("opened and saved:\n%s\nwas\n%s", again, first)
	}

	req = reqFrom(apiGetDoc(t, s, docLiability, path, projection.ProductTerm), projection.ProductTerm)
	req.Values[scale] = flatRule(map[string]any{"start_age": 45, "rates": []any{3.5, 4.25}})
	req.Values[fee] = flatRule(70.0)
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("guaranteed scale not saved: %v", r["errors"])
	}
	back := apiGetDoc(t, s, docLiability, path, projection.ProductTerm)
	if got := fmt.Sprint(back.Values[scale]); !strings.Contains(got, "3.5 4.25") || !strings.Contains(got, "45") {
		t.Errorf("guaranteed scale read back %s", got)
	}
	if got := one(t, back.Values[fee]); got != 70 {
		t.Errorf("guaranteed fee read back %v", got)
	}
}
