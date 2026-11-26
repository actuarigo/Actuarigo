//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goccy/go-yaml"
)

// The strategy page's VM-20 spread keys (US2a): the spread method, the
// PBR credit rating table and the spread rating reading, set under
// Advanced, save into the strategy file and read back when it reopens.
func TestStrategyVM20Spreads(t *testing.T) {
	e := starterModel(t)
	dir := filepath.Join(e.td, "strategies")
	table := "rating,wal_at_valuation,spread\nPBR6,5,0.012\nPBR9,5,0.018\n"
	k, err := os.ReadFile("../../../tables/USA_Assets/vm20_table_k.csv")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"table_fg.csv": table, "table_k.csv": string(k), "pbr_rows.csv": "rating,column\nPBR3,PBR6\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set := func(key, value string) {
		t.Helper()
		e.act(`(()=>{const f=document.querySelector('[id="field-` + key + `"]');const x=f&&f.querySelector('select, input');if(!x)throw new Error('no control for ` + key + `');x.value=` + "`" + value + "`" + `;x.dispatchEvent(new Event('input',{bubbles:true}));x.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
	}
	openAdvanced := func() {
		e.open("/strategy/starter_fixed")
		e.wait(`!!document.querySelector('#buys-table tr[data-row="corp_a_10y"]')`)
		e.clickSel("#advanced-toggle")
		e.wait(`!!document.querySelector('[id="field-spreads.method"] select')`)
	}
	openAdvanced()
	set("spreads.method", "vm20")
	set("spreads.table", "table_fg.csv")
	set("spreads.pbr_rating_table", "table_k.csv")
	set("spreads.rating_columns", "pbr_rows.csv")
	e.clickSel("#btnSave")
	e.wait(`document.getElementById('unsaved').classList.contains('hidden')`)
	raw, err := os.ReadFile(filepath.Join(dir, "starter_fixed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Spreads map[string]string `yaml:"spreads"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"method": "vm20", "table": "table_fg.csv", "pbr_rating_table": "table_k.csv", "rating_columns": "pbr_rows.csv"}
	for key, v := range want {
		if doc.Spreads[key] != v {
			t.Errorf("saved spreads.%s = %q, want %q:\n%s", key, doc.Spreads[key], v, raw)
		}
	}
	// Reopened, the page shows what the file holds.
	openAdvanced()
	for key, v := range want {
		var got string
		e.js(`document.querySelector('[id="field-spreads.`+key+`"]').querySelector('select, input').value`, &got)
		if got != v {
			t.Errorf("reopened, spreads.%s shows %q, want %q", key, got, v)
		}
	}
	e.noErrors("VM-20 spreads on the strategy page")
}
