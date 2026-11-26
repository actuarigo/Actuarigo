//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// Reporting fixtures name the program's built-in basis and use the ordinary GUI
// server; period and sensitivity workflows therefore use the production API.
func newReportingFixtureEnv(t *testing.T, fixture string) *env {
	t.Helper()
	return newModelEnv(t, "e2e_run.yaml", "projection: reporting/"+fixture+"/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", nil)
}

// newModelEnv is a server on the copy's testdata (with the regimes beside
// it) opening the run file run (a path under testdata), written as text
// unless text is ""; edit (nil for none) changes the copy's testdata
// folder before the server starts.
func newModelEnv(t *testing.T, run, text string, edit func(td string)) *env {
	t.Helper()
	return newModelEnvWithTimeout(t, defaultBrowserLifetime, run, text, edit)
}

// The multi-close sweeps can exceed the ordinary tab lifetime on both main
// and TG. Their local waits still use the same limits as the other tests.
const valuationSweepBrowserLifetime = 12 * time.Minute

func newModelEnvWithTimeout(t *testing.T, lifetime time.Duration, run, text string, edit func(td string)) *env {
	t.Helper()
	seed := newEnv(t)
	root := filepath.Dir(seed.td)
	repo, _ := filepath.Abs("../../..")
	if err := os.CopyFS(filepath.Join(root, "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
	runFile := filepath.Join(seed.td, run)
	if text != "" {
		if err := os.WriteFile(runFile, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if edit != nil {
		edit(seed.td)
	}
	return startServerWithTimeout(t, chrome(), seed.td, userDirs{config: filepath.Join(root, "config"), home: root}, nil, func(s *gui.Server) { s.OpenRunFile(runFile) }, lifetime)
}

// reportingGenericLifecycleInputs declares only a real projection for the
// Home/archive UI lifecycle control. Original inforce premiums stay unchanged;
// this generic plan is independent of all EBS financial acceptance cases.
func reportingGenericLifecycleInputs(t *testing.T, td string) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"term", "wl"} {
		original, err := os.ReadFile(filepath.Join(repo, "testdata/reporting/thin_slice/inforce", name+".csv"))
		if err != nil {
			t.Fatal(err)
		}
		actual, err := os.ReadFile(filepath.Join(td, "reporting/thin_slice/inforce", name+".csv"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(actual, original) {
			t.Fatalf("generic Home control changed original %s inforce", name)
		}
	}
	file := filepath.Join(filepath.Dir(td), "regimes", "ebs", "plan.yaml")
	const document = `# Synthetic generic UI lifecycle control, not an EBS financial valuation.
# These calculations have not been vetted. Do not rely on them for valuation reporting.
format_version: 1
regime: ebs
label: Generic UI lifecycle control
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market, curves: [ebs_risk_free]}
  - {id: base, kind: run, per: block, scenarios: market.ebs_risk_free}
`
	// Retain the original declaration contract solely to validate the untouched
	// copied setup. None of these unused EBS settings drive this generic run.
	originalPlan, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var original, generic map[string]any
	if err := yaml.Unmarshal(originalPlan, &original); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(document), &generic); err != nil {
		t.Fatal(err)
	}
	declarations, ok := original["settings"]
	if !ok {
		t.Fatal("original plan has no settings declaration contract")
	}
	generic["settings"] = declarations
	encoded, err := yaml.Marshal(generic)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte("# Generic UI lifecycle control; unused original setting declarations retained.\n# "+yamlx.UnvettedNote+"\n"), encoded...), 0o644); err != nil {
		t.Fatal(err)
	}
}
