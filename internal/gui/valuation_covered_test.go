package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// usStatElection is entity's VM-20 election row on a_stat's page.
const usStatElection = "setting:elections=vm20_early"

// coveredRow is input's row for member on the page.
func coveredRow(t *testing.T, page map[string]any, input, member string) map[string]any {
	t.Helper()
	rows, _ := usStatRows(page, input)
	for _, r := range rows {
		if r["member"] == member {
			return r
		}
	}
	t.Fatalf("no row %s for %s", input, member)
	return nil
}

// UP2a §1: entity a's VM-20 election is a switch saved as the entity's
// election in the valuation's file; off takes it out again, the key gone;
// a VM-22 election the file gives is left as it is; the VM-22 row cannot
// be saved.
func TestUSStatElections(t *testing.T) {
	s, dir := usStatServer(t)
	aFile := filepath.Join(dir, "a", "valuation.yaml")
	before, _ := os.ReadFile(aFile)
	page := usStatPage(t, s, "a_stat")
	if r := coveredRow(t, page, usStatElection, "a"); r["value"] != false || r["kind"] != "item_switch" || r["plain"] == true {
		t.Fatalf("the election blank: %v", r)
	}
	save := func(on any) map[string]any {
		var got map[string]any
		if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{usStatElection: map[string]any{"a": on}}}, &got); code != http.StatusOK {
			t.Fatalf("save %v: %d %v", on, code, got)
		}
		return got
	}
	// Off on a blank file: nothing written.
	save(false)
	if after, _ := os.ReadFile(aFile); !bytes.Equal(before, after) {
		t.Fatalf("off on a blank file wrote it:\n%s", after)
	}
	page = save(true)
	raw, _ := os.ReadFile(aFile)
	if !bytes.Contains(raw, []byte("elections:")) || !bytes.Contains(raw, []byte("vm20_early")) {
		t.Fatalf("the file after the election on:\n%s", raw)
	}
	if r := coveredRow(t, page, usStatElection, "a"); r["value"] != true {
		t.Fatalf("the election after the save: %v", r)
	}
	save(false)
	if raw, _ = os.ReadFile(aFile); bytes.Contains(raw, []byte("elections")) {
		t.Fatalf("the file after the election off:\n%s", raw)
	}
	// A VM-22 election already in the file is kept by the switch.
	text := strings.Replace(string(before), "closes: closes\n", "closes: closes\nsettings:\n  elections: {entities: {a: [vm22_early]}}\n", 1)
	if err := os.WriteFile(aFile, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	save(true)
	raw, _ = os.ReadFile(aFile)
	if !bytes.Contains(raw, []byte("vm22_early")) || !bytes.Contains(raw, []byte("vm20_early")) {
		t.Fatalf("both elections, after the switch on:\n%s", raw)
	}
	page = save(false)
	raw, _ = os.ReadFile(aFile)
	if !bytes.Contains(raw, []byte("vm22_early")) || bytes.Contains(raw, []byte("vm20_early")) {
		t.Fatalf("VM-22's kept, after the switch off:\n%s", raw)
	}
	if r := coveredRow(t, page, "setting:elections=vm22_early", "a"); r["words"] != "Not available in this version" {
		t.Errorf("the VM-22 row: %v", r)
	}
	var got map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{"setting:elections=vm22_early": map[string]any{"a": false}}}, &got); code == http.StatusOK {
		t.Error("the VM-22 election saved")
	}
	if after, _ := os.ReadFile(aFile); !bytes.Equal(raw, after) {
		t.Error("a refused VM-22 save wrote the file")
	}
}

