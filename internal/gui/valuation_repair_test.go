package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/tables"
)

// The faults a valuation file is refused for and its page puts right, each
// the text in place of the two-entity fixture's subgroup, and what the
// run's refusal says of it.
var filesToPutRight = map[string]struct{ vm20, says string }{
	"two groups of one name": {"    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n", `Exclusion test groups: group name "b1" is used twice.`},
	"two sets of one name":   {"    subgroups: [{name: p, blocks: [a_wl]}, {name: p, blocks: [a_ulsg]}]\n", `Stochastic reserve aggregation: group name "p" is used twice.`},
	"amounts twice":          {"    amounts: [{group: a_term/term, pimr: 1}, {group: a_term/term, pimr: 2, additional_amount: 5}]\n", `Amounts by group: group "a_term/term" is given twice.`},
	"a block twice in a set": {"    subgroups: [{name: p, blocks: [a_wl, a_ulsg, a_wl]}]\n", `Stochastic reserve aggregation: group "p" lists block a_wl twice.`},
	"every one of them": {"    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n" +
		"    subgroups: [{name: p, blocks: [a_wl, a_wl]}, {name: p, blocks: [a_ulsg]}]\n" +
		"    amounts: [{group: a_term/term, pimr: 1}, {group: a_term/term, pimr: 2}]\n", `Amounts by group: group "a_term/term" is given twice.`},
}

// fileToPutRight writes the fixture's a_stat file with vm20 in place of its
// subgroup: the file and its text.
func fileToPutRight(t *testing.T, dir, vm20 string) (string, string) {
	t.Helper()
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const sets = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	if !strings.Contains(string(raw), sets) {
		t.Fatal("the fixture moved")
	}
	text := strings.Replace(string(raw), sets, vm20, 1)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file, text
}

