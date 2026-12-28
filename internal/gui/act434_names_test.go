package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The server's words for a name in use are the page's.
func TestNameInUseWords(t *testing.T) {
	js, _ := fs.ReadFile(webFS, "web/dom.js")
	if want := "`" + fmt.Sprintf(textNameTaken, "${name}") + "`"; !strings.Contains(string(js), want) {
		t.Errorf("dom.js nameInUse does not say %s", want)
	}
}

// Every dialog that asks for an item's name is given the names taken:
// askName and nameProblem refuse one of them.
func TestNamesAskedKnowThoseTaken(t *testing.T) {
	// A label shown, a folder's name (the server refuses one there is) and
	// the two functions themselves: no list of names.
	none := []string{"rule: LABEL", "rule: MODEL_NAME", "function ", "nameProblem(n, { taken, reserved"}
	call := regexp.MustCompile(`(?s)\b(askName|nameProblem)\(.{0,260}`)
	n := 0
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		src, _ := fs.ReadFile(webFS, p)
		for _, line := range strings.SplitAfter(string(src), "\n") {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "//") || strings.HasPrefix(t, "import ") {
				src = bytes.Replace(src, []byte(line), nil, 1)
			}
		}
		for _, at := range call.FindAllString(string(src), -1) {
			n++
			if !strings.Contains(at, "taken") && !strings.Contains(at, "...named(") && !slices.ContainsFunc(none, func(x string) bool { return strings.Contains(at, x) }) {
				t.Errorf("%s asks for a name without the names taken: %.160s", p, at)
			}
		}
		return nil
	})
	if n < 20 {
		t.Errorf("%d names asked: the pattern no longer finds them", n)
	}
}

// The kinds of valuation row, any basis's, that have the user name an item
// kept by name are those whose names are checked (dom.js nameInUse); every
// other kind lists what the model or the basis names. A new kind fails
// here until it is placed.
func TestValuationKindsThatName(t *testing.T) {
	names := []string{vkGroupTable, vkBlockGroups, vkRatings}
	no := []string{"sub", vkNumber, vkRate, vkInteger, vkChoice, vkBool, vkText, vkTable, vkDate, vkEntities, vkStrategy, vkScenarios, vkScenarioFile, vkSee,
		vkItemSwitch, vkCounts, vkProducts, vkSensitivity, vkRateLine, vkGroupMarks, vkLine, vkMemberTable, vkMemberField, vkYesNo, vkGroupNumbers, vkSaveFile, vkAmounts,
		vkDatedScenarios, vkChoiceTable, vkChoiceMenu, vkFile, vkLinked}
	for _, h := range valuationHomes {
		if a, b := slices.Contains(names, h.Kind), slices.Contains(no, h.Kind); a == b {
			t.Errorf("%s %s: does the user name an item on a row of kind %q? %v and %v", h.Basis, h.Key, h.Kind, a, b)
		}
	}
}

