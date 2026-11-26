package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// listLines are two lines naming a deal: one in a list with its own file
// and an override, one alone.
const listLines = "    reinsurance:\n      - deal.yaml\n      - file: own.yaml\n        allowance_overrides:\n          fw: [0.05]\n" +
	"  - name: b\n    product: fda\n    inforce: keep_records.csv\n    inforce_layout: keep_records.yaml\n    assumptions: x.yaml\n    reinsurance: deal.yaml\n"

// A one-file projection opened and saved unchanged is the same bytes; so is
// one whose line names a list; an edit of another line keeps the list.
func TestTreatyListRoundTrip(t *testing.T) {
	for _, extra := range []string{"    reinsurance: deal.yaml\n", listLines} {
		s, p := keepModel(t, extra)
		before, _ := os.ReadFile(p)
		d := apiGetDoc(t, s, docProjection, p, "")
		if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] == false {
			t.Fatalf("not saved: %v", out)
		}
		if after, _ := os.ReadFile(p); string(after) != string(before) {
			t.Fatalf("saved unchanged:\n%s\nwas\n%s", after, before)
		}
	}
	s, p := keepModel(t, listLines)
	d := apiGetDoc(t, s, docProjection, p, "")
	lines := d.Values["lines_of_business"].([]any)
	if _, ok := lines[0].(map[string]any)["reinsurance"].([]any); !ok {
		t.Fatalf("a list reads as %#v", lines[0].(map[string]any)["reinsurance"])
	}
	lines[1].(map[string]any)["reinsurance"] = "other.yaml"
	if out := apiSaveDoc(t, s, docReq{Kind: docProjection, Path: p, Values: d.Values}); out["saved"] != true {
		t.Fatalf("not saved: %v", out)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "    reinsurance:\n      - deal.yaml\n      - file: own.yaml\n        allowance_overrides:\n          fw: [0.05]\n") ||
		!strings.Contains(string(raw), "reinsurance: other.yaml") {
		t.Fatalf("saved:\n%s", raw)
	}
	got, err := projectionLines(p)
	if err != nil || !slices.Equal(treatyPaths(got[0].Reinsurance), []string{"deal.yaml", "own.yaml"}) || !slices.Equal(treatyPaths(got[1].Reinsurance), []string{"other.yaml"}) {
		t.Fatalf("lines %+v %v", got, err)
	}
}

// Removing a line deletes the treaty files only it names: not a deal
// another line names.
func TestRemoveLineKeepsSharedDeal(t *testing.T) {
	s, p := keepModel(t, listLines)
	dir := filepath.Dir(p)
	for _, f := range []string{"deal.yaml", "own.yaml", "x.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("treaties: []\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := s.planLine("spda_a", false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(plan.Deletable, filepath.Join(dir, "own.yaml")) || slices.Contains(plan.Deletable, filepath.Join(dir, "deal.yaml")) {
		t.Errorf("deletable %v", plan.Deletable)
	}
}
