package period

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// A close signed on a file a run now refuses (two groups of one name) is
// read as its run read it, the two as one: nobody can put a signed copy
// right, and the next close's analysis of change and the close's own pages
// read it. Its valuation's closes folder is still seen by the retention of
// another valuation's sign-off. A run of the copy is refused.
func TestPastCloseReadAsRun(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "testdata", "reporting"), os.DirFS(filepath.Join(repo, "testdata", "reporting"))); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "testdata", "reporting", "us_stat_two_entities")
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const sets = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	if !strings.Contains(string(raw), sets) {
		t.Fatal("the fixture moved")
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), sets, "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n    amounts: [{group: b1, pimr: 1}, {group: b1, pimr: 2}]\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "projection.yaml")
	if _, _, _, err := OpenClose(proj, "a_stat", "2026-01-31"); err == nil || !strings.Contains(err.Error(), `group name "b1" is used twice`) {
		t.Errorf("a run opens the copy: %v", err)
	}
	for _, name := range []string{"a_stat", "b_stat"} {
		_, setup, _, err := OpenCloseAsRun(proj, name, "2026-01-31")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c := setup.USStat.Chapters["vm20"]; name == "a_stat" && (!setup.AsRun || len(c.ExclusionGroups) != 2 || c.ExclusionGroups[1].Name != "b1" || c.Amounts["b1"].PIMR != 1) {
			t.Errorf("read as %+v", c)
		}
	}
	// The current close's own run is refused by its prepare, before the
	// analysis of change reads anything: that reading takes two groups of one
	// name as one, and only this order keeps a current file from it. Its
	// inspection for display is not refused; one with the ladder is.
	damaged, _ := os.ReadFile(file)
	os.WriteFile(file, raw, 0o644)
	own, err := reporting.LoadSetup(file, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	ladder := &inspectionLadder{}
	af, err := Open(own, proj, Options{Version: "test", Workers: 1, Ladder: ladder})
	if err != nil {
		t.Fatal(err)
	}
	p, err := af.New(Model{Projection: proj}, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	swapInput(t, af, p, "a/valuation.yaml", damaged)
	if _, err := p.Run(context.Background()); err == nil || !strings.Contains(err.Error(), `group name "b1" is used twice`) || ladder.calls != 0 {
		t.Errorf("a run of the copy: %v (the analysis of change built %d times)", err, ladder.calls)
	}
	if _, err := p.Inspect(); err == nil || ladder.calls != 0 {
		t.Errorf("an inspection with the ladder: %v (%d)", err, ladder.calls)
	}
	if _, err := p.InspectForDisplay(); err != nil {
		t.Errorf("an inspection for display: %v", err)
	}
	os.WriteFile(file, damaged, 0o644)
	setup, err := reporting.LoadSetup(filepath.Join(dir, "b", "valuation.yaml"), "b_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(setup, proj, Options{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.chains(); err != nil || len(got) != 2 || filepath.Clean(got[1]) != filepath.Join(dir, "a", "closes") {
		t.Errorf("the closes folders retention sees: %v %v", got, err)
	}
}

// swapInput puts text in place of the input file ending in name in p's
// snapshot, as a close an earlier version made on that text holds it.
func swapInput(t *testing.T, f *Folder, p *Period, name string, text []byte) {
	t.Helper()
	h, size, err := f.st.Put(bytes.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		if !strings.HasSuffix(filepath.ToSlash(in.File), name) {
			continue
		}
		for _, file := range []string{"inputs.csv", "period.yaml"} {
			path := filepath.Join(p.Dir, file)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			was := string(in.Hash)
			if file == "inputs.csv" {
				raw = bytes.ReplaceAll(raw, fmt.Appendf(nil, "%s,%d", was, in.Size), fmt.Appendf(nil, "%s,%d", h, size))
			}
			if err := os.WriteFile(path, bytes.ReplaceAll(raw, []byte(was), []byte(h)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	t.Fatalf("no input %s", name)
}
