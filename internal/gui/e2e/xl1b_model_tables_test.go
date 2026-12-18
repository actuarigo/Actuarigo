//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// XL1b items 2 to 4, on a blank model: Tables › Add CSV files… adds two
// files picked from the disk (one at a time: the picker picks one file),
// each shown chosen in its tag's group with the server's line; a file whose
// name is taken by a different file is added as _2, and the line says so;
// one of the added tables is used from a product's mortality input. A table
// in tables/lapse/ with no kind shows Lapse "from its folder" on its page;
// the kind set on the page and saved is written in its header, and stays.
// With VP_SHOTS set, the pages are captured at 1400×1100 (xl1b_tables_by_tag,
// xl1b_add_note, xl1b_tag_from_folder).
func TestXL1bAddCSVFiles(t *testing.T) {
	e, dir, cfg := mf1aModel(t, emptyModel(t))
	model := filepath.Dir(cfg)
	e.newProduct("term", "t1")
	from := filepath.Join(dir, "from")
	mine := filepath.Join(from, "our_mortality.csv")
	budget := filepath.Join(from, "budget.csv")
	other := filepath.Join(dir, "elsewhere", "budget.csv")
	for p, body := range map[string]string{
		mine:   "# actuarigo table: 1\n# name: Our term mortality\n# kind: mortality\n# for: term\n# source: Company experience 2024\nsex,attained_age,rate\nmale,0,0.001\nmale,1,0.002\nfemale,0,0.0008\nfemale,1,0.0015\n",
		budget: "year,amount\n1,100\n2,110\n",
		other:  "year,amount\n1,999\n",
	} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-add-csv]")`)
	add := func(file, line, as string) {
		t.Helper()
		e.clickSel(".kbrowser [data-browser-add-csv]")
		e.pickPath(file)
		e.wait(`(document.querySelector("[data-browser-added]") || {}).textContent === ` + jsString(line))
		e.wait(`(document.querySelector(".kbrowser [data-col=table] button.sel") || { dataset: {} }).dataset.table?.replace(/\\/g, "/").endsWith("/tables/` + as + `") && !!document.querySelector(".kbrowser [data-browser-name]")`)
	}
	type chosen struct{ Place, Group, Table, Name string }
	var sel chosen
	readSel := func() {
		e.js(`({ Place: document.querySelector(".kbrowser [data-place].on").dataset.place, Group: document.querySelector(".kbrowser [data-col=group] .on").dataset.group,
			Table: document.querySelector(".kbrowser [data-col=table] button.sel").dataset.table, Name: document.querySelector("[data-browser-name]").textContent })`, &sel)
	}
	add(mine, "Added our_mortality.csv to this model's tables folder.", "our_mortality.csv")
	readSel()
	if sel.Place != "model" || sel.Group != "kind:mortality/for:term" || !strings.HasSuffix(filepath.ToSlash(sel.Table), "/tables/our_mortality.csv") || sel.Name != "Our term mortality" {
		t.Errorf("the first file added: %+v", sel)
	}
	var folder string
	e.js(`(document.querySelector("[data-browser-folder]") || {}).textContent || ""`, &folder)
	if folder != "tables" {
		t.Errorf("the details' folder %q", folder)
	}
	add(budget, "Added budget.csv to this model's tables folder.", "budget.csv")
	readSel()
	if sel.Group != "kind:other" || !strings.HasSuffix(filepath.ToSlash(sel.Table), "/tables/budget.csv") || sel.Name != "budget.csv" {
		t.Errorf("the second file added: %+v", sel)
	}
	var groups []string
	e.js(`[...document.querySelectorAll(".kbrowser [data-col=group] > *")].map((x) => x.textContent)`, &groups)
	if strings.Join(groups, "|") != "Mortality|Term›|Other›" {
		t.Errorf("This model's groups %q", groups)
	}
	e.vpShot("xl1b_tables_by_tag")
	add(other, "budget.csv was added as budget_2.csv: the model already has a different budget.csv.", "budget_2.csv")
	readSel()
	if !strings.HasSuffix(filepath.ToSlash(sel.Table), "/tables/budget_2.csv") {
		t.Errorf("the taken name: %+v", sel)
	}
	e.vpShot("xl1b_add_note")
	for name, want := range map[string]string{"our_mortality.csv": "", "budget.csv": "year,amount\n1,100\n2,110\n", "budget_2.csv": "year,amount\n1,999\n"} {
		raw, err := os.ReadFile(filepath.Join(model, "tables", name))
		if err != nil || (want != "" && string(raw) != want) {
			t.Errorf("tables/%s: %v %q", name, err, raw)
		}
	}

	// Used from a product's input: found in This model, by its tag.
	const mort = `[id="field-mortality.table"]`
	e.open("/product/t1/mortality")
	e.openMenu(mort)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.browserShow("model", "/tables/our_mortality.csv")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]") && (document.querySelector('` + mort + ` input') || {}).title?.endsWith("our_mortality.csv")`)
	e.save()
	t1 := assumptionsOf(t, cfg, "t1")
	raw, _ := os.ReadFile(t1)
	if !strings.Contains(string(raw), "tables/our_mortality.csv") || strings.Contains(string(raw), from) {
		t.Errorf("t1's assumptions after the save:\n%s", raw)
	}

	// A table in tables/lapse/ with no kind: Lapse, from its folder.
	lapse := filepath.Join(model, "tables", "lapse", "plain_lapse.csv")
	const lapseBody = "policy_year,rate\n1,0.05\n2,0.04\n"
	os.MkdirAll(filepath.Dir(lapse), 0o755)
	os.WriteFile(lapse, []byte(lapseBody), 0o644)
	text := string(raw)
	if regexp.MustCompile(`(?m)^lapse:`).MatchString(text) {
		text = regexp.MustCompile(`(?m)^lapse:\n(  .*\n)*`).ReplaceAllString(text, "")
	}
	rel, _ := filepath.Rel(filepath.Dir(t1), lapse)
	text = strings.TrimRight(text, "\n") + "\nlapse:\n  rates_table: " + filepath.ToSlash(rel) + "\n"
	os.WriteFile(t1, []byte(text), 0o644)
	e.open("/product/t1/lapse/rates_table")
	e.reload() // the product's file changed on the disk
	e.wait(`!!document.querySelector("[data-table-tag=Kind] select") && !!document.querySelector("[data-tag-from-folder=kind]")`)
	var tag struct{ Kind, From, For string }
	readTag := func() {
		e.js(`({ Kind: document.querySelector("[data-table-tag=Kind] select").selectedOptions[0].textContent,
			From: (document.querySelector("[data-table-tag=Kind] [data-tag-from-folder]") || {}).textContent || "",
			For: (document.querySelector("[data-table-tag=For] [data-tag-from-folder]") || {}).textContent || "" })`, &tag)
	}
	readTag()
	if tag.Kind != "Lapse" || tag.From != "from its folder" || tag.For != "" {
		t.Errorf("a table in tables/lapse/ with no kind: %+v", tag)
	}
	e.vpShot("xl1b_tag_from_folder")
	// Opened and left: nothing written.
	e.save()
	if after, _ := os.ReadFile(lapse); string(after) != lapseBody {
		t.Errorf("saved with no change:\n%s", after)
	}
	e.typeIn("[data-table-tag=Kind] select", "margin")
	e.wait(`!document.querySelector("[data-table-tag=Kind] [data-tag-from-folder]")`)
	e.save()
	if after, _ := os.ReadFile(lapse); !strings.Contains(string(after), "# kind: margin\n") {
		t.Errorf("the kind set on the page is not in the header:\n%s", after)
	}
	e.open("/product/t1/lapse")
	e.open("/product/t1/lapse/rates_table")
	e.wait(`!!document.querySelector("[data-table-tag=Kind] select")`)
	readTag()
	if tag.Kind != "Margin" || tag.From != "" {
		t.Errorf("read back: %+v", tag)
	}
	e.noErrors("adding CSV files and a tag from its folder")
}
