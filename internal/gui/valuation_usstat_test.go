package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// usStatServer is a server on a copy of the two-entity US statutory
// fixture (testdata/reporting/us_stat_two_entities: valuations a_stat and
// b_stat), and the fixture's folder in the copy.
func usStatServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "testdata", "tables"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, filepath.Join(root, "testdata/reporting/us_stat_two_entities")
}

// doJSON calls the server and decodes its answer into out: the status.
func doJSON(t *testing.T, s *Server, method, path string, body any, out *map[string]any) int {
	t.Helper()
	r := s.call(method, path, body)
	_ = json.Unmarshal(r.Body.Bytes(), out)
	return r.Code
}

// usStatPage is GET /api/valuation for name.
func usStatPage(t *testing.T, s *Server, name string) map[string]any {
	t.Helper()
	page := map[string]any{}
	if code := doJSON(t, s, http.MethodGet, "/api/valuation?name="+name, nil, &page); code != http.StatusOK {
		t.Fatalf("GET %s: %d %v", name, code, page)
	}
	return page
}

// usStatRows are the page's rows of input (a subpage's too) with the
// headings of their groups.
func usStatRows(page map[string]any, input string) (rows []map[string]any, headings []string) {
	for _, sec := range page["sections"].([]any) {
		groups := sec.(map[string]any)["groups"].([]any)
		subs, _ := sec.(map[string]any)["subs"].([]any)
		for _, sub := range subs {
			groups = append(groups, sub.(map[string]any)["groups"].([]any)...)
		}
		for _, g := range groups {
			for _, r := range g.(map[string]any)["rows"].([]any) {
				if row := r.(map[string]any); row["input"] == input {
					rows = append(rows, row)
					headings = append(headings, g.(map[string]any)["heading"].(string))
				}
			}
		}
	}
	return rows, headings
}

// A US statutory valuation's page (UP1a): Results, the Analysis of change (CL1b), Covered business,
// Methodology, Liabilities, Assets, Reinvestment, Scenarios and rates, no
// Capital; every row of the placement table on its section (or subpage),
// with its words, the groups drawn per legal entity headed by the
// entity's name, a close's groups by its date; each plain row saying its
// saved value in words; the basis's note; the subtitles declared for the
// basis.
func TestUSStatValuationPlaced(t *testing.T) {
	s, _ := usStatServer(t)
	page := usStatPage(t, s, "a_stat")
	var ids []string
	sections := map[string]map[string]any{}
	for _, sec := range page["sections"].([]any) {
		m := sec.(map[string]any)
		ids = append(ids, m["id"].(string))
		sections[m["id"].(string)] = m
	}
	if want := []string{"results", "change", "covered", "methodology", "liabilities", "assets", "reinvestment", "scenarios"}; !slices.Equal(ids, want) {
		t.Fatalf("sections %v, want %v", ids, want)
	}
	if page["note"] != yamlx.UnvettedNote {
		t.Errorf("the basis's note: %q", page["note"])
	}
	for sec, want := range map[string]string{
		"liabilities":  "Legacy formula reserves are each product's own. The inputs here are VM-20's.",
		"assets":       "What VM-20's projections assume about the assets a block holds at the valuation date.",
		"reinvestment": "What VM-20's projections buy with a block's cash, and at what spread.",
		"scenarios":    "The scenarios and curves for the current close, 2026-01-31. A new close gets its own.",
	} {
		if got := sections[sec]["subtitle"]; got != want {
			t.Errorf("%s's subtitle %q, want %q", sec, got, want)
		}
	}
	date := page["date"].(string)
	for _, h := range valuationHomesFor("us_stat") {
		id := homeID(h)
		rows, headings := usStatRows(page, id)
		if h.Expand != nil {
			if len(rows) != 0 {
				t.Errorf("model with no named indices shows %v", rows)
			}
			continue
		}
		heading := h.Group
		if h.GroupPer != "" {
			heading = "Company A · " + h.Group // entity a
		}
		if h.PerClose || h.AtDate {
			heading += " at " + date
		}
		if len(rows) != 1 || headings[0] != heading {
			t.Errorf("%s: %d rows, under %v, want one under %q", id, len(rows), headings, heading)
			continue
		}
		r := rows[0]
		small := h.Small
		if strings.Contains(small, "%s") {
			small = fmt.Sprintf(small, date)
		}
		got, _ := r["small"].(string)
		if h.Kind == vkDatedScenarios {
			// (UP2e) A dated scenario file's words follow its small print.
			got, _, _ = strings.Cut(got, " · ")
		}
		if r["label"] != h.Label && h.Label != "" || got != small {
			t.Errorf("%s: label %q small %v, want %q and %q", id, r["label"], r["small"], h.Label, small)
		}
		if h.Plain != (r["plain"] == true) {
			t.Errorf("%s: plain %v", id, r["plain"])
		}
	}
	// The subpages and their titles (UP2b: the products' reserve bases).
	var subs []string
	for _, x := range sections["liabilities"]["subs"].([]any) {
		subs = append(subs, x.(map[string]any)["title"].(string))
	}
	if want := []string{"Reserve basis", "Exclusion test groups", "Stochastic reserve aggregation", "Amounts by group"}; !slices.Equal(subs, want) {
		t.Errorf("Liabilities' subpages %v, want %v", subs, want)
	}
	// What the plain rows say: the fixture's values, in words.
	for input, want := range map[string]string{
		"setting:elections=vm20_early": "Off",
		"setting:elections=vm22_early": "Not available in this version",
	} {
		rows, _ := usStatRows(page, input)
		if len(rows) != 1 || rows[0]["words"] != want {
			t.Errorf("%s says %v, want %q", input, rows, want)
		}
	}
	// Entity b is another valuation's: no group of its own here.
	if rows, _ := usStatRows(page, "setting:elections=vm20_early"); len(rows) != 1 || rows[0]["member"] != "a" {
		t.Errorf("the elections' rows: %v", rows)
	}
}

