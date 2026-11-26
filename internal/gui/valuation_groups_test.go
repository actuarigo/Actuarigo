package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// usStatMembers are a row's members by name (each member's fields).
func usStatMembers(t *testing.T, page map[string]any, input string) (map[string]map[string]any, []string, map[string]any) {
	t.Helper()
	rows, _ := usStatRows(page, input)
	if len(rows) != 1 {
		t.Fatalf("%s: %d rows", input, len(rows))
	}
	out := map[string]map[string]any{}
	var names []string
	ms, _ := rows[0]["members"].([]any)
	for _, m := range ms {
		mm := m.(map[string]any)
		out[mm["name"].(string)] = mm
		names = append(names, mm["name"].(string))
	}
	return out, names, rows[0]
}

// usStatSave posts a save of the valuation and returns the page.
func usStatSave(t *testing.T, s *Server, body map[string]any) map[string]any {
	t.Helper()
	page := map[string]any{}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", body, &page); code != http.StatusOK {
		t.Fatalf("save %v: %d %v", body, code, page)
	}
	if refused, _ := page["refused"].([]any); len(refused) > 0 {
		t.Fatalf("save %v refused: %v", body, refused)
	}
	return page
}

// lineChanges are the lines of after not in before, and of before not in
// after.
func lineChanges(before, after string) (added, gone []string) {
	b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
	for _, l := range a {
		if !slices.Contains(b, l) {
			added = append(added, l)
		}
	}
	for _, l := range b {
		if !slices.Contains(a, l) {
			gone = append(gone, l)
		}
	}
	return added, gone
}

const (
	inGroups      = "block:us_stat.vm20.exclusion_groups.blocks"
	inSetCertfied = "block:us_stat.vm20.elections.set_certified"
	inDetCertfied = "block:us_stat.vm20.elections.det_certified"
	inNonMaterial = "block:us_stat.vm20.elections.non_material_sg"
	inSubgroups   = "block:us_stat.vm20.subgroups.blocks"
	inAdditional  = "block:us_stat.vm20.amounts.additional_amount"
	inPIMR        = "block:us_stat.vm20.amounts.pimr"
	inRunSet      = "block:us_stat.vm20.elections.run_set"
)