// ACT-434: a save that would put one named set's or group's blocks over
// another's, because two carry one name, is refused in plain words and
// writes nothing, whatever the page did: a set the page did not know the
// file has (a page read before another added it, a request made by hand),
// two names the file would hold as one or the run would write to one file,
// one name sent twice. The name is said as typed, never as the entity's
// label it may also be. What a page does send for a set it lists saves.
func TestGroupNameInUseRefused(t *testing.T) {
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const sets = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	if !strings.Contains(string(raw), sets) {
		t.Fatal("the fixture's sets moved")
	}
	groups := strings.Replace(sets, "subgroups", "exclusion_groups", 1)
	base := strings.Replace(string(raw), sets, sets+groups, 1)
	twice := strings.Replace(base, sets, sets+"      - {name: ulsg_and_wl, blocks: [a_term]}\n", 1)
	twice2 := strings.Replace(twice, "exclusion_groups:\n", "exclusion_groups:\n      - {name: ulsg_and_wl, blocks: [a_term]}\n", 1)
	post := func(body string) (int, string) {
		rec := s.call(http.MethodPost, "/api/valuation?name=a_stat", json.RawMessage(body))
		return rec.Code, rec.Body.String()
	}
	members := func(in, edits, known string) string {
		return `{"members":{"` + in + `":` + edits + `},"known":{"` + in + `":` + known + `}}`
	}
	for _, in := range []string{inSubgroups, inGroups} {
		for _, c := range []struct{ what, file, body, taken string }{
			{"a set added under a name the file has, no block ticked (A)", base, members(in, `{"ulsg_and_wl":[]}`, `[]`), "ulsg_and_wl"},
			{"a set renamed to a name the file has (B)", base, members(in, `{"term_only":null,"ulsg_and_wl":["a_term"]}`, `["term_only"]`), "ulsg_and_wl"},
			{"a request naming nothing it knows (C)", base, `{"members":{"` + in + `":{"ulsg_and_wl":["a_term"]}}}`, "ulsg_and_wl"},
			{"spaces around the name", base, members(in, `{" ulsg_and_wl ":["a_term"]}`, `[]`), "ulsg_and_wl"},
			{"two names the file holds as one", base, members(in, `{"x/y":["a_term"],"x-y":["a_wl"]}`, `["ulsg_and_wl"]`), "x-y"},
			{"a name sent twice", base, members(in, `{"x":["a_term"],"x":["a_wl"]}`, `["ulsg_and_wl"]`), "x"},
			{"a row sent twice", base, `{"members":{"` + in + `":{"x":["a_term"]},"` + in + `":{"y":["a_wl"]}}}`, in},
			{"two names of one result file", base, members(in, `{"x=y":["a_term"],"x-y":["a_wl"]}`, `["ulsg_and_wl"]`), "x=y"},
			{"a set renamed to another's in the file's two of a name", twice2, members(in, `{"ulsg_and_wl (2)":null,"ulsg_and_wl":["a_term"]}`, `["ulsg_and_wl (2)"]`), "ulsg_and_wl"},
			{"a set named as an entity is", strings.ReplaceAll(base, "name: ulsg_and_wl", "name: b"), members(in, `{"b":["a_term"]}`, `[]`), "b"},
		} {
			os.WriteFile(file, []byte(c.file), 0o644)
			code, said := post(c.body)
			if want := fmt.Sprintf(textNameTaken, c.taken); code == http.StatusOK || !strings.Contains(said, want) {
				t.Errorf("%s, %s: %d %.200s, want refused: %s", in, c.what, code, said, want)
			}
			if now, _ := os.ReadFile(file); string(now) != c.file {
				t.Errorf("%s, %s: the file was written:\n%s", in, c.what, now)
			}
		}
		// What the page sends: a set it lists edited; two sets' names
		// swapped; a set renamed, another given its old name.
		for _, c := range []struct{ what, body, want string }{
			{"a listed set edited", members(in, `{"ulsg_and_wl":["a_wl"]}`, `["ulsg_and_wl"]`), "ulsg_and_wl: a_wl"},
			{"a set added, its name another's in another case", members(in, `{"ULSG_and_wl":["a_term"]}`, `["ulsg_and_wl"]`), "ulsg_and_wl: a_ulsg a_wl; ULSG_and_wl: a_term"},
			{"renamed", members(in, `{"ulsg_and_wl":null,"zz":["a_ulsg","a_wl"]}`, `["ulsg_and_wl"]`), "zz: a_ulsg a_wl"},
			{"a name freed and taken again", members(in, `{"ulsg_and_wl":["a_term"],"zz":["a_ulsg","a_wl"]}`, `["ulsg_and_wl"]`), "ulsg_and_wl: a_term; zz: a_ulsg a_wl"},
		} {
			os.WriteFile(file, []byte(base), 0o644)
			if code, said := post(c.body); code != http.StatusOK {
				t.Errorf("%s, %s: %d %.200s", in, c.what, code, said)
			}
			now, _ := os.ReadFile(file)
			var got []string
			for _, x := range asList(lookupPath(readYAMLText(t, string(now)), strings.TrimSuffix(strings.TrimPrefix(in, "block:"), ".blocks"))) {
				m := x.(map[string]any)
				got = append(got, fmt.Sprint(m["name"])+": "+strings.Join(asStrings(m["blocks"]), " "))
			}
			if g := strings.Join(got, "; "); g != c.want {
				t.Errorf("%s, %s: the file holds %q, want %q", in, c.what, g, c.want)
			}
		}
	}
}

// A set's blocks changed only in where one name ends and the next begins is
// a change, and is saved.
func TestGroupBlocksWithSpaces(t *testing.T) {
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(raw), "blocks: [a_ulsg, a_wl]", `blocks: ["a_ulsg a_wl"]`, 1)), 0o644)
	usStatSave(t, s, map[string]any{"members": map[string]any{inSubgroups: map[string]any{"ulsg_and_wl": []any{"a_ulsg", "a_wl"}}}, "known": map[string]any{inSubgroups: []any{"ulsg_and_wl"}}})
	now, _ := os.ReadFile(file)
	sets := asList(lookupPath(readYAMLText(t, string(now)), "us_stat.vm20.subgroups"))
	if n := len(asStrings(sets[0].(map[string]any)["blocks"])); n != 2 {
		t.Errorf("the set's blocks after the save: %v", sets)
	}
}