// A key under the valuation file's own block saves through the valuation's
// file as a top-level key does (UP1a §1.1): the starting year written at
// its dotted path, the other valuation's file untouched; a row whose place
// is not saved yet (a close's scenario set) refuses, nothing written.
func TestUSStatBlockKeySaves(t *testing.T) {
	s, dir := usStatServer(t)
	aFile, bFile := filepath.Join(dir, "a", "valuation.yaml"), filepath.Join(dir, "b", "valuation.yaml")
	bBefore, _ := os.ReadFile(bFile)
	var page map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"block:us_stat.vm20.npr_rates.seed.year": "2021"}}, &page); code == http.StatusOK {
		t.Fatalf("a part of a line is no row: saved")
	}
	// The line's row is the seed; a part of it is saved under its key by
	// the page spec drawing the line (UP2b). A whole key's row saves here:
	// the asset split's driver.
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"block:us_stat.asset_split.driver": "specified"}}, &page); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, page)
	}
	raw, _ := os.ReadFile(aFile)
	if !bytes.Contains(raw, []byte("asset_split:")) || !bytes.Contains(raw, []byte("driver: specified")) || !bytes.Contains(raw, []byte("npr_rates: {series: ../../../us_stat/moodys_june30.csv")) {
		t.Fatalf("the valuation's file after the save:\n%s", raw)
	}
	if rows, _ := usStatRows(page, "block:us_stat.asset_split.driver"); len(rows) != 1 || rows[0]["value"] != "specified" {
		t.Errorf("the driver after the save: %v", rows)
	}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"block:us_stat.asset_split.shares.legacy": "0.4"}}, &page); code != http.StatusOK {
		t.Fatalf("save a share: %d %v", code, page)
	}
	if raw, _ = os.ReadFile(aFile); !bytes.Contains(raw, []byte("legacy: 0.4")) {
		t.Fatalf("the share after the save:\n%s", raw)
	}
	// A two-way choice the file holds as a yes or no is written as one.
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"block:us_stat.vm20.elections.alt_strategy_demonstrated": "true"}}, &page); code != http.StatusOK {
		t.Fatalf("save the alternative strategy: %d %v", code, page)
	}
	if raw, _ = os.ReadFile(aFile); !bytes.Contains(raw, []byte("alt_strategy_demonstrated: true")) {
		t.Fatalf("the alternative strategy after the save:\n%s", raw)
	}
	before, _ := os.ReadFile(aFile)
	// (UP2e) A close's scenario file that cannot be found: refused alone.
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"market:shock_sets.vm20_stochastic": "x.csv"}}, &page); code != http.StatusOK || len(page["refused"].([]any)) != 1 {
		t.Errorf("a scenario file that cannot be found: %d %v", code, page["refused"])
	}
	if after, _ := os.ReadFile(aFile); !bytes.Equal(before, after) {
		t.Error("a refused save wrote the valuation's file")
	}
	if after, _ := os.ReadFile(bFile); !bytes.Equal(bBefore, after) {
		t.Error("the other valuation's file changed")
	}
}

