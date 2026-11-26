package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// blockModel is a copy of the EBS fixture (testdata/reporting/ebs: spia and
// fda in the deal's block, term and wl in the general block, one portfolio
// fw_7 of two holdings with stated market values) with no reporting: key,
// the structure files replaced by files (name -> text) and the run file
// the GUI opens; edit changes the copy before the server reads it.
func blockModel(t *testing.T, files map[string]string, edit func(dir string)) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "model")
	if out, err := exec.Command("cp", "-R", "../../testdata/reporting/ebs", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	raw = []byte(strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]\n", "", 1))
	os.WriteFile(p, raw, 0o644)
	for name, text := range files {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	if edit != nil {
		edit(dir)
	}
	run := filepath.Join(dir, "run.yaml")
	os.WriteFile(run, []byte("projection: projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644)
	return &Server{prefs: prefs{RunFile: run}}, dir
}

func readBlock(t *testing.T, s *Server, name string) (blockViewResp, error) {
	t.Helper()
	v, err := s.structureBlock(httptest.NewRequest("GET", "/api/structure/block?name="+name, nil))
	if err != nil {
		return blockViewResp{}, err
	}
	return v.(blockViewResp), nil
}

func blockRows(c blockColumn) string {
	var out []string
	for _, r := range c.Rows {
		out = append(out, r.Name+" "+r.Measure+" "+r.Text+" | "+r.Small)
	}
	return strings.Join(out, "; ")
}

// Two blocks of the thin slice's shape: each column's rows and its total
// are the in-force summary's own totals and the holdings' market value; a
// column totals only while every row is one measure.
func TestBlockViewRowsAndTotals(t *testing.T) {
	s, dir := blockModel(t, nil, nil)
	general, err := readBlock(t, s, "general")
	if err != nil {
		t.Fatal(err)
	}
	termFace := csvTotals(t, filepath.Join(dir, "inforce", "term.csv"))["face"]
	wlFace := csvTotals(t, filepath.Join(dir, "inforce", "wl.csv"))["face"]
	termPolicies := csvTotals(t, filepath.Join(dir, "inforce", "term.csv"))["policies"]
	wlPolicies := csvTotals(t, filepath.Join(dir, "inforce", "wl.csv"))["policies"]
	if general.Name != "General" || general.Liabilities.Heading != "Face amount" || general.Liabilities.Total != blockAmount(termFace+wlFace) {
		t.Fatalf("general: %+v", general.Liabilities)
	}
	if got := blockRows(general.Liabilities); got != "term face "+blockAmount(termFace)+" | "+blockCount(termPolicies, "policy", "policies")+"; wl face "+blockAmount(wlFace)+" | "+blockCount(wlPolicies, "policy", "policies") {
		t.Fatalf("general rows: %s", got)
	}
	if len(general.Assets.Rows) != 0 || general.Assets.Total != "" || general.ChangeHref != "#/structure/mapping?block=general" {
		t.Fatalf("general assets: %+v %s", general.Assets, general.ChangeHref)
	}
	if !strings.HasPrefix(general.Header, "reinsurer_a · pooled · valuation date 31 Jan 2026 · from the in-force") {
		t.Fatalf("header %q", general.Header)
	}
	deal, err := readBlock(t, s, "deal_7")
	if err != nil {
		t.Fatal(err)
	}
	// An FDA (account value) and a payout annuity (policy count only): no total.
	if deal.Liabilities.Heading != "Size" || deal.Liabilities.Total != "" || len(deal.Liabilities.Rows) != 2 {
		t.Fatalf("deal liabilities: %+v", deal.Liabilities)
	}
	fda := deal.Liabilities.Rows[1]
	if fda.Name != "fda" || fda.Measure != "account_value" || fda.Amount == nil || fda.Text != blockAmount(summarize(s.files(), filepath.Join(dir, "inforce", "fda.csv"), filepath.Join(dir, "inforce", "fda.yaml"), "fda").Totals["account_value"]) {
		t.Fatalf("fda row: %+v", fda)
	}
	if spia := deal.Liabilities.Rows[0]; spia.Measure != "count" || spia.Amount != nil || spia.Text != "" || spia.Small != "1,000 policies" {
		t.Fatalf("spia row: %+v", spia)
	}
	// The portfolio: market value of its holdings (its four holdings,
	// 240,000,000: the fixture's deal_7 scaled 1,000 times for PF3).
	if deal.Assets.Heading != "Market value" || deal.Assets.Total != "240,000,000.00" || blockRows(deal.Assets) != "fw_7 market_value 240,000,000.00 | 4 holdings" {
		t.Fatalf("deal assets: %+v", deal.Assets)
	}
	if _, err := readBlock(t, s, "nothing"); err == nil {
		t.Fatal("a block the model lacks")
	}
}

// A block mixing an FDA and a whole life line: the rows are listed, each in
// its own measure, with no total, and the column's heading says "Size".
func TestBlockViewMixedMeasures(t *testing.T) {
	s, _ := blockModel(t, map[string]string{"blocks.yaml": "format_version: 1\nblocks:\n  - {name: mixed, entity: reinsurer_a, fungibility: pooled, lines: [fda, wl]}\n  - {name: rest, entity: reinsurer_a, fungibility: pooled, lines: [spia, term]}\n"}, func(dir string) {
		os.Remove(filepath.Join(dir, "segments.yaml"))
	})
	mixed, err := readBlock(t, s, "mixed")
	if err != nil {
		t.Fatal(err)
	}
	if mixed.Liabilities.Heading != "Size" || mixed.Liabilities.Total != "" || len(mixed.Liabilities.Rows) != 2 ||
		mixed.Liabilities.Rows[0].Measure != "account_value" || mixed.Liabilities.Rows[1].Measure != "face" || mixed.Liabilities.Rows[0].Text == "" || mixed.Liabilities.Rows[1].Text == "" {
		t.Fatalf("mixed: %+v", mixed.Liabilities)
	}
}

// A portfolio split by a holdings column counts only the holdings in this
// block's segment; par stands in when no holding states a market value.
func TestBlockViewSplitPortfolio(t *testing.T) {
	files := map[string]string{
		"blocks.yaml":   "format_version: 1\nblocks:\n  - {name: left, entity: reinsurer_a, fungibility: pooled, segment: s_left, lines: [term]}\n  - {name: right, entity: reinsurer_a, fungibility: pooled, segment: s_right, lines: [wl]}\n  - {name: other, entity: reinsurer_a, fungibility: pooled, lines: [spia, fda]}\n",
		"segments.yaml": "format_version: 1\nsegments:\n  - {name: s_left, entity: reinsurer_a, portfolios: [fw_7], where: {segment: left}}\n  - {name: s_right, entity: reinsurer_a, portfolios: [fw_7], where: {segment: right}}\n",
	}
	s, _ := blockModel(t, files, func(dir string) {
		layout := filepath.Join(dir, "assets", "layout.yaml")
		raw, _ := os.ReadFile(layout)
		os.WriteFile(layout, append(raw, []byte("  segment: {column: segment}\n")...), 0o644)
		h := filepath.Join(dir, "assets", "holdings.csv")
		raw, _ = os.ReadFile(h)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		lines[0] += ",segment"
		for i := 1; i < len(lines); i++ {
			lines[i] += map[bool]string{true: ",left", false: ",right"}[i == 1]
		}
		os.WriteFile(h, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	})
	left, err := readBlock(t, s, "left")
	if err != nil {
		t.Fatal(err)
	}
	right, _ := readBlock(t, s, "right")
	if blockRows(left.Assets) != "fw_7 market_value 100,000,000.00 | 1 holding" || blockRows(right.Assets) != "fw_7 market_value 140,000,000.00 | 3 holdings" {
		b, _ := json.Marshal(left.Assets)
		t.Fatalf("left %s\nright %s", b, blockRows(right.Assets))
	}
}

// A deal's block names its source; a model with no structure files has the
// one General block; the unassigned block of a model of two entities is
// not a block.
func TestBlockViewSourceAndUnassigned(t *testing.T) {
	s, _ := blockModel(t, nil, nil)
	v, _, err := s.structureView()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range v.Blocks {
		if b.Source != "set here" && b.Source != "" {
			if view, err := readBlock(t, s, b.Name); err != nil || !strings.HasPrefix(view.Source, "From ") {
				t.Fatalf("%s source %q: %v", b.Name, view.Source, err)
			}
		}
	}
	plain, _ := blockModel(t, nil, func(dir string) {
		p := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), "structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\n", "", 1)), 0o644)
	})
	one, err := readBlock(t, plain, "general")
	if err != nil || one.Name != "General" || len(one.Liabilities.Rows) != 2 {
		t.Fatalf("general of a model with no files: %+v %v", one, err)
	}
	two, _ := blockModel(t, map[string]string{"entities.yaml": "format_version: 1\nentities:\n  - {name: reinsurer_a}\n  - {name: us_sub}\n"}, func(dir string) {
		os.Remove(filepath.Join(dir, "segments.yaml"))
		os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("format_version: 1\nblocks:\n  - {name: life, entity: reinsurer_a, fungibility: pooled, lines: [term]}\n"), 0o644)
	})
	if _, err := readBlock(t, two, "unassigned"); err == nil {
		t.Fatal("the unassigned block is a block")
	}
	if v, err := readBlock(t, two, "life"); err != nil || len(v.Liabilities.Rows) != 1 {
		t.Fatalf("life: %+v %v", v, err)
	}
}