// namedLists are the lists of named items in the schema of every document
// kind, by kind.
func namedLists() map[docKind][]assumptionField {
	out := map[docKind][]assumptionField{}
	schemas := maps.Clone(documentSchemas)
	schemas[docLiability] = liabilitySchema()
	for kind, sch := range schemas {
		for _, f := range sch.Fields {
			if slices.ContainsFunc(f.Item, func(x assumptionField) bool { return x.Key == "name" }) {
				out[kind] = append(out[kind], f)
			}
		}
	}
	return out
}

// ACT-434, the class: for every list of named items the schema has, a save
// giving two items one name is refused, nothing written, or keeps both (the
// run then says so): never one lost unsaid. A list with no fixture is tried
// on two items of its own.
func TestNamedListsKeepBothOrRefuse(t *testing.T) {
	td := copyTree(t)
	fx := replayFixtureFiles(td)
	paths := slices.Sorted(maps.Keys(fx))
	lists := namedLists()
	for _, kind := range slices.Sorted(maps.Keys(lists)) {
		for _, f := range lists[kind] {
			t.Run(string(kind)+"."+f.Key, func(t *testing.T) {
				product := ""
				if kind == docLiability {
					for _, p := range products {
						if f.appliesTo(p.ID) {
							product = p.ID
							break
						}
					}
				}
				path := filepath.Join(td, "names_"+strings.ReplaceAll(f.Key, ".", "_")+".yaml")
				for _, p := range paths {
					if fx[p] == kind && kind != docLiability {
						d := &replayDoc{s: noMemory(&Server{}), kind: kind, path: p}
						if n := len(asList(d.open(t).Values[f.Key])); n > 0 {
							path = p
							break
						}
					}
				}
				d := &replayDoc{s: noMemory(&Server{}), kind: kind, product: product, path: path}
				before, _ := os.ReadFile(path)
				o := d.open(t)
				// A list given by policy is a list in each rule.
				listOf := func(v any) []any {
					if m, ok := v.(map[string]any); ok {
						return []any{m} // a list of one, given as its item
					}
					xs := asList(v)
					if len(xs) > 0 {
						if r, _ := xs[0].(map[string]any); r["when"] != nil {
							return asList(r["value"])
						}
					}
					return xs
				}
				value := o.Values[f.Key]
				if len(listOf(value)) == 0 {
					value = jsonRound(seedItem(f))
				}
				items := listOf(value)
				if len(items) == 0 {
					t.Fatalf("no item to name: %v", value)
				}
				first, _ := items[0].(map[string]any)
				if first == nil {
					t.Fatalf("no item to name: %v", items)
				}
				if len(asList(o.Values[f.Key])) == 0 && slices.ContainsFunc(f.Item, func(x assumptionField) bool { return x.Key == "weight" }) {
					first["weight"], first["rating"] = 0.5, "A" // the two together, all of a mix
				}

				name := fmt.Sprint(first["name"])
				req := reqFrom(o, product)
				req.Values = maps.Clone(o.Values)
				twice := append(slices.Clone(items), maps.Clone(first))
				req.Values[f.Key] = twice
				if xs := asList(value); len(xs) > 0 && xs[0].(map[string]any)["when"] != nil {
					r := xs[0].(map[string]any)
					req.Values[f.Key] = []any{map[string]any{"when": r["when"], "value": twice}}
				}
				if kind == docAssetOverlay && req.Values["asset_overlay"] == nil {
					req.Values["asset_overlay"] = "names" // its required name
				}
				if f.Feature != "" {
					req.On = append(req.On, f.Feature)
				}
				if o.ExtendsPath != "" {
					req.Overrides = append(req.Overrides, f.Key)
				}
				out := apiSaveDoc(t, d.s, req)
				after, _ := os.ReadFile(path)
				if out["saved"] != true {
					if said := fmt.Sprint(out["errors"]); !strings.Contains(said, name) {
						t.Errorf("refused without naming %s: %s", name, said)
					}
					if string(after) != string(before) {
						t.Error("refused, but the file was written")
					}
					t.Logf("refused: %.160v", out["errors"])
					return
				}
				if kind == docValuation {
					t.Error("saved: a valuation's page keeps these by name, so two of a name must be refused")
				}
				held := 0
				for _, x := range listOf(d.open(t).Values[f.Key]) {
					if m, _ := x.(map[string]any); m != nil && fmt.Sprint(m["name"]) == name {
						held++
					}
				}
				if held != 2 {
					t.Errorf("saved, and the file holds %d of the 2 named %s", held, name)
				}
				t.Logf("saved, both kept: %.160v", out["errors"])
			})
		}
	}
}
