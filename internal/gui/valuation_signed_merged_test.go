package gui

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// A close v0.3.0 signed on two exclusion test groups of one name, which it
// took as one group: its Results open, though a run now refuses its file and
// nobody can put a signed copy right; and once the valuation's own file is
// put right the next close runs, its analysis of change ties and shows the
// correction as Model and methodology changes. The signed close is made as
// v0.3.0 made it: run on the one group the two were, its copy of the file
// the one with two. Its curves file too holds what is now refused (two shock
// sets sharing a result file's name).
func TestCloseSignedOnTwoGroupsOfOneName(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const two, one, right = "{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}", "{name: b1, blocks: [a_wl, a_ulsg]}", "{name: b1, blocks: [a_wl]}, {name: b2, blocks: [a_ulsg]}"
	s, dir := usStatServer(t)
	file, text := fileToPutRight(t, dir, "    exclusion_groups: ["+two+"]\n    subgroups: [{name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}]\n")
	text = strings.Replace(text, "horizon_years: 60", "horizon_years: 3", 1)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj, ctx := filepath.Join(dir, "projection.yaml"), context.Background()
	open := func() *period.Folder {
		t.Helper()
		setup, err := reporting.LoadSetup(file, "a_stat")
		if err != nil {
			t.Fatal(err)
		}
		f, err := period.Open(setup, proj, session.Options("test", nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	run := func(f *period.Folder, date, prior string, files map[string][]string) *period.Period {
		t.Helper()
		p, err := f.New(period.Model{Projection: proj, Files: files}, date, prior)
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Run(ctx)
		if err != nil || len(res.Open)+len(res.Failed) != 0 { // a residual that does not tie is an open requirement
			t.Fatalf("the close of %s: %v %+v", date, err, res)
		}
		return p
	}

	write(file, strings.Replace(text, two, one, 1))
	f := open()
	first := run(f, "2026-01-31", "", nil)
	st, err := store.Open(f.StoreDir)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := first.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	market, err := os.ReadFile(filepath.Join(dir, "market", "2026-01-31.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	swapped := 0
	for name, body := range map[string]string{"a/valuation.yaml": text, "market/2026-01-31.yaml": string(market) + "  a/1: {curve: rf, deterministic: ny7}\n  a__1: {curve: rf, deterministic: ny7}\n"} {
		h, size, err := st.Put(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range inputs {
			if !strings.HasSuffix(filepath.ToSlash(in.File), name) {
				continue
			}
			swapped++
			for _, x := range []string{"inputs.csv", "period.yaml"} {
				raw, err := os.ReadFile(filepath.Join(first.Dir, x))
				if err != nil {
					t.Fatal(err)
				}
				raw = bytes.ReplaceAll(raw, fmt.Appendf(nil, "%s,%d", in.Hash, in.Size), fmt.Appendf(nil, "%s,%d", h, size))
				write(filepath.Join(first.Dir, x), strings.ReplaceAll(string(raw), string(in.Hash), string(h)))
			}
		}
	}
	if swapped < 2 {
		t.Fatalf("%d inputs swapped", swapped)
	}
	if first, err = f.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	}
	if err := first.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	write(file, text)

	results := func(when string) {
		t.Helper()
		page := map[string]any{}
		if code := doJSON(t, s, http.MethodGet, "/api/valuation?name=a_stat&close=2026-01-31", nil, &page); code != http.StatusOK {
			t.Fatalf("%s: %d %v", when, code, page["error"])
		}
		shown, _ := page["results"].(map[string]any)
		if shown == nil || shown["empty"] != nil && shown["empty"] != "" || !strings.Contains(fmt.Sprint(shown), "a_ulsg") {
			t.Errorf("%s the signed close's Results: %.600v", when, shown)
		}
	}
	results("before the file is put right,")

	write(file, strings.Replace(text, two, right, 1))
	results("once it is,")
	rules := filepath.Join(dir, "a", "asset_rules.yaml")
	raw, err := os.ReadFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	write(rules, strings.ReplaceAll(string(raw), "naic/2026-01-31/", "naic/2027-01-31/"))
	next := run(open(), "2027-01-31", "2026-01-31", map[string][]string{"market": {filepath.Join(dir, "market", "2027-01-31.yaml")}})
	raw, err = os.ReadFile(filepath.Join(next.Dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.Comment = '#'
	rows, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// a_ulsg had no deterministic reserve of its own while b1 was one group:
	// all of it is the correction, and none of it an opening balance.
	correction := 0.0
	for _, r := range rows { // basis, entity, block, unit, component, row, name, value, …
		if r[2] != "a_ulsg" || r[4] != "vm20.dr" || r[8] != "" {
			continue
		}
		v, _ := strconv.ParseFloat(r[7], 64)
		switch {
		case r[5] == "opening" && v != 0:
			t.Errorf("a_ulsg opens with a deterministic reserve of its own: %v", r)
		case r[6] == "Model and methodology changes":
			correction += v
		}
	}
	if math.Abs(correction) < 1000 {
		t.Errorf("Model and methodology changes: %.2f, want the correction", correction)
	}
}