// countsOf is entity's records table on the page.
func countsOf(t *testing.T, page map[string]any, entity string) recordsTable {
	t.Helper()
	r := coveredRow(t, page, "computed:records_by_method", entity)
	b, _ := json.Marshal(r["value"])
	var out recordsTable
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// cellTexts are a table's lines as their label and cells' words.
func cellTexts(t recordsTable) [][]string {
	var out [][]string
	for _, l := range t.Lines {
		line := []string{l.Label}
		for _, c := range l.Cells {
			line = append(line, c.Text)
		}
		out = append(out, line)
	}
	return out
}

// UP2a §2: entity a's records by reserve method. Never run: dashes and
// "Counts appear after the valuation is run"; a close made and not run the
// same; run: the close's own counts (records: in its requirements), the
// entity's total the blocks'; the election saved since: dashes and "Run
// the valuation to bring the counts up to date".
func TestUSStatRecordCounts(t *testing.T) {
	s, dir := usStatServer(t)
	// The 3-year horizon (shortened.yaml), so the run is quick.
	proj := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	if err := os.WriteFile(proj, bytes.Replace(raw, []byte("a/valuation.yaml"), []byte("a/shortened.yaml"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	dashes := func(when string, c recordsTable, why string) {
		t.Helper()
		if c.Why != why {
			t.Errorf("%s: why %q, want %q", when, c.Why, why)
		}
		for _, l := range c.Lines {
			for _, x := range l.Cells {
				if x.Text != resultsDash || x.Value != nil {
					t.Errorf("%s: %s has a count: %+v", when, l.Label, x)
				}
			}
		}
	}
	c := countsOf(t, usStatPage(t, s, "a_stat"), "a")
	if !slices.Equal(c.Columns, []string{"Block", "On legacy formula reserves", "On VM-20", "Not valued"}) {
		t.Fatalf("columns: %q", c.Columns)
	}
	if got := cellTexts(c); len(got) != 4 || got[0][0] != "a_term" || got[1][0] != "a_ulsg" || got[2][0] != "a_wl" || got[3][0] != "Company A" {
		t.Fatalf("lines: %q", got)
	}
	dashes("never run", c, countsNotRun)
	if c.Foot != countsFoot || c.Link != "Structure › Entities" || c.Href != "#/structure/entities" || c.NotValuedAs != "" || c.NewSales != "" {
		t.Errorf("the lines beneath: %+v", c)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2026-01-31"})
	dashes("a close made", countsOf(t, usStatPage(t, s, "a_stat"), "a"), countsNotRun)
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	c = countsOf(t, usStatPage(t, s, "a_stat"), "a")
	if c.Why != "" {
		t.Fatalf("after the run: %q", c.Why)
	}
	// The close's own counts.
	req := closeRequirements(t, filepath.Join(dir, "a", "closes"), "2026-01-31")
	want := map[string][3]int{}
	for _, r := range req.Records {
		if r.Entity != "a" {
			continue
		}
		w := want[r.Block]
		switch r.Method {
		case "legacy formula reserves":
			w[0] += r.Valued
		case "VM-20":
			w[1] += r.Valued
		}
		for _, n := range r.NotValued {
			w[2] += n.Count
		}
		want[r.Block] = w
	}
	if len(want) == 0 {
		t.Fatal("the close counts no record of entity a")
	}
	var total [3]float64
	for _, l := range c.Lines {
		for i, x := range l.Cells {
			v := 0.0
			if x.Value != nil {
				v = *x.Value
			}
			if l.Kind == "total" {
				if v != total[i] {
					t.Errorf("total %d: %v, the blocks' %v", i, v, total[i])
				}
				continue
			}
			total[i] += v
			if int(v) != want[l.Name][i] {
				t.Errorf("block %s column %d: %v, the close's %d", l.Name, i, v, want[l.Name][i])
			}
			if (v == 0) != (x.Text == resultsDash) {
				t.Errorf("block %s column %d: %q", l.Name, i, x.Text)
			}
		}
	}
	if total[0] == 0 || total[1] == 0 {
		t.Errorf("legacy and VM-20 records both counted: %v", total)
	}
	// An election saved since: out of date.
	reportingOK(t, s, "POST", "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{usStatElection: map[string]any{"a": true}}})
	dashes("an election since", countsOf(t, usStatPage(t, s, "a_stat"), "a"), countsOutOfDate)
}

// closeRequirements are the counts in a close's requirements.yaml (its
// open folder "<date>.tmp", or "<date>").
func closeRequirements(t *testing.T, closes, date string) (out struct {
	Records []struct {
		Entity    string `yaml:"entity"`
		Block     string `yaml:"block"`
		Method    string `yaml:"method"`
		Valued    int    `yaml:"valued"`
		NotValued []struct {
			Count  int    `yaml:"count"`
			Reason string `yaml:"reason"`
		} `yaml:"not_valued"`
	} `yaml:"records"`
}) {
	t.Helper()
	for _, d := range []string{date + ".tmp", date} {
		raw, err := os.ReadFile(filepath.Join(closes, d, "requirements.yaml"))
		if err == nil {
			if err := yaml.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			return out
		}
	}
	t.Fatalf("no requirements in %s for %s", closes, date)
	return out
}

// UP2a §2.4: a block of the entity with a new-sales product: "New sales
// are not valued." beneath the table; the other entity's table says
// nothing of new sales.
func TestUSStatRecordCountsNewSales(t *testing.T) {
	s, dir := usStatServer(t)
	proj := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	text := strings.Replace(string(raw), "asset_portfolios:\n", "  - {name: a_term_nb, new_sales_of: a_term, new_business: nb.yaml}\nasset_portfolios:\n", 1)
	if text == string(raw) {
		t.Fatal("projection.yaml has no asset_portfolios: to add the line before")
	}
	if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := countsOf(t, usStatPage(t, s, "a_stat"), "a"); c.NewSales != "New sales are not valued." {
		t.Errorf("entity a, with new sales: %+v", c)
	}
	if c := countsOf(t, usStatPage(t, s, "b_stat"), "b"); c.NewSales != "" {
		t.Errorf("entity b, with none: %+v", c)
	}
}
