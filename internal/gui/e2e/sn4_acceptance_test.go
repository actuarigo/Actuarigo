//go:build e2e && sweep

package e2e

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// SN4 §5 (P13): every sensitivities file under testdata/ and examples/
// loads, and each the shipped runs read (tools/run_outputs.sh's
// *_sensitivity and new business runs, and the preneed starter's), opened
// on the new pages and saved with no edit, is byte-identical, every file it
// names with it. (Each run's sensitivity_summary.csv byte-identical against
// main is the output comparison's: tools/compare_outputs.sh.)

// sn4LoadOpen are the sensitivities files that do not load, each with why.
var sn4LoadOpen = map[string]string{
	"testdata/gui_emitted/sensitivities_nb.yaml": "pre-existing against main (afbdd41 refuses it the same way): the GUI-emitted copy of the new business sensitivities names a sales plan override with no new_business plan of its own; it is a fixture of what the GUI wrote, not a file a run reads",
}

func TestSN4EverySensitivitiesFileLoads(t *testing.T) {
	var files []string
	for _, root := range []string{"testdata", "examples"} {
		filepath.WalkDir(filepath.Join("../../..", root), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && regexp.MustCompile(`^sensitivities.*\.yaml$`).MatchString(d.Name()) {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(files) < 30 {
		t.Fatalf("only %d sensitivities files found", len(files))
	}
	for _, f := range files {
		rel, _ := filepath.Rel("../../..", f)
		_, err := runner.LoadSensitivities(f)
		switch why, listed := sn4LoadOpen[rel]; {
		case err != nil && listed:
			t.Logf("SN4 exception (%s): %s: %v", why, rel, err)
		case err != nil:
			t.Errorf("%s does not load: %v", rel, err)
		case listed:
			t.Errorf("%s loads now: take it off sn4LoadOpen", rel)
		}
	}
	t.Logf("%d sensitivities files load", len(files))
}

// sn4Family is a run of tools/run_outputs.sh that reads a sensitivities
// file: its projection (the script's own lines, as the script writes them)
// and the file.
type sn4Family struct{ name, projection, sens string }

// sn4Families reads tools/run_outputs.sh: each block writing a
// projection ({ header; line …; } >"$CFG/<name>.yaml") and each run naming
// a sensitivities file.
func sn4Families(t *testing.T) []sn4Family {
	t.Helper()
	raw, err := os.ReadFile("../../../tools/run_outputs.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	header := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"
	projections := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)\{\n\theader\n(.*?)\} >"\$CFG/(\w+)\.yaml"`).FindAllStringSubmatch(script, -1) {
		var b strings.Builder
		b.WriteString(header)
		for _, l := range strings.Split(strings.TrimSpace(m[1]), "\n") {
			f := strings.Fields(strings.TrimSpace(l))
			if len(f) < 6 || f[0] != "line" {
				continue
			}
			f = f[1:]
			fmt.Fprintf(&b, "  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: inforce/%s\n    assumptions: %s\n", f[0], f[1], f[2], f[3], f[4])
			if len(f) >= 6 && f[5] != `""` {
				fmt.Fprintf(&b, "    reserves: %s\n", strings.NewReplacer(`"`, "", "$TD/", "", "$CFG/", "").Replace(f[5]))
			}
			if len(f) >= 7 {
				fmt.Fprintf(&b, "    reinsurance: %s\n", f[6])
			}
		}
		projections[m[2]] = b.String()
	}
	var out []sn4Family
	for _, m := range regexp.MustCompile(`run (\w+) -projection "\$(CFG|TD)/(\w+)\.yaml".* -sensitivities "\$TD/(\S+)"`).FindAllStringSubmatch(script, -1) {
		p := projections[m[3]]
		if m[2] == "TD" {
			p = "@" + m[3] + ".yaml" // the fixture's own projection
		}
		if p == "" {
			t.Fatalf("run %s: no projection %s", m[1], m[3])
		}
		out = append(out, sn4Family{m[1], p, m[4]})
	}
	return out
}

// sn4TreeSums are the checksums of every file under dir (the outputs
// left out).
func sn4TreeSums(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "out" || d.Name() == "golden") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			raw, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[rel] = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		return nil
	})
	return out
}

