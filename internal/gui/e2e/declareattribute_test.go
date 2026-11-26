//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// termLayout is the standard layout as a term line reads it: the return of
// premium and grading columns as its fields, not as the attributes preneed
// and whole life vary their limited death benefit by (SPEC_L2).
func termLayout(t *testing.T, std []byte) []byte {
	t.Helper()
	s := string(std)
	i, j := strings.Index(s, "\n# The columns that held"), strings.Index(s, "\nfields:")
	if i < 0 || j < i {
		t.Fatal("the standard layout's attributes block not found")
	}
	return []byte(s[:i] + s[j:] + "  rop:           {column: rop}\n  rop_years:     {column: rop_years}\n  rop_interest:  {column: rop_interest}\n" +
		"  graded:        {column: graded}\n  graded_pcts:   {column: graded_pcts, separator: \"|\"}\n")
}

// ui.js's declareAttribute: the dialog offers the column no field reads,
// named in snake case, says which other lines read the format, shows a
// refused name in the dialog, and declares the column in the layout.
func TestDeclareAttributeDialog(t *testing.T) {
	e := newEnvWith(t, e2eProjection+
		"  - {name: statecol, product: term, inforce: term_state.csv, inforce_layout: term_state_layout.yaml, assumptions: liability_assumptions_term.yaml}\n"+
		"  - {name: statecol2, product: term, inforce: term_state.csv, inforce_layout: term_state_layout.yaml, assumptions: liability_assumptions_term.yaml}\n")
	raw, err := os.ReadFile(filepath.Join(e.td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 {
			rows = append(rows, l+",Sales State")
		} else {
			rows = append(rows, l+",CA")
		}
	}
	os.WriteFile(filepath.Join(e.td, "term_state.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	layout := filepath.Join(e.td, "term_state_layout.yaml")
	std, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"))
	os.WriteFile(layout, termLayout(t, std), 0o644)

	e.open("/liabilities/products")
	var res string
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const ui = await import("./ui.js");
		const s = await api.summary({ line: "statecol" });
		const p = ui.declareAttribute(s, "Sales State");
		await new Promise(r => setTimeout(r, 200));
		const dlg = document.querySelector("dialog");
		const name = dlg.querySelector("[data-declare-name]");
		const out = { offered: [...dlg.querySelectorAll("option")].map(o => o.value), name: name.value, also: dlg.querySelector("[data-declare-also]")?.textContent || "" };
		const use = [...dlg.querySelectorAll("button")].find(b => b.textContent === "Use it");
		name.value = "Bad Name";
		use.click();
		// A refusal comes back from the API; a loaded server can take
		// longer than a fixed delay. Read the result, or the same empty
		// error after the harness's usual 20-second bound.
		for (let i = 0; i < 200 && dlg.open && !dlg.querySelector(".errtext").textContent; i++) await new Promise(r => setTimeout(r, 100));
		out.error = dlg.querySelector(".errtext").textContent;
		out.open = dlg.open;
		name.value = "sales_state";
		use.click();
		out.got = await p;
		const after = await api.summary({ line: "statecol" });
		out.attrs = after.attr_names;
		out.unused = after.unused;
		return JSON.stringify(out);
	})()`, &res)
	var out struct {
		Offered []string `json:"offered"`
		Name    string   `json:"name"`
		Also    string   `json:"also"`
		Error   string   `json:"error"`
		Open    bool     `json:"open"`
		Got     string   `json:"got"`
		Attrs   []string `json:"attrs"`
		Unused  []string `json:"unused"`
	}
	if err := json.Unmarshal([]byte(res), &out); err != nil {
		t.Fatal(res, err)
	}
	if strings.Join(out.Offered, ",") != "Sales State" || out.Name != "sales_state" || !strings.Contains(out.Also, "statecol2") || strings.Contains(out.Also, "statecol,") {
		t.Errorf("the dialog: %+v", out)
	}
	if !out.Open || !strings.Contains(out.Error, "lower snake case") {
		t.Errorf("a refused name: open %v, %q", out.Open, out.Error)
	}
	if out.Got != "sales_state" || strings.Join(out.Attrs, ",") != "sales_state" || len(out.Unused) != 0 {
		t.Errorf("declared: %+v", out)
	}
	if after, _ := os.ReadFile(layout); !strings.Contains(string(after), `sales_state: {column: Sales State}`) {
		t.Errorf("layout:\n%s", after)
	}
	e.noErrors("declare attribute")
}
