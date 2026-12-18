package gui

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// UP2b's model sensitivities: the fixture's prudent estimate and the term
// line's margins alone, beside the run file (the Sensitivities page's
// default file).
const up2bSensitivities = `format_version: 2
sensitivities:
  - name: prudent_estimate
    lines:
      a_term: testdata/reporting/vm20/pe_term.yaml
      a_wl: testdata/sens/whole_life_lapse_down_20.yaml
  - name: term_margins
    lines:
      a_term: testdata/reporting/vm20/pe_term.yaml
`

// up2bServer is usStatServer with the model's sensitivities file.
func up2bServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	s, dir := usStatServer(t)
	sens := filepath.Join(dir, "../../..", "sensitivities.yaml")
	if err := os.WriteFile(sens, []byte(up2bSensitivities), 0o644); err != nil {
		t.Fatal(err)
	}
	return s, dir, filepath.Clean(sens)
}

// up2bRow is the page's one row of input.
func up2bRow(t *testing.T, page map[string]any, input string) map[string]any {
	t.Helper()
	rows, _ := usStatRows(page, input)
	if len(rows) != 1 {
		t.Fatalf("%s: %d rows", input, len(rows))
	}
	return rows[0]
}

// UP2b §1, §2.1, §3: Liabilities as the server sends it on the two-entity
// fixture: Legacy formula reserves first, its row the count of the
// valuation's products opening their subpage, each product with its
// reserve basis in words and the way to its Valuation settings; the Moody's
// series the standard table field with the last year it holds as its unit;
// the starting rates one line of four cells; the prudent estimate the
// model's sensitivities by name, None first, the fixture's chosen; the
// three VM-20 groups' rows each the server's line of what is set.
func TestUP2bLiabilitiesPage(t *testing.T) {
	s, _, _ := up2bServer(t)
	page := usStatPage(t, s, "a_stat")
	var liab map[string]any
	for _, sec := range page["sections"].([]any) {
		if m := sec.(map[string]any); m["id"] == vsecLiabilities {
			liab = m
		}
	}
	var heads []string
	for _, g := range liab["groups"].([]any) {
		heads = append(heads, g.(map[string]any)["heading"].(string))
	}
	if want := []string{"Legacy formula reserves", "VM-20 net premium reserve", "VM-20 prudent estimate", "VM-20 groups"}; !slices.Equal(heads, want) {
		t.Errorf("Liabilities' groups %q, want %q", heads, want)
	}
	if r := up2bRow(t, page, "sub:"+subLegacyProducts); r["value"] != "3 products" || r["label"] != "Reserve basis" {
		t.Errorf("Reserve basis' row: %v", r)
	}
	products := up2bRow(t, page, "computed:legacy_products")
	var said []string
	for _, m := range products["members"].([]any) {
		x := m.(map[string]any)
		said = append(said, x["name"].(string)+": "+x["value"].(string))
	}
	if len(said) != 3 || !strings.HasPrefix(said[0], "a_term: US statutory (") || !strings.HasSuffix(said[0], "; unvetted)") || said[1] != "a_ulsg: "+textNoReserveBasis || said[2] != "a_wl: "+textNoReserveBasis {
		t.Errorf("the products: %q", said)
	}
	if l := products["links"].(map[string]any); l["a_term"] != "#/product/a_term/valuation" {
		t.Errorf("a product's link: %v", l)
	}
	series := up2bRow(t, page, "block:us_stat.vm20.npr_rates.series")
	if series["plain"] == true || series["kind"] != vkTable || series["table_shape"] != tableAverages || series["value"] != "../../../us_stat/moodys_june30.csv" || series["unit"] != "through 2025" {
		t.Errorf("the Moody's series: %v", series)
	}
	seed := up2bRow(t, page, "block:us_stat.vm20.npr_rates.seed")
	var cells []string
	for _, m := range seed["members"].([]any) {
		x := m.(map[string]any)
		cells = append(cells, x["label"].(string)+"="+fmt.Sprint(x["value"])+"|"+x["blank"].(string))
	}
	if want := []string{"Starting year=2020|not calculated", "10 years or less=0.035|0", "Over 10, up to 20 years=0.035|0", "Over 20 years=0.0325|0"}; !slices.Equal(cells, want) {
		t.Errorf("the starting rates: %q", cells)
	}
	pe := up2bRow(t, page, "block:us_stat.vm20.prudent_estimate")
	var opts []string
	for _, o := range pe["options"].([]any) {
		opts = append(opts, o.(map[string]any)["label"].(string))
	}
	if pe["value"] != "prudent_estimate@pe.yaml" || !slices.Equal(opts, []string{"No margins: each product's own assumptions", "prudent_estimate", "term_margins", "prudent_estimate · pe"}) || pe["links"].(map[string]any)["term_margins"] != "#/sensitivity/term_margins" {
		t.Errorf("the prudent estimate: %v", pe)
	}
	for sub, want := range map[string]string{subExclusionGroups: textGroupsBlank, subAggregation: "a_ulsg with a_wl", subAmounts: "None"} {
		if r := up2bRow(t, page, "sub:"+sub); r["value"] != want {
			t.Errorf("%s's row says %v, want %q", sub, r["value"], want)
		}
	}
}

