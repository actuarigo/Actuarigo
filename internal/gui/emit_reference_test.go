package gui

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The emitter reference: every fixture the GUI can open, loaded and emitted
// the way the page saves it with no edit, as golden files under
// testdata/gui_emitted. A change to the emitter that changes what a saved
// file looks like fails here; regenerate with
//
//	go test ./internal/gui -run TestEmitReference -update-emitted
//
// only when the change is meant (and say why in the commit).
//
// Liability assumptions (and override files that extend them) and
// sensitivities files go through their emitters. Treaty, asset and
// financials files are edited as text on today's page, so their reference is
// the file itself.

var updateEmitted = flag.Bool("update-emitted", false, "rewrite testdata/gui_emitted from today's emitter")

const testdataDir = "../../testdata"

// fixtureKind sorts a testdata YAML into the document kind the GUI opens it
// as, by trying each kind's loader; "" for a file no GUI page opens.
func fixtureKind(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(raw)
	switch {
	case strings.Contains(text, "\nsensitivities:") || strings.HasPrefix(text, "sensitivities:"):
		if _, err := runner.LoadSensitivities(path); err == nil {
			return "sensitivities"
		}
	case strings.Contains(text, "\ntreaties:") || strings.HasPrefix(text, "treaties:"):
		if _, err := reinsurance.Load(path); err == nil {
			return "treaty"
		}
	}
	if _, err := assumptions.LoadBasis(path); err == nil {
		return "liability"
	}
	if _, err := financials.LoadConfig(path); err == nil {
		return "financials"
	}
	if _, err := assets.LoadConfig(path); err == nil {
		return "assets"
	}
	return ""
}

// referenceFixtures lists every fixture the reference covers, by golden
// name, with its kind.
func referenceFixtures(t *testing.T) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	var paths []string
	for _, pat := range []string{"*.yaml", "sens/*.yaml", "assets/*.yaml"} {
		m, _ := filepath.Glob(filepath.Join(testdataDir, pat))
		paths = append(paths, m...)
	}
	sort.Strings(paths)
	for _, p := range paths {
		kind := fixtureKind(p)
		if kind == "" {
			continue
		}
		rel, _ := filepath.Rel(testdataDir, p)
		name := strings.ReplaceAll(strings.TrimSuffix(rel, ".yaml"), "/", "__")
		out[name] = [2]string{p, kind}
	}
	return out
}

// emitToday opens a fixture the way the old page did (the emitter the
// document layer's whole-file saves still use) and saves it with no edit, returning the text it would write, or the error the page shows for a
// file it cannot save (the golden is then NAME.error, the message).
func emitToday(t *testing.T, path, kind string) ([]byte, error) {
	t.Helper()
	abs, _ := filepath.Abs(path)
	raw, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "liability":
		if yamlx.HasExtends(raw) {
			ov, err := readOverrides(abs, raw, "")
			if err != nil {
				return nil, err
			}
			set := map[string]bool{}
			for _, k := range ov.overrides {
				set[k] = true
			}
			return emitOverrides(ov.values, set, ov.operators, ov.extendsPath, filepath.Dir(abs))
		}
		values, err := parseAssumptions(raw)
		if err != nil {
			return nil, err
		}
		forProduct(values, "")
		return emitAssumptions(values, filepath.Dir(abs))
	case "sensitivities":
		list, err := runner.LoadSensitivities(abs)
		if err != nil {
			return nil, err
		}
		var forms []sensitivityForm
		for _, x := range list {
			forms = append(forms, sensitivityForm{Name: x.Name, Lines: x.Lines, LineOrder: x.LineOrder, Financials: x.Financials})
		}
		return emitSensitivities(abs, forms), nil
	}
	return raw, nil
}

func TestEmitReference(t *testing.T) {
	dir := filepath.Join(testdataDir, "gui_emitted")
	fixtures := referenceFixtures(t)
	if len(fixtures) < 50 {
		t.Fatalf("only %d fixtures found", len(fixtures))
	}
	if *updateEmitted {
		os.RemoveAll(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, f := range fixtures {
		got, err := emitToday(t, f[0], f[1])
		golden := filepath.Join(dir, name+".yaml")
		if err != nil {
			// Messages name absolute paths; keep the golden portable.
			abs, _ := filepath.Abs(testdataDir)
			got = []byte(strings.ReplaceAll(err.Error(), abs, "testdata") + "\n")
			golden = filepath.Join(dir, name+".error")
		}
		if *updateEmitted {
			if err := os.WriteFile(golden, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Errorf("%s: no golden file (%v); run with -update-emitted", name, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s (%s): the emitted file differs from %s", name, f[1], golden)
		}
	}
}
