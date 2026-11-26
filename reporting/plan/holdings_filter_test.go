package plan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHoldingsFilterLoad(t *testing.T) {
	for _, tc := range []struct{ filter, want string }{
		{"{field: sba_category, keep: [acceptable, approval]}", ""},
		{"{field: sba_category, keep: setting.categories}", ""},
		{"{field: sba_category, drop: [not_eligible]}", ""},
		{"{field: sba_category, drop: []}", "drop must be a list of text values"},
		{"{field: sba_category, drop: setting.categories}", "drop must be a list of text values"},
		{"{field: sba_category, keep: [acceptable], drop: [not_eligible]}", "only field and keep, or only field and drop"},
		{"{field: sba_category}", "only field and keep, or only field and drop"},
		{"eligible", "use {field:"},
		{"{field: sba_category, keep: setting.unknown}", "declared list setting"},
		{"{field: sba_category, keep: [acceptable], extra: true}", "only field and keep"},
	} {
		path := filepath.Join(t.TempDir(), "plan.yaml")
		body := "format_version: 1\nregime: test\nsettings:\n  - {name: categories, kind: list, values: [acceptable, approval]}\nsteps:\n  - {id: eligible, kind: snapshot, source: holdings, filter: " + tc.filter + "}\n"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := Load(path)
		if tc.want != "" {
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: %v", tc.filter, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		f := p.Steps[0].Snapshot.Filter
		if (f.Keep == nil) == (len(f.Drop) == 0) {
			t.Fatalf("%s: loaded keep %v drop %v", tc.filter, f.Keep, f.Drop)
		}
		if p.Settings[0].Kind != "list" || f.Field != "sba_category" {
			t.Fatalf("loaded %+v", p)
		}
	}
}
