package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestSettlementDuplicateModeSave(t *testing.T) {
	s, p := keepModel(t, "")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(raw), "product: fda", "product: spia", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		d := apiGetDoc(t, s, docProjection, p, "")
		line := d.Values["lines_of_business"].([]any)[0].(map[string]any)
		line["allow_duplicate_ids"] = enabled
		if out := apiSaveDoc(t, s, docReq{Kind: docProjection, Path: p, Values: d.Values}); out["saved"] != true {
			t.Fatalf("not saved: %v", out["errors"])
		}
		settings, err := projection.LoadSettings(p)
		if err != nil || settings.Lines[0].AllowDuplicateIDs != enabled {
			t.Fatalf("saved allow_duplicate_ids=%v: %v", enabled, err)
		}
		lines, err := projectionLines(p)
		if err != nil || lines[0].AllowDuplicateIDs != enabled {
			t.Fatalf("product-page line lost allow_duplicate_ids=%v: %v", enabled, err)
		}
		again := apiGetDoc(t, s, docProjection, p, "")
		if value := again.Values["lines_of_business"].([]any)[0].(map[string]any)["allow_duplicate_ids"]; value != enabled {
			t.Fatalf("reopened with %v, want %v", value, enabled)
		}
	}
}

func TestSettlementSummaryDuplicateMode(t *testing.T) {
	td, err := filepath.Abs("../../testdata/structured_settlement")
	if err != nil {
		t.Fatal(err)
	}
	for _, allow := range []bool{true, false, true} {
		s := summarize(disk, filepath.Join(td, "inforce.csv"), filepath.Join(td, "layout.yaml"), "spia", allow)
		want := 2
		if allow {
			want = 5
		}
		if s.Error != "" || s.Records != want || s.Rejected != 5-want {
			t.Fatalf("allow_duplicate_ids=%v: records=%d rejected=%d error=%s", allow, s.Records, s.Rejected, s.Error)
		}
	}
}
