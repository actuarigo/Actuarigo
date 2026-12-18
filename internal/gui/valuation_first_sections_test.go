package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// valuationPageSectionOf is the page's section id, nil for none.
func valuationPageSectionOf(page map[string]any, id string) map[string]any {
	for _, sec := range page["sections"].([]any) {
		if s := sec.(map[string]any); s["id"] == id {
			return s
		}
	}
	return nil
}

// valuationMembers are a row's members by name.
func valuationMembers(row map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, m := range row["members"].([]any) {
		mm := m.(map[string]any)
		out[mm["name"].(string)] = mm
	}
	return out
}

// Covered business, Methodology and Liabilities on the EBS fixture (VP2b):
// the entity ticked with its blocks; the current close's date with New
// close… and the horizon's blank in its small print; each block's method
// with Standalone or Pooled beneath it, the lapse cost row counting the
// scenario-based blocks and its subpage listing only those.
func TestValuationFirstSections(t *testing.T) {
	s, _ := valuationServer(t, false)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	ents := valuationRowOf(page, "file:entities")
	re := valuationMembers(ents)["reinsurer_a"]
	if re["covered"] != true || re["small"] != nil {
		t.Fatalf("the entity: %v", re)
	}
	var blocks []string
	for _, b := range re["blocks"].([]any) {
		bb := b.(map[string]any)
		blocks = append(blocks, bb["name"].(string)+"|"+bb["kind"].(string)+"|"+bb["products"].(string)+"|"+bb["href"].(string))
	}
	if want := []string{"deal_7|Standalone|2 products|#/structure/entities", "general|Pooled|2 products|#/structure/entities"}; !slices.Equal(blocks, want) {
		t.Fatalf("the blocks %v, want %v", blocks, want)
	}
	if ents["foot"] != nil {
		t.Fatalf("a foot line with every product in an entity: %v", ents["foot"])
	}
	meth := valuationPageSectionOf(page, "methodology")["groups"].([]any)
	if len(meth) != 1 || meth[0].(map[string]any)["heading"] != "Dates" {
		t.Fatalf("Methodology's groups: %v", meth)
	}
	date := valuationRowOf(page, "close:date")
	if date["value"] != "2026-01-31" || date["action"] != "new_close" || date["action_label"] != "New close…" || date["small"] != "The current close's date" {
		t.Fatalf("the valuation date: %v", date)
	}
	if h := valuationRowOf(page, "file:horizon_years"); h["small"] != "Blank: 50 years" || h["value"] != 15.0 {
		t.Fatalf("the horizon: %v", h)
	}
	nc := page["new_close"].(map[string]any)
	if nc["date"] != "2026-03-31" || nc["small"] != "The last close was 2026-01-31" || nc["title"] != "New close · Bermuda EBS" ||
		nc["sentence"] != "The new close starts with the 2026-01-31 close's scenarios, index scenarios, curves and modified ECR. Replace them for the new date. The 2026-01-31 close and its results are kept." {
		t.Fatalf("the dialog: %v", nc)
	}
	bel := valuationMembers(valuationRowOf(page, "setting:bel_method"))
	if bel["deal_7"]["small"] != "Standalone" || bel["general"]["small"] != "Pooled" || bel["general"]["default"] != "standard" || bel["deal_7"]["value"] != "sba" {
		t.Fatalf("the methods: %v", bel)
	}
	lapse := valuationRowOf(page, "sub:lapse_cost")
	if lapse["value"] != "1 block" || lapse["small"] != "Sigma and the two shocks, for each scenario-based block" {
		t.Fatalf("the lapse cost row: %v", lapse)
	}
	for _, in := range []string{"setting:lapse_sigma", "setting:lapse_shock_up", "setting:lapse_shock_down"} {
		m := valuationMembers(valuationRowOf(page, in))
		if len(m) != 1 || m["deal_7"] == nil {
			t.Fatalf("%s lists %v: the scenario-based blocks only", in, m)
		}
	}
	sub := valuationPageSectionOf(page, "liabilities")["subs"].([]any)[0].(map[string]any)
	if sub["id"] != "lapse_cost" || sub["title"] != "Lapse cost" || !strings.HasPrefix(sub["foot"].(string), "Each scenario-based block") {
		t.Fatalf("the subpage: %v", sub)
	}
	// The section's own groups hold no lapse input: they are the subpage's.
	for _, g := range valuationPageSectionOf(page, "liabilities")["groups"].([]any) {
		for _, r := range g.(map[string]any)["rows"].([]any) {
			if in := r.(map[string]any)["input"].(string); strings.HasPrefix(in, "setting:lapse") {
				t.Fatalf("%s on the section's page", in)
			}
		}
	}
	// Switching the block to the standard approach takes its line off the
	// subpage; the subpage then says why it is empty.
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"members": map[string]any{"setting:bel_method": map[string]any{"deal_7": "standard"}}})
	if lapse := valuationRowOf(page, "sub:lapse_cost"); lapse["value"] != "No blocks" {
		t.Fatalf("the lapse cost row with no scenario-based block: %v", lapse)
	}
	if m, _ := valuationRowOf(page, "setting:lapse_sigma")["members"].([]any); len(m) != 0 {
		t.Fatalf("the subpage still lists %v", m)
	}
	if sub := valuationPageSectionOf(page, "liabilities")["subs"].([]any)[0].(map[string]any); sub["empty"] != "No block is on the scenario-based approach, so no block has a lapse cost." {
		t.Fatalf("the empty subpage: %v", sub)
	}
}