// Each place beside the frame's own (valuationPlaces) is some row's place
// on a basis's page: no entry is left over from a row that went.
func TestValuationPlacesUsed(t *testing.T) {
	used := map[string]bool{}
	for _, h := range valuationHomes {
		if _, ok := valuationPlaces[homeID(h)]; ok {
			used[homeID(h)] = true
		} else if _, ok := valuationPlaces[h.In+"/"+h.Kind]; ok {
			used[h.In+"/"+h.Kind] = true
		} else if _, ok := valuationPlaces[h.In]; ok {
			used[h.In] = true
		}
	}
	for k := range valuationPlaces {
		if !used[k] {
			t.Errorf("place %q is no row's", k)
		}
	}
}

// usStatPlacement is UP_overview's placement table for US statutory,
// copied here by hand (test only) so a row dropped from valuationHomes or
// mistyped there fails, read-only and words-only rows included: section,
// subpage, group, label, small print (a line's text for a line), blank.
// The subpages' rows' labels are UP1a's own words for the table the
// overview describes beneath it.
var usStatPlacement = [][6]string{
	{"scenarios", "", "Option pricing", "Risk-free rate", "Prices the indexed credit above the floor in the net premium reserve.", "The floor reserve with no option cost"},
	{"covered", "", "elections", "Value 2017 to 2019 issues under VM-20", "Off: those issues stay on legacy formula reserves", "Off"},
	{"covered", "", "elections", "Value 2026 to 2028 annuity issues under VM-22", "VM-22 is not available in this version. Those issues stay on legacy formula reserves.", ""},
	{"covered", "", "records by reserve method", "Records by reserve method", "Counts of records at %s, not amounts. Nothing is entered here.", ""},
	// UP2b: the products listed on a subpage of their own, whose row on
	// Liabilities (valuationSubs) carries these words.
	{"liabilities", "legacy_products", "Legacy formula reserves", "Reserve basis", "Each product's own, set in its Valuation settings. Nothing is entered here.", ""},
	{"liabilities", "", "VM-20 net premium reserve", "Moody's monthly average yields", "The published series the interest rate is set from", "The net premium reserve is not calculated"},
	{"liabilities", "", "VM-20 net premium reserve", "Starting interest rates", "The rates in force in the starting year, by length of the guarantee", "Year blank: the net premium reserve is not calculated. A rate blank: 0"},
	{"liabilities", "", "VM-20 prudent estimate", "Prudent-estimate assumptions", "Mortality grading and lapse and expense margins. One of the model's sensitivities.", "No margins: each product's own assumptions"},
	// UP2c: each test's small print describes what the engine does if it
	// does not run the test. The opening line is the subpage's subtitle.
	{"liabilities", "exclusion_groups", "Tests", "Stochastic exclusion ratio test", "Not run: each group not certified as passing it has its stochastic and deterministic reserves calculated", "Run"},
	{"liabilities", "exclusion_groups", "Tests", "Deterministic exclusion test", "Not run: each group not certified as passing it has its deterministic reserve calculated", "Run"},
	{"liabilities", "exclusion_groups", "Groups", "Business tested together", "", "Each reserving category in each block"},
	{"liabilities", "exclusion_groups", "Groups", "Stochastic exclusion ratio test", "", "Run"},
	{"liabilities", "exclusion_groups", "Groups", "Deterministic exclusion test", "", "Run"},
	{"liabilities", "exclusion_groups", "Groups", "Secondary guarantee", "", "Material"},
	{"liabilities", "aggregation", "Sets of blocks", "Blocks calculated together", "", "Each block alone"},
	{"liabilities", "amounts", "Groups", "Additional amount for the stochastic reserve", "", "None: 0"},
	{"liabilities", "amounts", "Groups", "Allocated PIMR", "", "None: 0"},
	{"assets", "", "Default costs", "Baseline default costs, NAIC Table A", "Published each quarter", "That part of the default cost is zero"},
	{"assets", "", "Default costs", "Spreads the default cost reads", "NAIC Tables F and G and Tables H and I, entered on Reinvestment", ""},
	{"assets", "", "Default costs", "", "The maximum net spread adjustment factors (Table K) are the program's.", ""},
	{"assets", "", "Starting assets", "Split between reserve methods", "How a block's starting assets are divided between its legacy and VM-20 records", "By statutory reserve"},
	{"assets", "", "Starting assets", "Share for legacy formula reserves", "In proportion", "A method given none has none"},
	{"assets", "", "Starting assets", "Share for VM-20", "In proportion", "A method given none has none"},
	{"assets", "", "Starting assets", "Curve for the starting asset split", "Set in Scenarios and rates. While it is blank, the split falls back to statutory reserve.", ""}, // UP2d §2.3
	{"reinvestment", "", "Spreads", "Current spreads, NAIC Tables F and G", "Published each quarter", "Each block's own spreads; the default cost's spread part is zero"},
	{"reinvestment", "", "Spreads", "Long-term spreads, NAIC Tables H and I", "Published each quarter", "Each block's own spreads; the default cost's spread part is zero"},
	{"reinvestment", "", "Strategy", "Company strategy", "Each block's own, set in Structure › Entities", ""},
	{"reinvestment", "", "Strategy", "Alternative investment strategy", "The prescribed alternative buys public non-callable corporate bonds, half A and half AA, at the company strategy's weighted average life", "Run both and hold the larger"},
	{"scenarios", "", "Scenarios", "Exclusion test scenarios", "The 16 prescribed scenarios", "The stochastic exclusion ratio test is not calculated"},
	{"scenarios", "", "Scenarios", "Deterministic reserve scenario", "Scenario 12. Usually in the exclusion test file.", "The deterministic reserve is not calculated"},
	{"scenarios", "", "Scenarios", "Stochastic scenarios", "The prescribed stochastic set", "The stochastic reserve is not calculated"},
	{"scenarios", "", "Indices", "Index", vm20IndexHint, vm20IndexBlank},
	{"scenarios", "", "Curves", "Curve for the starting asset split", "", "The split falls back to statutory reserve"},
	// The valuation's index scenarios (owner, 2026-12-13), every basis's.
	{"scenarios", "", "Scenarios", "Index scenarios", textIndexHelp, textIndexBlank},
}