// sn4OpenSaveAll opens every page of every sensitivity of the run's file,
// its sections, sub-pages and list items (every link within the
// sensitivity's pages, as the walk follows them; at most 60 a file), and
// clicks Save on each with no edit. (A new-sales plan override, lines:
// {x: {new_business: …}}, has no page: P15. The new business runs' file
// holds only that.)
func sn4OpenSaveAll(t *testing.T, e *env) int {
	t.Helper()
	var routes []string
	e.open("/sensitivities/all")
	e.js(`(async () => { const { api } = await import("./api.js"); const { model } = await import("./model.js"); const { sensFile } = await import("./pages/sensitivities.js");
		const m = await model(true); const { path } = await sensFile(m.st); const d = await api.doc("sensitivities", path, "", true);
		const enc = encodeURIComponent, out = [];
		for (const s of d.values.sensitivities || []) {
			const n = "/sensitivity/" + enc(s.name);
			for (const [l, f] of s.lines || []) if (typeof f === "string") out.push(n + "/product/" + enc(l));
			if (s.all_lines) out.push(n + "/products");
			for (const [p] of s.portfolios || []) out.push(n + "/portfolio/" + enc(p));
			if (s.all_portfolios) out.push(n + "/portfolios");
			if (s.financials) out.push(n + "/financials");
			if (s.strategy) out.push(n + "/strategy");
		}
		return out; })()`, &routes)
	pages := 0
	for _, r := range routes {
		queue := []string{r}
		for i := 0; i < len(queue) && i < 60; i++ {
			e.walkRoute(queue[i])
			e.quietPage()
			var links []string
			e.js(`[...new Set([...document.querySelectorAll("#rail a[href], #main a[href]")].map(a => a.getAttribute("href")).filter((h) => h.startsWith("#"+`+jsString(r+"/")+`)).map((h) => h.slice(1).split("?")[0]))]`, &links)
			for _, l := range links {
				if !slices.Contains(queue, l) {
					queue = append(queue, l)
				}
			}
			var hasSave bool
			e.js(`!!document.getElementById("btnSave")`, &hasSave)
			if hasSave {
				var saved bool
				e.js(saveClick, &saved)
			}
			pages++
		}
	}
	e.noErrors("SN4 §5 open and save")
	return pages
}

// sn4SaveOpen are the files a save with no edit changes today, each with
// why. The format_version 1 fixtures (testdata/v1/, actuarigo upgrade's)
// are written at the current format on their first save: pre-existing, as
// main before the series (afbdd41) saves any older-format file in the
// current one (internal/gui/docapi.go emitDocText, lines 568–574:
// upgrade.Text before the patch).
var sn4SaveOpen = map[string]string{}

const sn4WhyV1 = "pre-existing (main afbdd41, docapi.go emitDocText): a format_version 1 fixture (actuarigo upgrade's): the save writes its override files at format 2 (format_version: 2 and the v1 key moves), each then its upgraded twin in testdata/sens/"

func init() {
	for _, f := range []string{"", "_bonus", "_chargebacks", "_endowment", "_endowment_par", "_fia", "_glwb", "_iswl", "_iul", "_loans", "_modprem", "_riders", "_ulsg"} {
		sn4SaveOpen["testdata/v1/sensitivities"+f+".yaml"] = sn4WhyV1
	}
	for _, f := range []string{"", "_bonus", "_chargebacks", "_endowment", "_endowment_par", "_fia", "_glwb", "_iswl", "_iul", "_loans", "_modprem", "_riders", "_ulsg"} {
		if sn4NotOpened["testdata/gui_emitted/sensitivities"+f+".yaml"] == "" {
			sn4NotOpened["testdata/gui_emitted/sensitivities"+f+".yaml"] = "a fixture of what the GUI writes (the GUI tests compare it as text): the override files it names are not beside it, so a page opens on a missing file and its Save writes one"
		}
	}
}

// sn4NotOpened are the sensitivities files under testdata/ and examples/
// that are not opened on the pages, each with why.
var sn4NotOpened = map[string]string{
	"testdata/gui_emitted/sensitivities_nb.yaml": "does not load (sn4LoadOpen)",
}

// sn4OpenCase is a sensitivities file opened on the pages: a run of the
// projection (a file under testdata/, or a run_outputs.sh projection's
// text) with that file.
type sn4OpenCase struct{ file, projFile, projection string }