// Two valuations on one basis, one entity each: each page ticks its own
// entity and says where the other's is ("In <valuation>", P5, either
// order of the model's list); ticking the other's and saving writes both
// files, so the engine gives it here and the other page says so.
func TestValuationEntityMoves(t *testing.T) {
	s, dir := valuationServer(t, true)
	life := valuationMembers(valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=life", nil), "file:entities"))
	re := valuationMembers(valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=re", nil), "file:entities"))
	if life["company_b"]["covered"] != true || life["reinsurer_a"]["covered"] == true || life["reinsurer_a"]["small"] != "In re" {
		t.Fatalf("life's page: %v", life)
	}
	if re["reinsurer_a"]["covered"] != true || re["company_b"]["covered"] == true || re["company_b"]["small"] != "In life" {
		t.Fatalf("re's page: %v", re)
	}
	if b := life["company_b"]["blocks"].([]any); len(b) != 1 {
		t.Fatalf("Company B's blocks: %v", b)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"file:entities": []string{"company_b", "reinsurer_a"}}})
	lifeSetup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "life.yaml"), "life")
	if err != nil {
		t.Fatal(err)
	}
	reSetup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "re.yaml"), "re")
	if err != nil {
		t.Fatal(err)
	}
	if got := lifeSetup.Scope[lifeSetup.Regime].Entities; !slices.Equal(got, []string{"company_b", "reinsurer_a"}) {
		t.Fatalf("life lists %v", got)
	}
	if got := reSetup.Scope[reSetup.Regime].Entities; got == nil || len(got) != 0 {
		t.Fatalf("re lists %v, want none", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "reporting", "re.yaml"))
	if !strings.Contains(string(raw), "# Synthetic inputs only, not assumptions.") {
		t.Fatalf("re's comments lost:\n%s", raw)
	}
	re = valuationMembers(valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=re", nil), "file:entities"))
	if re["reinsurer_a"]["covered"] == true || re["reinsurer_a"]["small"] != "In life" || re["company_b"]["small"] != "In life" {
		t.Fatalf("re's page after the move: %v", re)
	}
	// And back: re takes its entity again; life's file no longer lists it.
	reportingOK(t, s, "POST", "/api/valuation?name=re", map[string]any{"values": map[string]any{"file:entities": []string{"reinsurer_a"}}})
	lifeSetup, _ = reporting.LoadSetup(filepath.Join(dir, "reporting", "life.yaml"), "life")
	if got := lifeSetup.Scope[lifeSetup.Regime].Entities; !slices.Equal(got, []string{"company_b"}) {
		t.Fatalf("life lists %v after re took its entity back", got)
	}
}

// The new close's date by the gap between the last two closes (D11).
func TestNextCloseDate(t *testing.T) {
	for _, c := range []struct {
		closes []string
		last   string
		want   string
	}{
		{nil, "2026-01-31", "2026-03-31"},
		{[]string{"2026-09-30"}, "2026-09-30", "2026-12-31"},
		{[]string{"2026-01-31", "2026-02-28"}, "2026-02-28", "2026-03-31"},
		{[]string{"2025-12-31", "2026-01-31"}, "2026-01-31", "2026-02-28"},
		{[]string{"2025-12-31", "2026-03-31"}, "2026-03-31", "2026-06-30"},
		{[]string{"2026-06-30", "2026-12-31"}, "2026-12-31", "2027-03-31"},
		{[]string{"2026-03-31", "2026-04-30", "2026-07-31"}, "2026-07-31", "2026-09-30"},
	} {
		if got := nextCloseDate(c.closes, c.last); got != c.want {
			t.Errorf("closes %v, last %s: %s, want %s", c.closes, c.last, got, c.want)
		}
	}
}

