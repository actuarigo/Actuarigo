package gui

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// TestTableWritersRoundTrip: each dedicated table format read for the
// table page (readTableGrid) and written back through the writer with
// nothing edited gives the file byte-identical (TB2b §4), whether or not
// the page may write the format yet; so do a byte-order mark, \r\n line
// endings, quoted cells and a file with no final line ending.
func TestTableWritersRoundTrip(t *testing.T) {
	root := filepath.Join("..", "..")
	files := map[string]string{
		"coi":                 "testdata/ul_coi_select_ultimate.csv",
		"coi guaranteed":      "testdata/ul_guaranteed_coi.csv",
		"mortality":           "tables/USA_Mortality/2015_preneed_basic_alb.csv",
		"premium_rates":       "testdata/term_premium_rates.csv",
		"dividend_scale":      "testdata/par/div_scale_wl.csv",
		"improvement_scale":   "tables/USA_Improvements/scale_g2_anb.csv",
		"surrender_charges":   "testdata/ul_sc_per_1000.csv",
		"minimum_premiums":    "testdata/ulsg_min_prem.csv",
		"bonus_cash_values":   "testdata/par/bonus_cv_years.csv",
		"pua rates":           "testdata/par/pua_purchase_rate.csv",
		"statutory mortality": "tables/USA_Mortality/1980_cso_ultimate_alb.csv",
	}
	dir := t.TempDir()
	inline := map[string]string{
		"glwb_withdrawal": "attained_age,years_waited,rate\n65,0,0.05\n65,1,0.055\n66,0,0.05\n66,1,0.055\n",
		"corridor":        "attained_age,rate\n40,2.5\n41,2.43\n",
		"bom crlf":        "\ufeffsex,issue_age,rate\r\nM,25,0.45\r\n\"F\",25,\"0.40\"\r\n",
		"no final eol":    "policy_year,rate\n1,0.1\n2,0.05",
		"comment above":   "# source: made up, for the test\r\n# second line\r\nrating,years_to_maturity,value\r\nA,1,0.007\r\n",
	}
	for name, body := range inline {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".csv")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		files[name] = p
	}
	for name, rel := range files {
		p := rel
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, rel)
		}
		orig, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		g := readTableGrid(p)
		if g.Error != "" {
			t.Fatalf("%s: %s", name, g.Error)
		}
		out, err := writeTableCSV(orig, g.Header, g.Rows)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(out, orig) {
			t.Errorf("%s: written back differs from the file\n got: %q\nwant: %q", name, firstBytes(out), firstBytes(orig))
		}
	}
}

func firstBytes(b []byte) []byte { return b[:min(len(b), 200)] }

