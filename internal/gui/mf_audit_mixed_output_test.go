package gui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditModelCopyKeepsInputsInOutputDirectory(t *testing.T) {
	s, root, src := makeServer(t, nil)
	cfg := filepath.Join(src, "config")
	run := filepath.Join(cfg, "run.yaml")
	// The command-line run file uses out: . to keep results next to its
	// configuration. A completed run writes a manifest alongside the YAML.
	writeTestFile(t, run, "projection: projection.yaml\nout: .\nnonforfeiture: none\nfinancials: none\n")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	opt := rf.Options(run)
	opt.Log = io.Discard
	if err := runner.Run(context.Background(), opt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg, runner.ManifestFile)); err != nil {
		t.Fatal(err)
	}
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Copy", "where": root})
	if r.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", r.Code, r.Body)
	}
	// Result files must not transfer, but both original model files must
	// still exist so the reported copy can be opened and rerun.
	copied := filepath.Join(root, "Copy", "config")
	for _, name := range []string{"projection.yaml", "run.yaml"} {
		if _, err := os.Stat(filepath.Join(copied, name)); err != nil {
			t.Errorf("Save model as returned success but its copy omits %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(copied, runner.ManifestFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("completed run manifest should not transfer: %v", err)
	}
}

// A nested run may put its results in the folder holding a base model.
func TestCopyModelKeepsProjectionBaseInNestedRunOutput(t *testing.T) {
	s, root, src := makeServer(t, nil)
	projRel := "config/projection.yaml"
	runRel := "config/run.yaml"
	nestedRel := "config/runs/nested.yaml"
	baseRel := "shared/base.yaml"
	writeTestFile(t, filepath.Join(src, baseRel), "format_version: 2\nvaluation_date: 2026-01-31\nhorizon_years: 1\nlines_of_business: []\n")
	writeTestFile(t, filepath.Join(src, projRel), "format_version: 2\nextends: ../shared/base.yaml\n")
	writeTestFile(t, filepath.Join(src, runRel), "projection: projection.yaml\nout: ../output\nnonforfeiture: none\nfinancials: none\n")
	writeTestFile(t, filepath.Join(src, nestedRel), "projection: ../projection.yaml\nout: ../../shared\nnonforfeiture: none\nfinancials: none\n")
	for _, rel := range []string{runRel, nestedRel} {
		path := filepath.Join(src, rel)
		rf, err := runner.LoadRunFile(path)
		if err != nil {
			t.Fatal(err)
		}
		opt := rf.Options(path)
		opt.Log = io.Discard
		if err := runner.Run(context.Background(), opt); err != nil {
			t.Fatalf("source run %s: %v", rel, err)
		}
		if _, err := os.Stat(filepath.Join(opt.Out, runner.ManifestFile)); err != nil {
			t.Fatal(err)
		}
	}
	copied := filepath.Join(root, "Copy")
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Copy", "where": root})
	if r.Code != http.StatusOK {
		t.Fatalf("copy error %d: %s", r.Code, r.Body)
	}
	for _, rel := range []string{runRel, nestedRel} {
		if _, err := runner.LoadRunFile(filepath.Join(copied, rel)); err != nil {
			t.Errorf("copied run file %s does not load: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(copied, "output")); !os.IsNotExist(err) {
		t.Errorf("dedicated output directory was copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(copied, baseRel)); err != nil {
		t.Errorf("required input omitted from successful copy: %v", err)
	}
	if _, err := projection.LoadSettings(filepath.Join(copied, projRel)); err != nil {
		t.Errorf("copied projection does not load: %v", err)
	}
	if r := s.call("POST", "/api/models/open", map[string]any{"path": copied}); r.Code != http.StatusOK {
		t.Errorf("copy cannot open: %d %s", r.Code, r.Body)
	}
}

// A populated mixed folder holds both model files and results, including
// per-policy reports. The copy never carries a result into the new model.
func TestCopyModelOmitsResultsInMixedOutput(t *testing.T) {
	s, root, src := makeServer(t, nil)
	cfg := filepath.Join(src, "config")
	example := "../../testdata/examples_legacy/preneed"
	for _, name := range []string{"projection.yaml", "sunset_preneed.txt", "inforce_layout.yaml", "liability_assumptions.yaml", "financials.yaml"} {
		raw, err := os.ReadFile(filepath.Join(example, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		switch name {
		case "projection.yaml":
			text = strings.Replace(text, "horizon_years: 30", "horizon_years: 1", 1)
		case "liability_assumptions.yaml":
			table := "tables/USA_Mortality/2015_preneed_basic_alb.csv"
			abs, err := filepath.Abs("../../" + table)
			if err != nil {
				t.Fatal(err)
			}
			text = strings.Replace(text, "../../../"+table, abs, 1)
		}
		writeTestFile(t, filepath.Join(cfg, name), text)
	}
	run := filepath.Join(cfg, "run.yaml")
	writeTestFile(t, run, "projection: projection.yaml\nout: .\nnonforfeiture: none\nfinancials: financials.yaml\nworkers: 1\npolicy_summary: true\ndetail: SML100000\n")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	opt := rf.Options(run)
	opt.Log = io.Discard
	if err := runner.Run(context.Background(), opt); err != nil {
		t.Fatal(err)
	}

	report := "preneed/aggregate_summary.csv"
	detail := "preneed/SML100000_cashflows.csv"
	for _, name := range []string{report, detail, "preneed/policy_summary.csv", "financial_statements.xlsx"} {
		if _, err := os.Stat(filepath.Join(cfg, name)); err != nil {
			t.Fatal(err)
		}
	}
	// The CLI can also write reusable projection results to an arbitrary
	// store. Generate real entries and receipts without changing the run file.
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	cache := filepath.Join(src, "data", "reusable-cache")
	stored := opt
	stored.Out = filepath.Join(src, "historical")
	stored.Store = cache
	stored.Detail, stored.PolicySummary = "", false
	if err := runner.Run(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"lcf/*/*.gob.gz", "lcf/*/*.key.txt", "lcf/files/*/*.txt"} {
		matches, err := filepath.Glob(filepath.Join(cache, filepath.FromSlash(pattern)))
		if err != nil || len(matches) == 0 {
			t.Fatalf("custom store did not produce %s: %v", pattern, err)
		}
	}
	writeTestFile(t, filepath.Join(cache, "notes.txt"), "A file that is not a result.\n")

	// A previously used CLI output directory may no longer be mentioned in
	// a run file or have its manifest. A genuine CSV beside its detail stays.
	oldOut := filepath.Join(src, "data", "previous", "what-if")
	raw, err := os.ReadFile(filepath.Join(cfg, detail))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(oldOut, filepath.Base(detail)), string(raw))
	writeTestFile(t, filepath.Join(oldOut, "aggregate_summary.csv"), "year,rate\n1,0.04\n")
	if r := s.call("POST", "/api/models/copy", map[string]any{"name": "Copy", "where": root}); r.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", r.Code, r.Body)
	}
	dst := filepath.Join(root, "Copy")
	want := []string{"config/", "config/financials.yaml", "config/inforce_layout.yaml", "config/liability_assumptions.yaml",
		"config/projection.yaml", "config/run.yaml", "config/sunset_preneed.txt",
		"data/", "data/previous/", "data/previous/what-if/", "data/previous/what-if/aggregate_summary.csv"}
	// Empty cache directories do not contain results. Ordinary notes do.
	want = append(want, "data/reusable-cache/", "data/reusable-cache/notes.txt")
	got := slices.DeleteFunc(treeOf(t, dst), func(p string) bool {
		return strings.HasSuffix(p, "/") && strings.HasPrefix(p, "data/reusable-cache/") && p != "data/reusable-cache/"
	})
	if !slices.Equal(got, want) {
		t.Errorf("copied tree %v, want %v", got, want)
	}
	runCopy := filepath.Join(dst, "config", "run.yaml")
	rf, err = runner.LoadRunFile(runCopy)
	if err != nil {
		t.Fatal(err)
	}
	opt = rf.Options(runCopy)
	opt.Log = io.Discard
	if err := runner.Run(context.Background(), opt); err != nil {
		t.Fatalf("rerun the copy: %v", err)
	}

	// A link added after the run names a real result that isn't itself
	// recorded as an input in the run manifest.
	original, err := os.ReadFile(filepath.Join(cfg, report))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(cfg, "reference.yaml"), "file: "+report+"\n")
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Blocked copy", "where": root})
	if r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "uses a previous result as an input") || !strings.Contains(r.Body.String(), "aggregate_summary.csv") {
		t.Fatalf("copy should plainly report the linked result: %d %s", r.Code, r.Body)
	}
	if _, err := os.Stat(filepath.Join(root, "Blocked copy")); !os.IsNotExist(err) {
		t.Errorf("failed copy left a destination: %v", err)
	}
	if after, err := os.ReadFile(filepath.Join(cfg, report)); err != nil || !bytes.Equal(original, after) {
		t.Errorf("source report changed or is missing: %v", err)
	}
}

// A close owns its files even outside a valuation's current close folder.
// External links are left alone because the target is not copied.
func TestCopyModelCloseHistoryAndExternalResult(t *testing.T) {
	s, root, src := makeServer(t, nil)
	cfg := filepath.Join(src, "config")
	closeDir := filepath.Join(src, "archive", "close")
	writeTestFile(t, filepath.Join(closeDir, "period.yaml"),
		"# The reporting period (actuarigo period): written by actuarigo, read by the period index.\nformat_version: 1\n")
	closeOutput := filepath.Join(closeDir, "results", "line.scalars.yaml")
	writeTestFile(t, closeOutput, "historical results\n")
	external := filepath.Join(root, "shared", "aggregate_summary.csv")
	writeTestFile(t, external, "group,records,policies,pv_premiums,pv_death_benefits,rest\n")
	writeTestFile(t, filepath.Join(cfg, "reference.yaml"), "file: ../../shared/aggregate_summary.csv\n")
	first := s.call("POST", "/api/models/copy", map[string]any{"name": "Copy", "where": root})
	if first.Code != http.StatusOK {
		t.Fatalf("copy with external reference: %d %s", first.Code, first.Body)
	}
	var copied makeModelResp
	decodeBody(t, first.Body.Bytes(), &copied)
	if !slices.Equal(copied.Outside, []string{external}) {
		t.Errorf("outside references %v, want %s", copied.Outside, external)
	}
	if _, err := os.Stat(filepath.Join(root, "Copy", "archive")); !os.IsNotExist(err) {
		t.Errorf("close history was copied: %v", err)
	}
	writeTestFile(t, filepath.Join(cfg, "reference.yaml"), "file: ../archive/close/results/line.scalars.yaml\n")
	response := s.call("POST", "/api/models/copy", map[string]any{"name": "No copy", "where": root})
	if response.Code == http.StatusOK || !strings.Contains(response.Body.String(), "uses a file from a previous run") {
		t.Errorf("copy should report the linked close artifact: %d %s", response.Code, response.Body)
	}
	if _, err := os.Stat(filepath.Join(root, "No copy")); !os.IsNotExist(err) {
		t.Errorf("failed copy left a destination: %v", err)
	}
}

func TestCopyModelOmitsResultsThroughSymlinks(t *testing.T) {
	s, root, src := makeServer(t, nil)
	actual := filepath.Join(root, "external")
	report := filepath.Join(actual, "aggregate_summary.csv")
	writeTestFile(t, report, "group,records,policies,pv_premiums,pv_death_benefits,rest\n")
	writeTestFile(t, filepath.Join(actual, "rates.csv"), "year,rate\n1,0.04\n")
	for link, target := range map[string]string{"folder-link": actual, "report-alias.txt": report} {
		if err := os.Symlink(target, filepath.Join(src, link)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	writeTestFile(t, filepath.Join(src, "config", "nothing.yaml"), "file: ../folder-link/aggregate_summary.csv\n")
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Copy", "where": root})
	if r.Code != http.StatusOK {
		t.Fatalf("copy: %d %s", r.Code, r.Body)
	}
	dst := filepath.Join(root, "Copy")
	var copied makeModelResp
	decodeBody(t, r.Body.Bytes(), &copied)
	resolved, err := filepath.EvalSymlinks(report)
	if err != nil || !slices.Equal(copied.Outside, []string{resolved}) {
		t.Errorf("outside references %v, want %s: %v", copied.Outside, resolved, err)
	}
	if raw, err := os.ReadFile(filepath.Join(dst, "config", "nothing.yaml")); err != nil || string(raw) != "file: "+resolved+"\n" {
		t.Errorf("reference did not keep pointing at the external result: %q, %v", raw, err)
	}
	for _, rel := range []string{"folder-link/aggregate_summary.csv", "report-alias.txt"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Errorf("a result was copied through %s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "folder-link", "rates.csv")); err != nil {
		t.Errorf("an ordinary file was not copied: %v", err)
	}
}
