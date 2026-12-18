package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

func TestAuditDeleteDealExtendedByOtherTreaty(t *testing.T) {
	s, p := keepModel(t, "    reinsurance: deal.yaml\n  - name: b\n    product: fda\n    inforce: keep_records.csv\n    inforce_layout: keep_records.yaml\n    assumptions: x.yaml\n    reinsurance: child.yaml\n")
	dir := filepath.Dir(p)
	for name, content := range map[string]string{
		"deal.yaml": dealFile, "middle.yaml": "extends: deal.yaml\n", "child.yaml": "extends: middle.yaml\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reinsurance.Load(filepath.Join(dir, "child.yaml")); err != nil {
		t.Fatalf("control: child.yaml does not load before: %v", err)
	}
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	serve(t, handle(s.postDeals), "POST", "/api/deals", dealReq{Action: "delete", Path: filepath.Join(dir, "deal.yaml")}, &out)
	if out.OK || !strings.Contains(out.Error, "child.yaml") {
		t.Errorf("delete must refuse and name the dependent treaty: %+v", out)
	}
	if _, err := reinsurance.Load(filepath.Join(dir, "child.yaml")); err != nil {
		t.Errorf("after Delete deal, line b's treaty file no longer loads: %v", err)
	}
	if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, before) {
		t.Errorf("refusal must leave the projection unchanged: %s, %v", got, err)
	}
}