// TestTableWriterEdits: an edited cell rewrites only its record; the
// rest keep their text, and a new file is plain CSV.
func TestTableWriterEdits(t *testing.T) {
	orig := []byte("\ufeffplan,policy_year,rate\r\n\"UL10\",1,0.10\r\nUL10,2,0.05\r\n")
	out, err := writeTableCSV(orig, []string{"plan", "policy_year", "rate"}, [][]string{{"UL10", "1", "0.10"}, {"UL10", "2", "0.06"}, {"UL20", "1", "0.2"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeffplan,policy_year,rate\r\n\"UL10\",1,0.10\r\nUL10,2,0.06\r\nUL20,1,0.2\r\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
	out, _ = writeTableCSV(nil, []string{"attained_age", "calendar_year", "rate"}, [][]string{{"40", "2026", "0.05"}})
	if string(out) != "attained_age,calendar_year,rate\n40,2026,0.05\n" {
		t.Errorf("new file: %q", out)
	}
}

func TestTableWriterMetadata(t *testing.T) {
	orig := []byte("\ufeff# Source: Original source, as supplied\r\n# actuarigo table: 1\r\n# name: Study\r\n# source: Experience\r\n# units: per 1,000\r\n# between rows: step\r\n# past last row: hold\r\n# past last column: hold\r\n# other note\r\npolicy_year,rate\r\n1,0.07\r\n")
	path := filepath.Join(t.TempDir(), "study.csv")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	g := readTableGrid(path)
	if g.Error != "" || g.Metadata.Name != "Study" || g.Metadata.Source != "Experience" || g.Metadata.Units != "per 1,000" {
		t.Fatalf("the file's metadata: %+v", g)
	}
	out, err := writeTableCSV(orig, g.Header, g.Rows, &g.Metadata)
	if err != nil || !bytes.Equal(out, orig) {
		t.Fatalf("the untouched file changed: %q, %v", out, err)
	}
	g.Metadata.Between = "interpolate"
	out, err = writeTableCSV(orig, g.Header, g.Rows, &g.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	m, err := yamlx.ReadTableMetadata(bytes.NewReader(out))
	if err != nil || m != g.Metadata {
		t.Fatalf("metadata read back as %+v, %v", m, err)
	}
	for _, text := range []string{"\ufeff# Source: Original source, as supplied\r\n", "# other note\r\n", "policy_year,rate\r\n1,0.07\r\n"} {
		if !bytes.Contains(out, []byte(text)) {
			t.Errorf("the update changed the surrounding file: %q (missing %q)", out, text)
		}
	}
}

// XL1a: a prescribed table's line is one of the header lines the writer
// replaces, so an edit of the table's settings writes it once.
func TestTableWriterKeepsPrescribedOnce(t *testing.T) {
	orig := []byte("# note\n# actuarigo table: 1\n# name: Table K\n# source: NAIC\n# prescribed: yes\nscale,rating,pbr_rating\nmoodys,Aaa,1\n")
	m, err := yamlx.ReadTableMetadata(bytes.NewReader(orig))
	if err != nil || !m.Prescribed {
		t.Fatalf("%+v, %v", m, err)
	}
	m.Kind = yamlx.TableKindAsset
	out, err := writeTableCSV(orig, []string{"scale", "rating", "pbr_rating"}, [][]string{{"moodys", "Aaa", "1"}}, &m)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(out, []byte("# prescribed: yes\n")); n != 1 || !bytes.Contains(out, []byte("# kind: asset\n")) || !bytes.HasPrefix(out, []byte("# note\n")) {
		t.Errorf("written (%d prescribed lines):\n%s", n, out)
	}
}

// TestTableInput: what each kind of input's table may be.
func TestTableInput(t *testing.T) {
	cases := []struct {
		key               string
		format, def, list string
		writable          bool
		has, interp       string
	}{
		{"lapse.rates_by_policy_year", "list", "policy_year", "policy_year", true, "attained_age", "attained_age"},
		{"universal_life.coi.table", "generic", "", "", true, "", ""},
		{"mortality.table", "generic", "", "", true, "", ""},
		{"account_value.contract.glwb.withdrawal_pct_table", "generic", "attained_age", "", true, "attained_age", ""},
		{"universal_life.surrender_charge_per_1000.table", "generic", "issue_age", "", true, "policy_year", ""},
		{"treaty.rates", "generic", "", "", true, "", ""},
		{"lapse.rates_table", "generic", "policy_year", "", true, "policy_year", "attained_age"},
	}
	for _, c := range cases {
		in := inputOf(c.key, false, "")
		if in.Format != c.format || in.Default != c.def || in.ListIndex != c.list || in.Writable != c.writable {
			t.Errorf("%s: %+v", c.key, in)
		}
		if c.has != "" && !slices.Contains(in.Indexes, c.has) {
			t.Errorf("%s: indexes %v lack %s", c.key, in.Indexes, c.has)
		}
		if c.interp != "" && !slices.Contains(in.Interpolate, c.interp) {
			t.Errorf("%s: interpolate %v lack %s", c.key, in.Interpolate, c.interp)
		}
		if !in.Writable && in.ReadOnly == "" {
			t.Errorf("%s: read only with no reason", c.key)
		}
	}
	for key, want := range map[string]struct {
		indexes []string
		cols    string
		outside map[string]string
	}{
		"premium.rate_table":                                   {[]string{"issue_age", "policy_year"}, "policy_year", map[string]string{"issue_age": "stop"}},
		"universal_life.surrender_charge_per_1000.table":       {[]string{"issue_age", "policy_year"}, "policy_year", map[string]string{"issue_age": "stop", "policy_year": "zero"}},
		"dividends.scale.table":                                {[]string{"issue_age", "policy_year"}, "policy_year", map[string]string{"issue_age": "stop", "policy_year": "stop"}},
		"universal_life.corridor":                              {[]string{"attained_age"}, "policy_year", nil},
		"dividends.bonus.cash_value_rate.table":                {[]string{"years_to_maturity", "attained_age"}, "attained_age", nil},
		"dividends.interest_adjustment.base.net_premium.table": {[]string{"issue_age"}, "policy_year", map[string]string{"issue_age": "stop"}},
		"mortality.improvement.scale":                          {[]string{"attained_age", "calendar_year"}, "calendar_year", nil},
	} {
		in := inputOf(key, false, "")
		indexes := slices.Clone(want.indexes)
		if key != "mortality.improvement.scale" {
			for _, axis := range assumptions.PolicyTableIndexes() {
				if !slices.Contains(indexes, axis) {
					indexes = append(indexes, axis)
				}
			}
		}
		var interpolates []string
		for _, axis := range indexes {
			if axis == assumptions.IndexAttainedAge || axis == assumptions.IndexIssueAge {
				interpolates = append(interpolates, axis)
			}
		}
		if in.Format != "generic" || !in.Generic || !slices.Equal(in.Indexes, assumptions.PolicyTableIndexes()) || in.Default != indexes[0] || in.Columns0 != want.cols || !slices.Equal(in.Interpolate, interpolates) || in.Value != "rate" || !maps.Equal(in.Outside, want.outside) {
			t.Errorf("%s: %+v", key, in)
		}
	}
	if in := inputOf("mortality.improvement.scale", false, ""); !slices.Equal(in.KeyColumns, []string{"sex"}) {
		t.Errorf("the improvement scale varies by sex only: %+v", in)
	}
	// The dedicated list forms: inline in their own form, their shape fixed.
	for key, want := range map[string][2]string{
		"post_level_term.art_premium_per_1000":                      {"attained_age", "art"},
		"universal_life.secondary_guarantees[].coi_by_attained_age": {"attained_age", "art"},
		"dividends.scale_scalar_by_calendar_year":                   {"calendar_year", "map"},
		"account_value.contract.glwb.withdrawal_pct_by_age":         {"attained_age", "steps"},
		"lapse.rates_by_policy_year":                                {"policy_year", "years"},
	} {
		in := inputOf(key, false, "")
		if in.Format != "list" || in.ListIndex != want[0] || in.ListForm != want[1] || in.Generic != (want[1] == "years") {
			t.Errorf("%s: %+v", key, in)
		}
	}
	if in := inputOf("defaults.scalar_by_projection_year", true, ""); in.ListForm != "years" || in.ListIndex != "projection_year" || in.Generic {
		t.Errorf("defaults.scalar_by_projection_year: %+v", in)
	}
	if in := inputOf("prepayment.cpr", true, "cml"); in.ListForm != "years" || in.ListIndex != "loan_age" || in.ListStart != 0 || !in.Generic {
		t.Errorf("prepayment.cpr: %+v", in)
	}
	if in := inputOf("defaults.scalar_by_projection_year", true, ""); !in.OwnOnly {
		t.Errorf("defaults.scalar_by_projection_year takes no table file: %+v", in)
	}
	// TB3: a list by policy year from year 2 opens at year 2; a list a
	// widget draws inside a block or an item, and one by post-level year,
	// open inline, their shape their own.
	if in := inputOf("commissions.items[1].rate_by_policy_year", false, ""); in.ListForm != "years" || in.ListIndex != assumptions.IndexPolicyYear {
		t.Errorf("a commission item's rates by policy year: %+v", in)
	}
	for key, want := range map[string]string{
		"account_value.contract.glwb[1].utilization_by_policy_year":          "policy_year",
		"fixed_indexed_annuity.index_strategies[0].cap_by_policy_year":       "policy_year",
		"nonforfeiture.cash_value.greatest_of[1].pct_of_face.by_policy_year": "policy_year",
		"post_level_term.flat_multiple":                                      "post_level_year",
	} {
		in := inputOf(key, false, "")
		if in.Format != "list" || in.ListForm != "years" || in.ListIndex != want || in.ListStart != 1 || in.Generic || in.OwnOnly != (want == "post_level_year") {
			t.Errorf("%s: %+v", key, in)
		}
	}
	// An asset class key on a bond class: years to maturity, interpolated.
	in := inputOf("investment_expense", true, "bonds")
	if in.Format != "generic" || in.Value != "value" || in.Default != "years_to_maturity" || !slices.Contains(in.Interpolate, "years_to_maturity") || !slices.Equal(in.Indexes, assumptions.HoldingIndexes) {
		t.Errorf("investment_expense on bonds: %+v", in)
	}
}

// TestShapeWords: a table's shape in words.
func TestShapeWords(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"sex,issue_age,dur1,dur2,ultimate\nM,0,0.1,0.2,0.3\nM,120,0.1,0.2,0.3\n":      "Rows: issue age 0–120 · Columns: duration 1–2, then ultimate · Varies by sex",
		"plan_code,attained_age,calendar_year,rate\nUL,40,2026,0.1\nUL,60,2030,0.2\n": "Rows: attained age 40–60 · Columns: calendar year 2026–2030 · Varies by plan code",
		"issue_age,rate\n25,0.4\n70,1.2\n":                                            "Rows: issue age 25–70",
	}
	i := 0
	for body, want := range cases {
		i++
		p := filepath.Join(dir, "t"+string(rune('0'+i))+".csv")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := shapeWords(readTableGrid(p), ""); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

// XL2b (P2): the provenance lines are header lines the writer replaces, so
// a save of the table page keeps them, once each.
func TestTableWriterKeepsProvenance(t *testing.T) {
	sum := strings.Repeat("0f", 32)
	orig := []byte("# actuarigo table: 1\n# name: Lapse\n# source: Q3\n# workbook: Q3 assumptions.xlsx\n# imported: 2026-11-30\n# imported values: " + sum + "\npolicy_year,rate\n1,0.05\n")
	m, err := yamlx.ReadTableMetadata(bytes.NewReader(orig))
	if err != nil || m.Workbook == "" {
		t.Fatalf("%+v, %v", m, err)
	}
	m.Kind = yamlx.TableKindLapse
	out, err := writeTableCSV(orig, []string{"policy_year", "rate"}, [][]string{{"1", "0.06"}}, &m)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"# workbook: Q3 assumptions.xlsx\n", "# imported: 2026-11-30\n", "# imported values: " + sum + "\n"} {
		if n := bytes.Count(out, []byte(line)); n != 1 {
			t.Errorf("%q written %d times:\n%s", line, n, out)
		}
	}
}

func TestStrategyTableUnits(t *testing.T) {
	for _, product := range []string{"fixed_indexed_annuity", "indexed_universal_life"} {
		for _, field := range []string{"cap", "participation", "trigger_rate", "credit", "monthly_cap", "credit_multiplier"} {
			key := product + ".strategies[1]." + field + "_by_policy_year"
			want := yamlx.TableUnitRate
			if field == "participation" || field == "credit_multiplier" {
				want = yamlx.TableUnitMultiple
			}
			if got := inputOf(key, false, "").Units; got != want {
				t.Errorf("%s units %q, want %q", key, got, want)
			}
		}
	}
}