// The product's "Belongs to" answers on a model with no reporting: key.
func TestStructureProductWithoutReportingKey(t *testing.T) {
	s, _ := blockModel(t, nil, nil)
	get := func(line string) map[string]string {
		v, err := s.structureProduct(httptest.NewRequest("GET", "/api/structure/product?line="+line, nil))
		if err != nil {
			t.Fatal(err)
		}
		return v.(map[string]string)
	}
	if s.reportingOn() {
		t.Fatal("the fixture has a reporting key")
	}
	term := get("term")
	if term["text"] != "reinsurer_a · General (pooled)" || term["href"] != "#/structure/block/general" || !strings.HasPrefix(term["small"], "Set on Structure › Mapping") {
		t.Fatalf("term: %v", term)
	}
	if d := get("fda"); d["text"] != "reinsurer_a · deal_7 (standalone)" || d["href"] != "#/structure/block/deal_7" {
		t.Fatalf("fda: %v", d)
	}
	pv, err := s.structureProduct(httptest.NewRequest("GET", "/api/structure/product?portfolio=fw_7", nil))
	if err != nil {
		t.Fatal(err)
	}
	if p := pv.(map[string]string); p["text"] != "reinsurer_a · deal_7 (standalone)" || p["href"] != "#/structure/block/deal_7" {
		t.Fatalf("portfolio: %v", p)
	}
	if n := get("nothing"); n["text"] != "In no entity" || n["href"] != "#/structure/mapping" {
		t.Fatalf("a line in no block: %v", n)
	}
}

