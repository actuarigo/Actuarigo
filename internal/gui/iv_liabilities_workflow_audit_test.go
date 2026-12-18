//go:build audit

package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IV B1 supporting case: a syntactically valid asset format can still
// make the projection reject every holding. Preserve the old format or
// distinguish this save from a validated, runnable file.
func TestAuditIVB1AssetFormatBookValue(t *testing.T) {
	src, _ := filepath.Abs("../../testdata/examples_legacy/assets_coverage")
	sample := filepath.Join(src, "assets/bonds.csv")
	path := filepath.Join(t.TempDir(), "coverage_bonds.yaml")
	old, err := os.ReadFile(filepath.Join(src, "formats/assets/coverage_bonds.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	st, err := fromYAML(old, path)
	if err != nil {
		t.Fatal(err)
	}
	val := "-798000"
	st.Fields["book_value"] = &specState{Value: &val}
	data, err := json.Marshal(saveLayoutReq{Path: path, Sample: sample, Edit: true, Layout: st})
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{}
	res, err := srv.layoutSave(httptest.NewRequest("POST", "/api/layout/save", bytes.NewReader(data)))
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err == nil && strings.Contains(string(after), "-798000") {
		t.Fatalf("save accepted an invalid book value with no draft diagnostic: %v", res)
	}
}

// IV D10: recording what the save accepts is not a finding that the
// projection charges more than the contractual cap.
func TestAuditIVD10LargePolicyFeeSave(t *testing.T) {
	p := fieldCopy(t, "liability_assumptions_ulsg.yaml")
	const key = "universal_life.charges.policy_fee_monthly"
	res, before, after := fieldSave(t, p, "ul", key, everyone(1e308))
	if res["saved"] != true || bytes.Equal(before, after) {
		t.Fatalf("large finite fee did not save: %v", res)
	}
	t.Logf("save status=%v errors=%v messages=%v", res["saved"], res["errors"], res["messages"])
}
