package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reserves"
	"github.com/actuarigo/actuarigo/scenarios"
)

// TB4 §3 (TB4_sweep, D6): every YAML and CSV under
// testdata/ and examples/ opens, and opened and saved through the GUI with
// no edit is byte-identical. A YAML file of a kind the GUI opens as a
// document goes through GET and POST /api/doc as the page does; a CSV
// through the table page's reader and writer (readTableGrid, writeTableCSV:
// what Save on an untouched table page writes). The golden expected
// outputs are results, not inputs, and are left out.

// tb4DocKind is the document kind the GUI opens a file of kind as, ""
// for none.
func tb4DocKind(kind string) docKind {
	if k := docKindOf(kind); k != "" {
		return k
	}
	switch kind {
	case upgrade.KindGenerator:
		return docGenerator
	case upgrade.KindPortfolio:
		return docPortfolio
	case upgrade.KindStrategy:
		return docStrategy
	case upgrade.KindAssetClass:
		return docAssetClass
	}
	return ""
}

// tb4Known are the files that do not round-trip at the series' base
// (90d6ec8) either, each with what happens: outside the series (D6 is
// about what TB changes), reported for review in TB4's report. A file
// here that round-trips fails the test, so the list cannot go stale.
var tb4Known = map[string]string{
	// The document page refuses to save these override and fixture files
	// as they are (a message, nothing written).
	"testdata/examples_legacy/preneed/sens/all_lapse_up_10.yaml": "not saved: the lapse scalar's times: in an override",
	"testdata/gui_messages/fda_tenor.yaml":                       "not saved: the dynamic lapse's floor asked for",
	// SN1a's sensitivity fixtures, opened here as plain liability files
	// with no operators; their page opens them as sensitivities, and
	// TestSensitivityFixturesUntouchedSave saves them untouched.
	"testdata/gui_messages/sensitivity/sens/all_stress.yaml": "not saved: an every-product file's times: opened as a plain file",
	"testdata/rolled/iul_nosg.yaml":                          "not saved: secondary guarantees not a list",
	"testdata/us_stat/ag41_fda.yaml":                         "not saved: the minimum cash value rate's model805 block",
}

// runWritten reports a folder that opening or running the starter model
// writes into it (the result store, a valuation's closes, the output), as
// the app or the command line does when run on the model in a clone: the
// folders .gitignore leaves out under examples/starter/model/. They are
// not shipped files, so the walks pass over them.
func runWritten(p string) bool {
	slash := filepath.ToSlash(p)
	if !strings.Contains(slash, "examples/starter/model/") {
		return false
	}
	switch filepath.Base(p) {
	case "store", "closes", "output":
		return true
	}
	return false
}

func TestTB4EveryFileUntouchedSave(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"testdata", "examples", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	s := &Server{}
	var yamls, csvs []string
	for _, top := range []string{"testdata", "examples"} {
		filepath.WalkDir(filepath.Join(dir, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (strings.HasSuffix(p, filepath.Join("golden", "expected")) || runWritten(p)) {
				return filepath.SkipDir
			}
			switch strings.ToLower(filepath.Ext(p)) {
			case ".yaml", ".yml":
				yamls = append(yamls, p)
			case ".csv":
				csvs = append(csvs, p)
			}
			return nil
		})
	}
	sort.Strings(yamls)
	sort.Strings(csvs)
	counts := map[string]int{}
	known := map[string]string{} // the known files met, and what happened
	bad := func(p, what string) {
		r := filepath.ToSlash(rel(dir, p))
		if _, ok := tb4Known[r]; ok {
			known[r] = what
			return
		}
		t.Errorf("%s: %s", r, what)
	}
	for _, p := range yamls {
		kf, _ := upgrade.KindOfFile(p)
		kind := tb4DocKind(kf)
		if kind == "" {
			counts["yaml, no document page ("+kf+")"]++
			continue
		}
		before, _ := os.ReadFile(p)
		d, ok := tb4GetDoc(s, kind, p)
		if !ok {
			bad(p, "does not open as "+string(kind)+": "+d.Path)
			continue
		}
		out := apiSaveDoc(t, s, reqFrom(d, ""))
		if out["saved"] != true {
			bad(p, fmt.Sprintf("not saved (%s): %v", kind, out["errors"]))
			continue
		}
		after, _ := os.ReadFile(p)
		if v, _ := yamlx.Version(before); v < yamlx.FormatVersion && slices.Contains(versionedKinds, kind) {
			before, _, _ = upgrade.Text(before, string(kind))
		}
		if !bytes.Equal(before, after) {
			bad(p, fmt.Sprintf("open and save (%s) changed the file: %s", kind, firstDiff(before, after)))
			continue
		}
		counts["yaml, "+string(kind)]++
	}
	for _, p := range csvs {
		orig, _ := os.ReadFile(p)
		g := readTableGrid(p)
		if g.Error != "" {
			bad(p, "the table page cannot read it: "+g.Error)
			continue
		}
		if g.TooLarge {
			counts["csv, too large for the table page (read only)"]++
			continue
		}
		w, err := writeTableCSV(orig, g.Header, g.Rows)
		if err != nil {
			bad(p, err.Error())
			continue
		}
		if !bytes.Equal(w, orig) {
			bad(p, fmt.Sprintf("written back with no edit differs: %q", firstBytes(w)))
			continue
		}
		counts["csv"]++
	}
	for _, k := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%4d %s", counts[k], k)
	}
	for _, k := range slices.Sorted(maps.Keys(tb4Known)) {
		if what, ok := known[k]; ok {
			t.Logf("known (as at the base): %s: %s", k, what)
		} else {
			t.Errorf("%s round-trips now (or is gone): take it off tb4Known", k)
		}
	}
	if counts["csv"] < 100 || counts["yaml, liability"] < 50 {
		t.Errorf("too few files round-tripped: %v", counts)
	}
}