// A valuation listed after one whose file is to be put right is saved: a
// save is never refused for what it did not put there. So is one on another
// basis, which reads nothing of that file's and runs.
func TestSaveAfterAFileToPutRight(t *testing.T) {
	for what, f := range filesToPutRight {
		t.Run(what, func(t *testing.T) {
			s, dir := usStatServer(t)
			file, text := fileToPutRight(t, dir, f.vm20)
			proj := filepath.Join(dir, "projection.yaml")
			raw, _ := os.ReadFile(proj)
			const b = "  - {name: b_stat, file: b/valuation.yaml}\n"
			if err := os.WriteFile(proj, []byte(strings.Replace(string(raw), b, b+"  - {name: b_ebs, file: b/ebs.yaml}\n", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "b", "ebs.yaml"), []byte("format_version: 1\nbasis: ebs\nfirst_valuation_date: 2026-01-31\nentities: [b]\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for name, values := range map[string]map[string]any{
				"b_stat": {inRunSet: "true"},
				"b_ebs":  {"setting:coc_rate": 0.07},
			} {
				page := map[string]any{}
				if code := doJSON(t, s, http.MethodPost, "/api/valuation?name="+name, map[string]any{"values": values}, &page); code != http.StatusOK {
					t.Errorf("%s is not saved: %v", name, page["error"])
				}
			}
			// A third of what the file gives twice is this save's: refused.
			if strings.HasPrefix(what, "two") {
				third := strings.Replace(text, "]}]", "]}, {name: "+map[bool]string{true: "b1", false: "p"}[strings.Contains(what, "groups")]+", blocks: [a_term]}]", 1)
				for body, refused := range map[string]bool{text: false, third: true} {
					if _, err := compile.ValidateSetupContent(file, "a_stat", s.modelPath(), "2026-01-31", []byte(body), map[string][]string{}); (err != nil) != refused {
						t.Errorf("a save of the file with a third (%v): %v", refused, err)
					}
				}
			}
			// b_stat takes entity a, which a_stat's file lists: both files
			// are written, a_stat's keeping the fault it had.
			page := map[string]any{}
			if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=b_stat", map[string]any{"values": map[string]any{"file:entities": []any{"a", "b"}}}, &page); code != http.StatusOK {
				t.Errorf("entity a is not moved to b_stat: %v", page["error"])
			}
			now, _ := os.ReadFile(file)
			if string(now) == text {
				t.Error("a_stat's file still lists entity a")
			}
			if _, err := reporting.LoadSetup(file, "a_stat"); err == nil || !strings.Contains(err.Error(), f.says) {
				t.Errorf("a_stat's file loads with %v, want %q", err, f.says)
			}
			st, err := valuationModelSettings(s.modelPath())
			if err != nil {
				t.Fatal(err)
			}
			for name, refused := range map[string]bool{"b_stat": true, "b_ebs": false} {
				setup, err := reporting.LoadSetup(st.Reporting[slices.IndexFunc(st.Reporting, func(v projection.Valuation) bool { return v.Name == name })].File, name)
				if err == nil {
					_, err = compile.WithHeld(st, setup)
				}
				if (err != nil) != refused {
					t.Errorf("%s's run reads the model with %v", name, err)
				}
			}
		})
	}
}

// The pages that read a valuation beside its own (Structure, New valuation,
// a closes folder in use, a file opened from a close, Rename valuation,
// Used by, a sensitivity's read-back, the stresses) read one whose file is
// to be put right, as they did.
func TestReadersOfAFileToPutRight(t *testing.T) {
	for what, f := range filesToPutRight {
		t.Run(what, func(t *testing.T) {
			s, dir := usStatServer(t)
			file, text := fileToPutRight(t, dir, f.vm20)
			st, err := valuationModelSettings(s.modelPath())
			if err != nil {
				t.Fatal(err)
			}
			v, err := s.getStructure(httptest.NewRequest("GET", "/api/structure", nil))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range v.(structureResponse).Entities {
				if e.Name == "a" && len(e.Bases) == 0 {
					t.Error("Structure: entity a has no basis")
				}
			}
			if s.heldOn(&st, "us_stat")["a"] == "" {
				t.Error("New valuation: entity a is offered as free")
			}
			// a_stat's closes folder is a/closes; the name's default elsewhere.
			if err := os.WriteFile(file, []byte(strings.Replace(text, "closes: closes", "closes: ../valuations/n/closes", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := s.freeValuationStem(&st, filepath.Join(dir, "valuations"), "n"); got != "n_2" {
				t.Errorf("a new valuation shares a_stat's closes folder: %s", got)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if w := s.valuationWordsOf(modeltables.Valuation{Name: "a_stat", File: file}); w.setup == nil || w.basis != "us_stat" {
				t.Errorf("Used by does not read a_stat: %+v", w)
			}
			if skip, _, _ := s.runHistory(s.modelPath()); !skip[filepath.Join(dir, "a", "closes")] {
				t.Error("a copy of the model takes a_stat's closes")
			}
			// The shipped 2017 CSO its NPR reads, in a model of a_stat alone
			// (b_stat reads it too, and a line names it as a file).
			proj := filepath.Join(dir, "projection.yaml")
			model, _ := os.ReadFile(proj)
			os.WriteFile(proj, []byte("valuations:\n  - {name: a_stat, file: a/valuation.yaml}\nlines_of_business: []\n"), 0o644)
			if used, err := modeltables.UsedTables(modeltables.DiskReader, proj); err != nil || !slices.ContainsFunc(used.Tables, func(x modeltables.UsedTable) bool { return x.Prescribed == tables.CSO2017LoadedANB }) {
				t.Errorf("the tables in use leave out a_stat's shipped table (%v)", err)
			}
			os.WriteFile(proj, model, 0o644)
			book := filepath.Join(dir, "a", "closes", "2026-01-31", "results.xlsx")
			os.MkdirAll(filepath.Dir(book), 0o755)
			os.WriteFile(book, nil, 0o644)
			if real, _ := resolvedPath(book); !s.inCloses(real) {
				t.Error("a close's workbook is not opened")
			}
			if s.reportingWordsOf("a_stat") == nil {
				t.Error("the messages have no words")
			}
			if out := map[string]any{}; doJSON(t, s, http.MethodGet, "/api/reporting/stresses", nil, &out) != http.StatusOK {
				t.Errorf("the stresses: %v", out["error"])
			}
			if out := map[string]any{}; doJSON(t, s, http.MethodPost, "/api/valuations", map[string]any{"action": "rename", "name": "a_stat", "to": "a_new"}, &out) != http.StatusOK {
				t.Errorf("a_stat is not renamed: %v", out["error"])
			} else if now, _ := os.ReadFile(file); string(now) != text {
				t.Error("a rename wrote the valuation's file")
			}
		})
	}
}

// Each fault is put right in the app: the page opens, says once what is
// wrong and what it shows in its place, not in red, as Home does; a Save
// with nothing changed writes what is shown, and the file then loads.
func TestFilePutRight(t *testing.T) {
	for what, f := range filesToPutRight {
		t.Run(what, func(t *testing.T) {
			s, dir := usStatServer(t)
			file, text := fileToPutRight(t, dir, f.vm20)
			home, _ := s.homeValuations()
			if home[0].FileError || !strings.Contains(home[0].Error, f.says) {
				t.Errorf("Home says %q (red %v)", home[0].Error, home[0].FileError)
			}
			page := usStatPage(t, s, "a_stat")
			if got := fmt.Sprint(page["shared_note"]); !strings.Contains(got, f.says) || !strings.Contains(got, "Save writes it so.") {
				t.Errorf("the page says %q", got)
			}
			list, _, _ := strings.Cut(f.says, ":") // as the page titles the list's subpage
			if !slices.ContainsFunc(valuationSubs, func(x valuationSub) bool { return x.Basis == "us_stat" && x.Title == list }) {
				t.Errorf("no page is titled %q", list)
			}
			if now, _ := os.ReadFile(file); string(now) != text {
				t.Error("the file was written before a save")
			}
			saved := map[string]any{}
			if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{}}, &saved); code != http.StatusOK || saved["shared_note"] != nil {
				t.Errorf("saved: %d %v %v", code, saved["error"], saved["shared_note"])
			}
			if _, err := reporting.LoadSetup(file, "a_stat"); err != nil {
				t.Error(err)
			}
		})
	}
}

// The page's line says, once, what was done with a damaged file before: a
// close run on it took groups of one name as one, and the certifications
// and amounts given for the name stay with the first group.
func TestFileToPutRightSaysWhatItDid(t *testing.T) {
	const two = "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n"
	const first, ran = "Certifications and amounts given for “b1” are the first group's.", "A close run before version 0.3.1 took groups of one name as one group."
	for _, c := range []struct {
		vm20       string
		run        bool
		first, ran bool
	}{
		{two, false, false, false},
		{two + "    elections: {set_certified: [b1]}\n", false, true, false},
		{two + "    amounts: [{group: b1, pimr: 1}]\n", true, true, true},
		{"    exclusion_groups: [{name: b/1, blocks: [a_wl]}, {name: b__1, blocks: [a_ulsg]}]\n", true, false, false}, // never one group
		{"    amounts: [{group: a_term/term, pimr: 1}, {group: a_term/term, pimr: 2}]\n", true, false, false},
	} {
		s, dir := usStatServer(t)
		fileToPutRight(t, dir, c.vm20)
		if c.run {
			d := filepath.Join(dir, "a", "closes", "2026-01-31.tmp")
			if err := os.MkdirAll(filepath.Join(d, "results"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "period.yaml"), []byte("format_version: 1\nvaluation: a_stat\nvaluation_date: \"2026-01-31\"\nlabel: 2026 Q1\nprior: none\nbases: [us_stat]\nentities: [a]\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		note := fmt.Sprint(usStatPage(t, s, "a_stat")["shared_note"])
		if strings.Contains(note, first) != c.first || strings.Contains(note, ran) != c.ran {
			t.Errorf("%s(run %v): %q", c.vm20, c.run, note)
		}
	}
}