// New close through the API: closes made on a monthly and then a quarterly
// rhythm pre-fill the next by the last two; a date that has a close, is
// not after the last or is not a month end is said in words and makes
// nothing; the page's current close follows the new one.
func TestValuationNewClose(t *testing.T) {
	s, dir := valuationServer(t, false)
	closes := filepath.Join(dir, "reporting", "periods")
	newClose := func(date string, dry bool) map[string]any {
		t.Helper()
		return reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": date, "dry": dry})
	}
	for date, want := range map[string]string{
		"2026-01-31": "2026-01-31 is not after the last close, 2026-01-31.",
		"2025-12-31": "2025-12-31 is not after the last close, 2026-01-31.",
		"2026-02-15": "2026-02-15 is not a month end. A close is on the last day of a month.",
		"Feb 2026":   "Type the date as year-month-day, such as 2026-03-31.",
		"2026-02-28": "",
	} {
		if r := newClose(date, true); r["problem"] != want {
			t.Errorf("%s: %q, want %q", date, r["problem"], want)
		}
	}
	if entries, _ := os.ReadDir(closes); len(entries) != 0 {
		t.Fatalf("a dry check or a refusal made a close: %v", entries)
	}
	if r := newClose("2026-02-28", false); r["date"] != "2026-02-28" {
		t.Fatalf("the close: %v", r)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if page["date"] != "2026-02-28" || page["new_close"].(map[string]any)["date"] != "2026-03-31" {
		t.Fatalf("after one close: %v, %v", page["date"], page["new_close"])
	}
	newClose("2026-03-31", false)
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if nc := page["new_close"].(map[string]any); nc["date"] != "2026-04-30" || nc["small"] != "The last close was 2026-03-31" {
		t.Fatalf("a monthly history: %v", nc)
	}
	if r := newClose("2026-03-31", false); r["problem"] != "There is already a close on 2026-03-31." {
		t.Fatalf("a duplicate: %v", r)
	}
	if r := newClose("2026-02-28", false); r["problem"] != "There is already a close on 2026-02-28." {
		t.Fatalf("an earlier close's date: %v", r)
	}
	newClose("2026-06-30", false)
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if nc := page["new_close"].(map[string]any); nc["date"] != "2026-09-30" {
		t.Fatalf("a quarterly history: %v", nc)
	}
	if r := newClose("2026-05-31", false); r["problem"] != "2026-05-31 is not after the last close, 2026-06-30." {
		t.Fatalf("an earlier date: %v", r)
	}
}

// Covered business on a product in no legal entity (one quiet line at the
// foot, linking to Structure › Mapping; the product listed nowhere) and on
// a model declaring no structure (the one implied entity, ticked, with the
// model's products).
func TestValuationCoveredEdges(t *testing.T) {
	s, dir := valuationServer(t, true)
	blocks := filepath.Join(dir, "blocks.yaml")
	raw, _ := os.ReadFile(blocks)
	next := strings.Replace(string(raw), "lines: [term, wl]", "lines: [term]", 1)
	if next == string(raw) {
		t.Fatal("the fixture's blocks moved")
	}
	if err := os.WriteFile(blocks, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	ents := valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=life", nil), "file:entities")
	if ents["foot"] != "1 product is in no legal entity, so no valuation covers it." || ents["foot_href"] != "#/structure/mapping" || ents["foot_link"] != "Structure › Mapping" {
		t.Fatalf("the foot line: %v", ents)
	}
	for _, m := range valuationMembers(ents) {
		for _, b := range m["blocks"].([]any) {
			if b.(map[string]any)["products"] == "2 products" && b.(map[string]any)["name"] == "general" {
				t.Fatalf("the product in no entity is still counted: %v", b)
			}
		}
	}

	s, dir = valuationServer(t, false)
	model := filepath.Join(dir, "projection.yaml")
	raw, _ = os.ReadFile(model)
	next = strings.Replace(string(raw), "structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\n", "", 1)
	if next == string(raw) {
		t.Fatal("the fixture's structure line moved")
	}
	if err := os.WriteFile(model, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	ents = valuationRowOf(reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil), "file:entities")
	m := ents["members"].([]any)
	if len(m) != 1 {
		t.Fatalf("the implied entity: %v", m)
	}
	one := m[0].(map[string]any)
	if one["label"] != "Company" || one["covered"] != true || one["count"] != "4 products" || one["blocks"] != nil || ents["foot"] != nil {
		t.Fatalf("the implied entity: %v", one)
	}
}

// The close the page shows before a first close, the valuation's own
// first_valuation_date (PJ1a: never the model's), counts in the history: a
// valuation dated 2026-02-28, then a close on 2026-03-31, pre-fills the
// month end after (D11).
func TestValuationNewCloseAfterOwnDate(t *testing.T) {
	s, dir := valuationServer(t, false)
	setup := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ := os.ReadFile(setup)
	next := strings.Replace(string(raw), "first_valuation_date: 2026-01-31", "first_valuation_date: 2026-02-28", 1)
	if next == string(raw) {
		t.Fatal("the valuation's date line moved")
	}
	if err := os.WriteFile(setup, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if nc := page["new_close"].(map[string]any); page["date"] != "2026-02-28" || nc["date"] != "2026-03-31" {
		t.Fatalf("before a first close: %v, %v", page["date"], nc)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-03-31"})
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if nc := page["new_close"].(map[string]any); page["date"] != "2026-03-31" || nc["date"] != "2026-04-30" {
		t.Fatalf("after the first close a month on: %v, %v", page["date"], nc)
	}
}

// entityOwners agrees with the engine's own rule (compile.WithHeld, which
// the valuation's context applies) on the two-valuation fixture, as it is
// and with both valuations listing one entity.
func TestEntityOwnersAgreeWithEngine(t *testing.T) {
	s, dir := valuationServer(t, true)
	check := func(when string) {
		t.Helper()
		for _, name := range []string{"life", "re"} {
			vc, err := s.valuationContext(name)
			if err != nil {
				t.Fatal(err)
			}
			owners := entityOwners(vc)
			for _, e := range listedEntities(vc.set.Structure, vc.setup) {
				want := vc.name
				if held, ok := vc.setup.HeldElsewhere[e]; ok {
					want = held
				}
				if owners[e] != want {
					t.Errorf("%s, %s: %s belongs to %q, the engine gives it to %q", when, name, e, owners[e], want)
				}
			}
		}
	}
	check("as it is")
	life := filepath.Join(dir, "reporting", "life.yaml")
	raw, _ := os.ReadFile(life)
	next := strings.Replace(string(raw), "entities: [company_b]", "entities: [company_b, reinsurer_a]", 1)
	if next == string(raw) {
		t.Fatal("life's entities line moved")
	}
	if err := os.WriteFile(life, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	check("both listing Reinsurer A")
	if vc, _ := s.valuationContext("re"); entityOwners(vc)["reinsurer_a"] != "life" {
		t.Fatalf("Reinsurer A, listed first by life: %v", entityOwners(vc))
	}
}

// valuationModelLists rewrites a line of the copy's model file.
func valuationModelLists(t *testing.T, dir, from, to string) {
	t.Helper()
	model := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(model)
	next := strings.Replace(string(raw), from, to, 1)
	if next == string(raw) {
		t.Fatal("the valuations line moved")
	}
	if err := os.WriteFile(model, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
}

// valuationNum is a decoded YAML number.
func valuationNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case uint64:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	}
	return -1
}

// After New close…, a per-close input reads what the engine reads (the
// carried entry, Setup.CloseValues) with the date it is carried from;
// saving one entity's value on the new close starts its entry from the
// carried values, so the other entity keeps its own, and the earlier
// close's entry is unchanged.
func TestValuationCarriedPerClose(t *testing.T) {
	s, dir := valuationServer(t, true)
	valuationModelLists(t, dir, "valuations: [{name: life, file: reporting/life.yaml}, {name: re, file: reporting/re.yaml}]", "valuations: [{name: both, file: reporting/both.yaml}]")
	reportingOK(t, s, "POST", "/api/valuation/close?name=both", map[string]any{"date": "2026-02-28"})
	page := reportingOK(t, s, "GET", "/api/valuation?name=both", nil)
	ecr := valuationRowOf(page, "setting:ecr")
	if page["date"] != "2026-02-28" || ecr["carried_from"] != "2026-01-31" {
		t.Fatalf("the close %v, the modified ECR carried from %v", page["date"], ecr["carried_from"])
	}
	if m := valuationMembers(ecr); m["reinsurer_a"]["value"] != 5000.0 || m["company_b"]["value"] != 3000.0 {
		t.Fatalf("the carried modified ECR: %v", m)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 6000}}})
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "both.yaml"), "both")
	if err != nil {
		t.Fatal(err)
	}
	own, _ := setup.AtClose["2026-02-28"]["ecr"].(map[string]any)
	ents, _ := own["entities"].(map[string]any)
	if valuationNum(ents["reinsurer_a"]) != 6000 || valuationNum(ents["company_b"]) != 3000 {
		t.Fatalf("the new close's entry: %#v", setup.AtClose["2026-02-28"])
	}
	old, _ := setup.AtClose["2026-01-31"]["ecr"].(map[string]any)
	oldEnts, _ := old["entities"].(map[string]any)
	if valuationNum(oldEnts["reinsurer_a"]) != 5000 || valuationNum(oldEnts["company_b"]) != 3000 {
		t.Fatalf("the earlier close's entry moved: %#v", setup.AtClose["2026-01-31"])
	}
	if ecr := valuationRowOf(page, "setting:ecr"); ecr["carried_from"] != nil {
		t.Fatalf("the close's own value still reads as carried from %v", ecr["carried_from"])
	}
	if m := valuationMembers(valuationRowOf(page, "setting:ecr")); m["reinsurer_a"]["value"] != 6000.0 || m["company_b"]["value"] != 3000.0 {
		t.Fatalf("the page after the save: %v", m)
	}
}