// No holding states a market value: the portfolio's size is its par. (A
// bond file needs a market value, so a model cannot make this case.)
func TestBlockViewParWhenNoMarketValue(t *testing.T) {
	if m, v := holdingsSize(0, 240000); m != "par" || v != 240000 {
		t.Fatalf("no market value: %s %v", m, v)
	}
	if m, v := holdingsSize(250000, 240000); m != "market_value" || v != 250000 {
		t.Fatalf("a market value: %s %v", m, v)
	}
}

// A new-sales line on the block view (the ST4 group model's life block:
// term and its new sales) is a row with no size and no file note: it has
// no in-force file by design.
func TestBlockViewNewSalesRow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	s := &Server{prefs: prefs{RunFile: "../../testdata/structure/group/run.yaml"}}
	v, err := readBlock(t, s, "life")
	if err != nil {
		t.Fatal(err)
	}
	var nb *blockItem
	for i := range v.Liabilities.Rows {
		if v.Liabilities.Rows[i].Name == "term_nb" {
			nb = &v.Liabilities.Rows[i]
		}
	}
	if nb == nil || nb.Error != "" || nb.Text != "" || nb.Small != "New sales of term" || nb.Href != "#/newsales/edit/term_nb" {
		t.Errorf("the new-sales row: %+v (%s)", nb, blockRows(v.Liabilities))
	}
}