// The US statutory rows are the placement table's, word for word, none
// dropped and none added. Liabilities has the declared subpages and
// their row labels, small print and subtitles.
func TestUSStatPlacementWords(t *testing.T) {
	var got [][6]string
	for _, h := range valuationHomes {
		if h.Basis != "us_stat" {
			continue
		}
		small := h.Small
		if h.Kind == vkLine {
			small = h.Note
		}
		got = append(got, [6]string{h.Section, h.Sub, h.Group, h.Label, small, h.Blank})
	}
	for _, w := range usStatPlacement {
		if !slices.Contains(got, w) {
			t.Errorf("not placed as the overview words it: %q", w)
		}
	}
	for _, g := range got {
		if !slices.Contains(usStatPlacement, g) {
			t.Errorf("a row the overview does not have, or worded otherwise: %q", g)
		}
	}
	var subs [][5]string
	for _, s := range valuationSubsFor("us_stat") {
		subs = append(subs, [5]string{s.Section, s.Group, s.Label, s.Small, s.Subtitle})
	}
	want := [][5]string{
		{"liabilities", "Legacy formula reserves", "Reserve basis", "Each product's own, set in its Valuation settings. Nothing is entered here.", ""},
		{"liabilities", "VM-20 groups", "Exclusion test groups", "The business each test is run on", "Nothing needs entering here. Left alone, each reserving category in each block is tested on its own and both tests run."},
		{"liabilities", "VM-20 groups", "Stochastic reserve aggregation", "Blocks whose stochastic reserve is calculated together", ""},
		{"liabilities", "VM-20 groups", "Amounts by group", "Additional amount for the stochastic reserve and allocated PIMR", ""},
	}
	if !slices.Equal(subs, want) {
		t.Errorf("Liabilities' subpages %q, want %q", subs, want)
	}
}
