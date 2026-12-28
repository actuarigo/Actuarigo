package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-378: a table picked outside the model is copied into its tables
// folder (never over another file) and the copy is the answer; one inside
// the model is the answer itself; one that cannot be copied is refused in
// plain words, nothing written.
func TestTablePick(t *testing.T) {
	s, cfg := emptyModelServer(t)
	root := filepath.Dir(cfg)
	out := t.TempDir()
	const one, two = "sex,value\nM,0.01\nF,0.02\n", "sex,value\nM,0.03\nF,0.04\n"
	pick := func(file string) (r tablePickResp, code int, body string) {
		t.Helper()
		raw, _ := json.Marshal(tablePickReq{File: file})
		rec := httptest.NewRecorder()
		handle(s.tablePick)(rec, httptest.NewRequest("POST", "/api/tables/pick", bytes.NewReader(raw)))
		json.Unmarshal(rec.Body.Bytes(), &r)
		return r, rec.Code, rec.Body.String()
	}
	const later = " Later changes to the original file do not reach the model."
	put := func(p, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tables := filepath.Join(root, "tables")
	a := put(filepath.Join(out, "a", "rates.csv"), one)
	for _, c := range []struct{ name, file, want, words string }{
		{"copied", a, "rates.csv", "Copied rates.csv into this model's tables." + later},
		{"the same table again", a, "rates.csv", "This model's tables already have this table, as rates.csv: that copy is used." + later},
		{"another table of the name", put(filepath.Join(out, "b", "rates.csv"), two), "rates_2.csv", "Copied rates.csv into this model's tables as rates_2.csv: the model already has a different rates.csv." + later},
		{"beside the model, its name the longer", put(filepath.Join(root+"2", "beside.csv"), one), "beside.csv", "Copied beside.csv into this model's tables." + later},
	} {
		r, code, body := pick(c.file)
		if code != http.StatusOK || r.File != filepath.Join(tables, c.want) || r.Root != root || r.Words != c.words {
			t.Errorf("%s: %d %s", c.name, code, body)
			continue
		}
		have, _ := os.ReadFile(r.File)
		if from, _ := os.ReadFile(c.file); string(have) != string(from) || len(have) == 0 {
			t.Errorf("%s: the copy holds %q, the file %q", c.name, have, from)
		}
	}
	// A later change to the original stays outside.
	put(a, two+"X,0.05\n")
	if have, _ := os.ReadFile(filepath.Join(tables, "rates.csv")); string(have) != one {
		t.Errorf("the copy changed with the original: %q", have)
	}
	count := func() int { es, _ := os.ReadDir(tables); return len(es) }
	n := count()
	for _, p := range []string{put(filepath.Join(cfg, "in.csv"), one), put(filepath.Join(root, "other", "in.csv"), one), filepath.Join(tables, "rates.csv")} {
		if r, code, body := pick(p); code != http.StatusOK || r.File != p || r.Words != "" {
			t.Errorf("inside the model, %s: %d %s", p, code, body)
		}
	}
	big := put(filepath.Join(out, "big.csv"), "")
	if err := os.Truncate(big, yamlx.MaxTableBytes+1); err != nil {
		t.Fatal(err)
	}
	for file, why := range map[string]string{ // (one not found is an error: red)
		big: "it is larger than 100 MB, the most a table may be",
		put(filepath.Join(out, "notes.txt"), one): "it is not a CSV file",
		filepath.Join(out, "gone.csv"):            "it cannot be found or read",
	} {
		r, code, body := pick(file)
		if gone := filepath.Base(file) == "gone.csv"; (code != http.StatusOK) != gone || r.File != "" || (r.Refused != "") == gone || !strings.Contains(body, filepath.Base(file)+" was not added: "+why) {
			t.Errorf("%s: %d %s", file, code, body)
		}
	}
	if count() != n {
		t.Errorf("%d files in tables, want %d", count(), n)
	}
}

// Inside goes by whole folder names; on Windows by either separator and
// either case.
func TestInsideModel(t *testing.T) {
	type c struct {
		root, file string
		want       bool
	}
	cases := []c{{"/m/a", "/m/a/t.csv", true}, {"/m/a", "/m/a/sub/t.csv", true}, {"/m/a", "/m/ab/t.csv", false}, {"/m/a", "/m/t.csv", false}, {"/m/a", "/m/a", false}, {"/m/a", "/m/a/..t.csv", true}}
	if runtime.GOOS == "windows" {
		cases = []c{{`C:\m\a`, `C:\m\a\t.csv`, true}, {`C:\m\a`, `c:/m/a/sub/t.csv`, true}, {`C:\m\a`, `C:\m\ab\t.csv`, false}, {`C:\m\a`, `D:\m\a\t.csv`, false}}
	}
	for _, x := range cases {
		if got := modeltables.Inside(x.root, x.file); (got == x.file) != x.want || !x.want && got != "" {
			t.Errorf("%s in %s: %q", x.file, x.root, got)
		}
	}
}

// A table of a model opened through a link to its folder, picked by its real
// path or the other way round, is the model's own: named under the folder
// the model was opened by, never copied.
func TestTablePickThroughLink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.MkdirAll(filepath.Join(real, "tables"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "tables", "t.csv"), []byte("sex,value\nM,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no links here: ", err)
	}
	for _, x := range [][2]string{{link, real}, {real, link}, {link, link}} {
		if got, want := modeltables.Inside(x[0], filepath.Join(x[1], "tables", "t.csv")), filepath.Join(x[0], "tables", "t.csv"); got != want {
			t.Errorf("model %s, picked in %s: %q, want %q", x[0], x[1], got, want)
		}
	}
}