// tb4GetDoc opens a document as GET /api/doc does; false when it does not
// open (the answer in the returned Path).
func tb4GetDoc(s *Server, kind docKind, path string) (docResp, bool) {
	rec := httptest.NewRecorder()
	q := url.Values{"kind": {string(kind)}, "path": {path}, "product": {""}}
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+q.Encode(), nil))
	var out docResp
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		return docResp{Path: strings.TrimSpace(rec.Body.String())}, false
	}
	return out, true
}

// TB4 §3: every YAML under testdata/ and examples/ of a kind with no
// document page loads through its own loader: an in-force or holdings
// file format, a reserves basis, interest and index scenario sets, a
// market snapshot, a regime plan, a reporting setup, an asset overlay.
// A file no loader reads on its own (a plan's pack or rule, a reporting
// fixture's expected values, a class file read through its portfolio) is
// read as strict YAML. The in-force formats in testdata/inforce_bad are
// the loaders' refusals on purpose: each must not load. The Method II
// reserve fixture must also refuse direct loading. Its statutory close
// accepts the file and excludes the affected record separately.
func TestTB4EveryOtherYAMLLoads(t *testing.T) {
	var paths []string
	for _, top := range []string{"../../testdata", "../../examples"} {
		filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (strings.HasSuffix(p, filepath.Join("golden", "expected")) || runWritten(p)) {
				return filepath.SkipDir
			}
			if strings.HasSuffix(p, ".yaml") {
				paths = append(paths, p)
			}
			return nil
		})
	}
	counts := map[string]int{}
	for _, p := range paths {
		kf, _ := upgrade.KindOfFile(p)
		if tb4DocKind(kf) != "" {
			continue // opened and saved by TestTB4EveryFileUntouchedSave
		}
		r := filepath.ToSlash(strings.TrimPrefix(p, "../../"))
		base := filepath.Base(p)
		var how string
		var err error
		switch {
		case kf == upgrade.KindLayout || strings.Contains(r, "/inforce_bad/"):
			how = "file format"
			if _, err = projection.LoadInforceLayout(p); err != nil {
				if _, e2 := assets.LoadLayout(p); e2 == nil {
					err = nil
				}
			}
		case kf == upgrade.KindRegimePlan:
			how = "regime plan"
			_, err = plan.Load(p)
		case kf == upgrade.KindValuation:
			how = "valuation file"
			_, err = reporting.LoadSetup(p, "v")
		case kf == upgrade.KindMarket:
			how = "market snapshot"
			_, err = scenarios.LoadSnapshot(p)
		case kf == upgrade.KindAssetOverlay:
			how = "asset overlay"
			_, err = assets.LoadOverlay(p)
		case kf == upgrade.KindValuationBasis:
			// Read by a us_stat reserves basis (reserves.Load of the file
			// naming it); on its own, as YAML with its extends chain.
			how = "valuation basis (YAML with its extends)"
			_, _, _, err = yamlx.LoadMerged(p, nil)
		case strings.HasPrefix(base, "interest_scenarios"):
			how = "interest scenarios"
			_, err = scenarios.LoadInterestRates(p)
		case strings.HasPrefix(base, "index_scenarios"):
			how = "index scenarios"
			_, err = scenarios.LoadIndexLevels(p)
		case strings.Contains(base, "reserves") || strings.Contains(r, "/reserves/"):
			how = "reserves basis"
			_, err = reserves.Load(p)
		default:
			how = "strict YAML (no loader of its own)"
			var v any
			_, err = yamlx.Load(p, &v)
		}
		if r == "testdata/reporting/us_stat_all_products/refused/ul_method_ii_reserves.yaml" {
			const reason = "AG 38 method_ii is not implemented; premium-pattern search and multiple charge sets must not be approximated by Method I"
			if err == nil || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: expected the direct-load refusal %q, got %v", r, reason, err)
			}
			counts["refused on purpose"]++
			continue
		}
		if strings.Contains(r, "/inforce_bad/") || r == "testdata/gui_messages/broken.yaml" {
			if err == nil {
				t.Errorf("%s: a fixture that must not load loads", r)
			}
			counts["refused on purpose"]++
			continue
		}
		if err != nil {
			t.Errorf("%s (%s): %v", r, how, err)
			continue
		}
		counts[how]++
	}
	for _, k := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%4d %s", counts[k], k)
	}
}