// UP2b §1.2, §1.1, §2: Liabilities' saves. A starting rate cell saves under
// its key, a rate of 1 or more is refused as a percent; the series is
// cleared, and a table of another shape is refused in words; the prudent
// estimate is saved by name with the model's sensitivities file, a name the
// model has not refused, and a sensitivity removed from the model after it
// was picked shows None with one line beneath; the Sensitivities page says
// which valuation uses it.
func TestUP2bLiabilitiesSaves(t *testing.T) {
	s, dir, sens := up2bServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	save := func(values, members map[string]any) map[string]any {
		t.Helper()
		var page map[string]any
		if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": values, "members": members}, &page); code != http.StatusOK {
			t.Fatalf("save %v %v: %d %v", values, members, code, page)
		}
		return page
	}
	refused := func(page map[string]any) string {
		var out []string
		for _, r := range asList(page["refused"]) {
			out = append(out, r.(map[string]any)["text"].(string))
		}
		return strings.Join(out, " | ")
	}
	text := func() string {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// The starting year and a rate.
	page := save(nil, map[string]any{"block:us_stat.vm20.npr_rates.seed": map[string]any{"year": "2021", "gt20": "0.03"}})
	if got := text(); !strings.Contains(got, "year: 2021") || !strings.Contains(got, "gt20: 0.03\n") || refused(page) != "" {
		t.Fatalf("the starting rates after the save (%s):\n%s", refused(page), got)
	}
	before := text()
	page = save(nil, map[string]any{"block:us_stat.vm20.npr_rates.seed": map[string]any{"le10": "3.5"}})
	if got := refused(page); !strings.Contains(got, "10 years or less: 3.5 looks like a percent; rates are decimals, 0.035 for 3.5%.") || text() != before {
		t.Errorf("a percent: refused %q", got)
	}
	// The series: a table of another shape refused, then cleared.
	page = save(map[string]any{"block:us_stat.vm20.npr_rates.series": "../naic/2026-01-31/table_a.csv"}, nil)
	if got := refused(page); !strings.Contains(got, "table_a.csv is not a table of") || text() != before {
		t.Errorf("a table of another shape: refused %q", got)
	}
	page = save(map[string]any{"block:us_stat.vm20.npr_rates.series": nil}, nil)
	if r := up2bRow(t, page, "block:us_stat.vm20.npr_rates.series"); r["small"] != "Blank: the net premium reserve is not calculated" {
		t.Errorf("the blank series' small print: %v", r["small"])
	}
	if strings.Contains(text(), "moodys_june30") || up2bRow(t, page, "block:us_stat.vm20.npr_rates.series")["unit"] != nil {
		t.Errorf("the series not cleared:\n%s", text())
	}
	// The prudent estimate, by name; a name the model has not refused.
	page = save(map[string]any{"block:us_stat.vm20.prudent_estimate": "term_margins"}, nil)
	if got := text(); !strings.Contains(got, "sensitivity: term_margins") || !strings.Contains(got, "file: ../../../../sensitivities.yaml") || strings.Contains(got, "pe.yaml") {
		t.Fatalf("the prudent estimate after the save:\n%s", got)
	}
	if v := up2bRow(t, page, "block:us_stat.vm20.prudent_estimate")["value"]; v != "term_margins" {
		t.Errorf("the prudent estimate reads %v", v)
	}
	before = text()
	if page = save(map[string]any{"block:us_stat.vm20.prudent_estimate": "nope"}, nil); !strings.Contains(refused(page), `The model has no sensitivity "nope".`) || text() != before {
		t.Errorf("an unknown sensitivity: %q", refused(page))
	}
	// The Sensitivities page says the valuation uses it; not the other.
	var changes map[string]any
	if code := doJSON(t, s, http.MethodGet, "/api/sensitivities/changes?name=term_margins&path="+url.QueryEscape(sens), nil, &changes); code != http.StatusOK {
		t.Fatalf("changes: %d %v", code, changes)
	}
	if u := asList(changes["used_by"]); len(u) != 1 || u[0].(map[string]any)["text"] != "Used by the valuation a_stat as its prudent estimate" || u[0].(map[string]any)["href"] != "#/valuation/a_stat/liabilities" {
		t.Errorf("term_margins' read-back: %v", changes["used_by"])
	}
	if code := doJSON(t, s, http.MethodGet, "/api/sensitivities/changes?name=prudent_estimate&path="+url.QueryEscape(sens), nil, &changes); code != http.StatusOK || len(asList(changes["used_by"])) != 0 {
		t.Errorf("prudent_estimate's read-back: %v", changes["used_by"])
	}
	// Removed from the model after it was picked: None, one line beneath.
	raw, _ := os.ReadFile(sens)
	if err := os.WriteFile(sens, bytes.Replace(raw, []byte("term_margins"), []byte("term_only"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	pe := up2bRow(t, usStatPage(t, s, "a_stat"), "block:us_stat.vm20.prudent_estimate")
	if pe["value"] != "" || pe["note"] != `The sensitivity "term_margins" is no longer in the model.` {
		t.Errorf("a removed sensitivity: %v", pe)
	}
	// None: the key goes.
	save(map[string]any{"block:us_stat.vm20.prudent_estimate": nil}, nil)
	if strings.Contains(text(), "prudent_estimate") {
		t.Errorf("None left the key:\n%s", text())
	}
}