// carriedBlankClose is the two-entity valuation after New close
// 2026-02-28, which carries the modified ECR of 2026-01-31 (5000, 3000).
func carriedBlankClose(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := valuationServer(t, true)
	valuationModelLists(t, dir, "valuations: [{name: life, file: reporting/life.yaml}, {name: re, file: reporting/re.yaml}]", "valuations: [{name: both, file: reporting/both.yaml}]")
	reportingOK(t, s, "POST", "/api/valuation/close?name=both", map[string]any{"date": "2026-02-28"})
	return s, dir
}

// checkECRClose checks what the engine reads for the modified ECR on the
// new close (Setup.CloseValues: the close's own entry, want by entity, nil
// for blank), that the earlier close's entry is unchanged, and that the
// page shows the same values, none carried.
func checkECRClose(t *testing.T, dir string, page map[string]any, want map[string]any) {
	t.Helper()
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "both.yaml"), "both")
	if err != nil {
		t.Fatal(err)
	}
	v, ok := setup.CloseValues("2026-02-28")["ecr"]
	if !ok || v.From != "2026-02-28" {
		t.Fatalf("the close reads the modified ECR %+v (given %v), want its own entry: %#v", v, ok, setup.AtClose)
	}
	_, own := memberValues(v.Value, "entity")
	for _, m := range []string{"reinsurer_a", "company_b"} {
		if got := own[m]; (got == nil) != (want[m] == nil) || (got != nil && valuationNum(got) != valuationNum(want[m])) {
			t.Errorf("the engine reads %s's modified ECR %v, want %v", m, got, want[m])
		}
	}
	old, _ := setup.AtClose["2026-01-31"]["ecr"].(map[string]any)
	oldEnts, _ := old["entities"].(map[string]any)
	if len(oldEnts) != 2 || valuationNum(oldEnts["reinsurer_a"]) != 5000 || valuationNum(oldEnts["company_b"]) != 3000 {
		t.Fatalf("the earlier close's entry moved: %#v", setup.AtClose["2026-01-31"])
	}
	row := valuationRowOf(page, "setting:ecr")
	if row["carried_from"] != nil {
		t.Errorf("the modified ECR reads as carried from %v", row["carried_from"])
	}
	for name, m := range valuationMembers(row) {
		if got := m["value"]; (got == nil) != (want[name] == nil) || (got != nil && valuationNum(got) != valuationNum(want[name])) {
			t.Errorf("the page shows %s's modified ECR %v, want %v", name, got, want[name])
		}
	}
}

// Clearing both entities' modified ECR on a close that carries it writes
// the close's own blank entry, so neither carried value is read; a value
// typed afterwards starts from that blank (D12).
func TestValuationCarriedBlankBoth(t *testing.T) {
	s, dir := carriedBlankClose(t)
	page := reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": nil, "company_b": ""}}})
	checkECRClose(t, dir, page, map[string]any{})
	page = reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": 0}}})
	checkECRClose(t, dir, page, map[string]any{"reinsurer_a": 0.0})
}

// Clearing one entity, then the other, on a close that carries the
// modified ECR leaves the close's entry blank for both: the second clear
// does not bring the carried 5000 back.
func TestValuationCarriedBlankOneThenOther(t *testing.T) {
	s, dir := carriedBlankClose(t)
	page := reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"company_b": nil}}})
	checkECRClose(t, dir, page, map[string]any{"reinsurer_a": 5000.0})
	page = reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": nil}}})
	checkECRClose(t, dir, page, map[string]any{})
}