// UP2c: the groups the engine forms for the two-entity fixture's a_stat
// (a blank each category within each block, named "<block>/<category>"),
// with the business each tests together and what applies to each; a
// certification saved against a blank group by its name, alone; two
// blocks combined into one group and taken apart again, the lists naming
// it with it; the fixture's aggregation set removed; an amount saved; a
// test not run.
func TestUSStatGroupsSubpages(t *testing.T) {
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	start := time.Now()
	page := usStatPage(t, s, "a_stat")
	t.Logf("GET a_stat: %v", time.Since(start))
	groups, names, row := usStatMembers(t, page, inGroups)
	if want := []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"}; !slices.Equal(names, want) {
		t.Fatalf("groups %v, want %v", names, want)
	}
	if g := groups["a_ulsg/ulsg"]; g["label"] != "a_ulsg" || g["small"] != "a_ulsg · ULSG" || g["covered"] == true {
		t.Errorf("a_ulsg's group: %v", g)
	}
	if row["plain"] == true {
		t.Error("the groups' table is drawn plain")
	}
	if parts := row["parts"].([]any); !slices.ContainsFunc(parts, func(p any) bool { return p.(map[string]any)["label"] == "3 groups" }) {
		t.Errorf("the count: %v", parts)
	}
	// The blocks the dialog offers, each with the legal entity whose
	// blocks may go with it; the line beneath the table.
	if opts := row["options"].([]any); len(opts) != 3 || opts[0].(map[string]any)["description"] != "a" {
		t.Errorf("the blocks offered: %v", opts)
	}
	for _, sec := range page["sections"].([]any) {
		for _, sub := range func() []any { x, _ := sec.(map[string]any)["subs"].([]any); return x }() {
			if m := sub.(map[string]any); m["id"] == "exclusion_groups" && m["foot"] != "A group that passes a test, or is certified as passing it, has no reserve of that kind calculated. A group that fails has the deterministic or stochastic reserve calculated." {
				t.Errorf("the line beneath the groups: %v", m["foot"])
			}
		}
	}
	det, _, _ := usStatMembers(t, page, inDetCertfied)
	if det["a_term/term"]["small"] != "Not available for term" || det["a_wl/all_other"]["small"] != nil {
		t.Errorf("the deterministic test's cells: %v", det)
	}
	sg, _, _ := usStatMembers(t, page, inNonMaterial)
	if sg["a_ulsg/ulsg"]["small"] != nil || sg["a_wl/all_other"]["small"] != "None" || sg["a_term/term"]["small"] != "None" {
		t.Errorf("the secondary guarantee's cells: %v", sg)
	}
	amounts, names, _ := usStatMembers(t, page, inAdditional)
	if len(names) != 3 || amounts["a_term/term"]["value"] != nil {
		t.Errorf("the amounts' lines: %v", amounts)
	}
	_, sets, _ := usStatMembers(t, page, inSubgroups)
	if !slices.Equal(sets, []string{"ulsg_and_wl"}) {
		t.Errorf("the aggregation sets: %v", sets)
	}

	// Certify one test for one group: the file holds it and nothing else
	// changed.
	before, _ := os.ReadFile(file)
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	after, _ := os.ReadFile(file)
	added, gone := lineChanges(string(before), string(after))
	if len(gone) != 0 || len(added) != 3 || !strings.Contains(string(after), "elections:") || !strings.Contains(string(after), "set_certified:") || !strings.Contains(string(after), "a_wl/all_other") {
		t.Errorf("the certification saved: added %q, gone %q\n%s", added, gone, after)
	}
	if set, _, _ := usStatMembers(t, page, inSetCertfied); set["a_wl/all_other"]["value"] != "marked" || set["a_term/term"]["value"] != nil {
		t.Errorf("the stochastic test's marks after the save: %v", set)
	}

	// Combine two blocks: one group where there were two; its marks.
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inGroups: map[string]any{"ulsg_wl": []any{"a_ulsg", "a_wl"}}}})
	groups, names, _ = usStatMembers(t, page, inGroups)
	if !slices.Equal(names, []string{"ulsg_wl", "a_term/term"}) || groups["ulsg_wl"]["covered"] != true || groups["ulsg_wl"]["small"] != "a_ulsg · ULSG, a_wl · All Other" {
		t.Fatalf("groups after combining: %v %v", names, groups)
	}
	if sg, _, _ := usStatMembers(t, page, inNonMaterial); sg["ulsg_wl"]["small"] != nil {
		t.Errorf("the combined group holds universal life with a secondary guarantee: %v", sg["ulsg_wl"])
	}
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"ulsg_wl": "marked"}, inAdditional: map[string]any{"ulsg_wl": "5"}}})
	// A "/" in a name the user gives is written as "-" (a blank group's
	// name holds the /); nothing is refused.
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inGroups: map[string]any{"wl/x": []any{"a_wl"}}}})
	if _, names, _ = usStatMembers(t, page, inGroups); !slices.Contains(names, "wl-x") {
		t.Errorf("a name with a /: %v", names)
	}
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inGroups: map[string]any{"wl-x": nil}}})
	// Taken apart: the group and the lists naming it go; the other
	// certification stays.
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inGroups: map[string]any{"ulsg_wl": nil}}})
	if _, names, _ = usStatMembers(t, page, inGroups); len(names) != 3 {
		t.Errorf("groups after taking apart: %v", names)
	}
	raw, _ := os.ReadFile(file)
	if text := string(raw); strings.Contains(text, "exclusion_groups") || strings.Contains(text, "ulsg_wl") || strings.Contains(text, "amounts") || !strings.Contains(text, "a_wl/all_other") {
		t.Errorf("the file after taking apart:\n%s", raw)
	}

	// The fixture's aggregation set removed: the key is gone.
	usStatSave(t, s, map[string]any{"members": map[string]any{inSubgroups: map[string]any{"ulsg_and_wl": nil}}})
	if raw, _ = os.ReadFile(file); strings.Contains(string(raw), "subgroups") {
		t.Errorf("the file after removing the set:\n%s", raw)
	}
	// A set of two blocks; a block in it ticked in another set moves.
	usStatSave(t, s, map[string]any{"members": map[string]any{inSubgroups: map[string]any{"one": []any{"a_term", "a_wl"}}}})
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inSubgroups: map[string]any{"two": []any{"a_wl", "a_ulsg"}}}})
	sm, sets, _ := usStatMembers(t, page, inSubgroups)
	if !slices.Equal(sets, []string{"one", "two"}) || len(sm["one"]["blocks"].([]any)) != 1 {
		t.Errorf("sets after a block moved: %v", sm)
	}

	// An amount typed and saved, read back.
	page = usStatSave(t, s, map[string]any{"members": map[string]any{inAdditional: map[string]any{"a_term/term": "1000000"}, inPIMR: map[string]any{"a_wl/all_other": "12.5"}}})
	if a, _, _ := usStatMembers(t, page, inAdditional); a["a_term/term"]["value"] != float64(1000000) {
		t.Errorf("the amount after the save: %#v", a["a_term/term"]["value"])
	}
	if p, _, _ := usStatMembers(t, page, inPIMR); p["a_wl/all_other"]["value"] != 12.5 || p["a_term/term"]["value"] != nil {
		t.Errorf("the PIMR after the save: %v", p)
	}
	page = map[string]any{}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{inPIMR: map[string]any{"a_wl/all_other": "x"}}}, &page); code != http.StatusOK || len(page["refused"].([]any)) != 1 {
		t.Errorf("a PIMR that is no number: %d %v", code, page["refused"])
	}

	// A new US statutory valuation, its file naming no chapter's choices:
	// its page reads, the groups' table listing what the engine forms
	// for the entities it covers.
	if r := s.call(http.MethodPost, "/api/valuations", map[string]any{"action": "create", "name": "us_new", "basis": "us_stat", "date": "2026-01-31"}); r.Code != http.StatusOK {
		t.Fatalf("a new valuation: %d %s", r.Code, r.Body)
	}
	if code := doJSON(t, s, http.MethodGet, "/api/valuation?name=us_new", nil, &page); code != http.StatusOK {
		t.Fatalf("the new valuation's page: %d %v", code, page)
	}

	// A test not run: written as no; read back as its choice.
	page = usStatSave(t, s, map[string]any{"values": map[string]any{inRunSet: "false"}})
	if raw, _ = os.ReadFile(file); !strings.Contains(string(raw), "run_set: false") {
		t.Errorf("the file after not running the test:\n%s", raw)
	}
	if rows, _ := usStatRows(page, inRunSet); rows[0]["value"] != "false" || rows[0]["kind"] != "yes_no" {
		t.Errorf("the test's row: %v", rows[0])
	}
}