func TestSN4OpenSaveUntouched(t *testing.T) {
	parallel(t)
	// The projection each testdata sensitivities file runs on: run_outputs.sh's.
	family := map[string]sn4Family{}
	for _, f := range sn4Families(t) {
		if _, ok := family[f.sens]; !ok {
			family[f.sens] = f
		}
	}
	var cases []sn4OpenCase
	var files []string
	for _, root := range []string{"testdata"} {
		filepath.WalkDir(filepath.Join("../../..", root), func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() && d.Name() == "expected" {
				return filepath.SkipDir
			}
			if err == nil && !d.IsDir() && regexp.MustCompile(`^sensitivities.*\.yaml$`).MatchString(d.Name()) {
				rel, _ := filepath.Rel("../../../testdata", p)
				files = append(files, rel)
			}
			return nil
		})
	}
	for _, rel := range files {
		base := filepath.Base(rel)
		c := sn4OpenCase{file: rel}
		switch dir := filepath.Dir(rel); {
		case sn4NotOpened["testdata/"+rel] != "":
			continue
		case dir == "golden/inputs":
			c.projFile = "golden/inputs/projection_par.yaml" // the drift test's par run (internal/drift)
		case dir == "upgrade_assets/trading":
			c.projFile = "upgrade_assets/trading/projection.yaml"
		case dir == "gui_messages/sensitivity" || base == "sensitivities.yaml" && (dir == "." || dir == "v1"):
			c.projFile = "projection.yaml"
		default:
			f, ok := family[base]
			if !ok {
				sn4NotOpened["testdata/"+rel] = "no run reads it or its namesake"
				continue
			}
			if strings.HasPrefix(f.projection, "@") {
				c.projFile = f.projection[1:]
			} else {
				c.projection = f.projection
			}
		}
		cases = append(cases, c)
	}
	for _, k := range slices.Sorted(maps.Keys(sn4NotOpened)) {
		t.Logf("SN4 not opened (%s): %s", sn4NotOpened[k], k)
	}
	run1 := func(t *testing.T, name string, e *env, root string) {
		before := sn4TreeSums(root)
		n := sn4OpenSaveAll(t, e)
		after := sn4TreeSums(root)
		var changed []string
		for _, k := range slices.Sorted(maps.Keys(before)) {
			if after[k] != before[k] {
				changed = append(changed, k)
			}
		}
		for k := range after {
			if _, ok := before[k]; !ok {
				changed = append(changed, k+" (new)")
			}
		}
		for _, k := range changed {
			raw, _ := os.ReadFile(filepath.Join(root, strings.TrimSuffix(k, " (new)")))
			t.Logf("%s now reads:\n%s", k, raw)
		}
		// A format_version 1 fixture is saved at format 2: its keys and
		// values are its upgraded twin's in testdata/sens/ (comments and
		// blank lines aside).
		keys := func(b []byte) string {
			var out []string
			for _, l := range strings.Split(string(b), "\n") {
				if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
					out = append(out, l)
				}
			}
			return strings.Join(out, "\n")
		}
		if sn4SaveOpen[name] == sn4WhyV1 {
			for _, k := range changed {
				now, _ := os.ReadFile(filepath.Join(root, k))
				twin, err := os.ReadFile(filepath.Join("../../../testdata", strings.TrimPrefix(k, "v1/")))
				if err != nil || keys(now) != keys(twin) {
					t.Errorf("%s: saved, it is not its upgraded twin testdata/%s", k, strings.TrimPrefix(k, "v1/"))
				}
			}
		}
		switch why, listed := sn4SaveOpen[name]; {
		case len(changed) > 0 && listed:
			t.Logf("SN4 exception (%s): %v", why, changed)
		case len(changed) > 0:
			t.Errorf("opened and saved with no edit, %d pages: changed %v", n, changed)
		case listed:
			t.Errorf("no file changes now: take %s off sn4SaveOpen", name)
		}
		t.Logf("%s: %d pages opened and saved, %d files unchanged", name, n, len(before))
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			proj := c.projection
			if proj == "" {
				proj = e2eProjection
			}
			first := newEnvWith(t, proj)
			// The script's own reserves file for account value lines.
			os.WriteFile(filepath.Join(first.td, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
			runFile := filepath.Join(first.td, "e2e_run.yaml")
			raw, _ := os.ReadFile(runFile)
			run := strings.Replace(string(raw), "sensitivities: sensitivities.yaml", "sensitivities: "+c.file, 1)
			if c.projFile != "" {
				run = strings.Replace(run, "projection: e2e_projection.yaml", "projection: "+c.projFile, 1)
			}
			os.WriteFile(runFile, []byte(run), 0o644)
			e := newEnvOnWithTimeout(t, filepath.Dir(first.td), sn4Lifetime)
			run1(t, "testdata/"+c.file, e, first.td)
		})
	}
	t.Run("testdata/examples_legacy/preneed/sensitivities.yaml", func(t *testing.T) {
		e, model := newStarterEnv(t, "preneed")
		run1(t, "testdata/examples_legacy/preneed/sensitivities.yaml", e, model)
	})
}