// namedInPlace are the files the documents name that are not tables: picked
// outside the model, each is named where it is (owner, 2026-12-22: in-force,
// scenario and holdings files are not copied).
var namedInPlace = []string{
	"airg.mean_reversion_point.history",
	"airg.parameters",
	"asset_portfolios[].assumptions",
	"asset_portfolios[].classes[].assumptions",
	"asset_portfolios[].classes[].cashflows[].file",
	"asset_portfolios[].classes[].cashflows[].layout",
	"asset_portfolios[].classes[].companions[].file",
	"asset_portfolios[].classes[].companions[].layout",
	"asset_portfolios[].classes[].file",
	"asset_portfolios[].classes[].layout",
	"asset_strategies[].file",
	"cells",
	"cells_layout",
	"curves[].file",
	"file",
	"financials",
	"lines_of_business[].assumptions",
	"lines_of_business[].fund_by_deposit_year",
	"lines_of_business[].inforce",
	"lines_of_business[].inforce_layout",
	"lines_of_business[].ledger",
	"lines_of_business[].new_business",
	"lines_of_business[].nonforfeiture",
	"lines_of_business[].reinsurance",
	"lines_of_business[].statutory_basis",
	"nonforfeiture",
	"out",
	"output.index",
	"output.interest",
	"output.stats",
	"projection",
	"scenarios.index",
	"scenarios.interest",
	"sensitivities",
	"sensitivities[].all_lines",
	"sensitivities[].all_portfolios",
	"sensitivities[].financials",
	"starting_curve.file",
	"store",
	"structure.blocks",
	"structure.entities",
	"structure.segments",
	"universe.file",
	"universe.layout",
	"us_stat.vm20.asset_rules",
}

// Every file a document's schema names is a table, copied into the model when
// picked outside it, or on namedInPlace: a new one fails until it is placed. An
// asset rules file's files (the loader's own list) are all tables.
func TestTableFilesDeclared(t *testing.T) {
	seen := map[string]bool{}
	var walk func(kind docKind, prefix string, fields []assumptionField)
	walk = func(kind docKind, prefix string, fields []assumptionField) {
		for _, f := range fields {
			key := prefix + f.Key
			walk(kind, key+"[].", f.Item)
			if f.Kind != kindPath && f.Kind != kindVPath {
				continue
			}
			other := slices.Contains(namedInPlace, key)
			seen[key], seen[key[strings.LastIndex(key, ".")+1:]] = true, true
			if f.IsTable == other {
				t.Errorf("%s: %s names a file: a table (tableFileKeys, or its meta.Table) or on namedInPlace, exactly one", kind, key)
			}
			if !f.IsTable && slices.Contains(assets.OverlayPathKeys, key) {
				t.Errorf("%s: %s is a table the asset rules read", kind, key)
			}
		}
	}
	for kind, sch := range documentSchemas {
		walk(kind, "", sch.Fields)
	}
	walk("product", "", assumptionFields)
	for _, k := range slices.Concat(namedInPlace, tableFileKeys, assets.OverlayPathKeys) {
		if !seen[k] {
			t.Errorf("%s is listed, and no document names a file by it", k)
		}
	}
}
