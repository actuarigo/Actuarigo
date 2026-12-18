package main

import (
	"bytes"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
	"github.com/goccy/go-yaml"
)

// copyTree copies the files under src to dst, skipping the folders a run
// writes (periods, store).
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "periods" || d.Name() == "store" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// thinSliceCopy lays out a copy of the thin slice fixture as in the
// repository and changes into it.
func thinSliceCopy(t *testing.T) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyTree(t, filepath.Join(repo, "testdata", "reporting", "thin_slice"), filepath.Join(dir, "testdata", "reporting", "thin_slice"))
	copyTree(t, filepath.Join(repo, "regimes", "ebs"), filepath.Join(dir, "regimes", "ebs"))
	table := filepath.Join("tables", "USA_Mortality", "2015_preneed_basic_alb.csv")
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(table)), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, table))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, table), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

}

// genericPVCLILifecycle keeps CLI/session/retention controls signable using the
// generic PV default. This temporary copied plan is not an EBS financial case:
// the untouched EBS nonpositive-driver boundary has its own CLI control below.
func genericPVCLILifecycle(t *testing.T) {
	t.Helper()
	file := filepath.Join("regimes", "ebs", "plan.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	removed := false
	for _, value := range document["steps"].([]any) {
		step := value.(map[string]any)
		if args, ok := step["args"].(map[string]any); ok {
			if _, present := args["cashflow_sign"]; present {
				removed = true
			}
			delete(args, "cashflow_sign")
			delete(args, "path_timing")
		}
	}
	if !removed {
		t.Fatal("generic CLI control did not locate explicit EBS sign opt-in")
	}
	encoded, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte("# "+yamlx.UnvettedNote+"\n"), encoded...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The thin slice from the shell (VB01_11e): the sequence the command line's area notes
// document, through the period subcommand (what main runs for
// "actuarigo period ..."), on a copy of VB01_10a's fixture, with -model a
// path relative to the working folder. The copy keeps the repository's
// layout (testdata/reporting/thin_slice beside regimes/ and the table the
// fixture reads under tables/), so the setup's bases: path and the
// assumptions' table paths hold unchanged.
func TestPeriodCLIThinSlice(t *testing.T) {
	thinSliceCopy(t)
	genericPVCLILifecycle(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	model := []string{"-model", filepath.Join(R, "projection.yaml"), "-date", "2026-01-31"}
	flags := model // no -reserves, -nonforfeiture, -financials: the setup names none (VB01_13b)
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	if out := cli("new", append(flags, "-input", "market="+filepath.Join(R, "reporting", "market.yaml"))...); !strings.Contains(out, "Period 2026-01-31 (2026 Q1) created") {
		t.Errorf("new: %q", out)
	}
	if out := cli("run", flags...); !strings.Contains(out, "Period 2026-01-31 run: 0 requirement(s) open, 0 node(s) failed or skipped") {
		t.Errorf("run: %q", out)
	}
	// VX: the run writes the close's results workbook, the sign-off writes
	// it again, signed.
	if status := closeWorkbookStatus(t, R, "2026-01-31.tmp"); status != "Open, not signed off" {
		t.Errorf("the run's workbook: status %q", status)
	}
	if out := cli("sign", append(flags, "-by", "tester")...); !strings.Contains(out, "Period 2026-01-31 signed off by tester") {
		t.Errorf("sign: %q", out)
	}
	if status := closeWorkbookStatus(t, R, "2026-01-31"); !strings.HasPrefix(status, "Signed off by tester at ") {
		t.Errorf("the signed workbook: status %q", status)
	}
	if out := cli("verify", flags...); !strings.Contains(out, "files the same to the bit") {
		t.Errorf("verify: %q", out)
	}
	if out := cli("list", model...); !strings.Contains(out, "2026-01-31  2026 Q1     signed") {
		t.Errorf("list: %q", out)
	}
}

// closeWorkbookStatus is the Status on the cover of the results workbook
// in the close folder named dir under root.
func closeWorkbookStatus(t *testing.T, root, dir string) string {
	t.Helper()
	var found []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".xlsx") && filepath.Base(filepath.Dir(path)) == dir {
			found = append(found, path)
		}
		return nil
	})
	if len(found) != 1 {
		t.Fatalf("workbooks in a close folder %s: %v", dir, found)
	}
	c, err := xlsx.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	cover := c.Sheet("Cover")
	if cover == nil {
		t.Fatalf("no cover: %+v", c.Sheets)
	}
	for _, cell := range cover.Cells {
		if cell.Text == "Status" {
			if v, ok := cover.Cell("B" + strings.TrimLeft(cell.Ref, "A")); ok {
				return v.Text
			}
		}
	}
	t.Fatal("no status on the cover")
	return ""
}

// period reopen and an index-based list (VB01_13b, Q82): a signed period
// re-opened with -reason TEXT <date>; list, read from the index (Scan),
// shows the successor signed on the re-opened close as needs_rerun.
func TestPeriodCLIReopenAndList(t *testing.T) {
	thinSliceCopy(t)
	genericPVCLILifecycle(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	proj := filepath.Join(R, "projection.yaml")
	market := "market=" + filepath.Join(R, "reporting", "market.yaml")
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	setDate := func(date string) {
		raw, err := os.ReadFile(proj)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(proj, []byte(strings.Replace(string(raw), "valuation_date: 2026-01-31", "valuation_date: "+date, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cli("new", "-model", proj, "-date", "2026-01-31", "-input", market)
	cli("run", "-model", proj, "-date", "2026-01-31")
	cli("sign", "-model", proj, "-date", "2026-01-31", "-by", "tester")
	setDate("2026-02-28")
	cli("new", "-model", proj, "-date", "2026-02-28", "-prior", "2026-01-31", "-input", market)
	cli("run", "-model", proj, "-date", "2026-02-28")
	cli("sign", "-model", proj, "-date", "2026-02-28", "-by", "tester")
	var out bytes.Buffer
	if err := periodCommand([]string{"reopen", "-model", proj, "2026-01-31"}, &out); err == nil {
		t.Error("reopen without -reason did not fail")
	}
	if got := cli("reopen", "-model", proj, "-reason", "restating the mortality table", "2026-01-31"); !strings.Contains(got, "Period 2026-01-31 re-opened") {
		t.Errorf("reopen: %q", got)
	}
	got := cli("list", "-model", proj)
	if !strings.Contains(got, "2026-01-31  2026 Q1     open") || !strings.Contains(got, "2026-02-28  2026 Q1     needs_rerun: ") {
		t.Errorf("list: %q", got)
	}
}

// period sign -protect DIR (VB01_13b, Q78): sign-off's retention sweeps the
// stored results only an older signed period references, except those a
// protected projection output folder's run_manifest.yaml names.
func TestPeriodCLISignProtect(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	thinSliceCopy(t)
	// This test isolates projection protection of genuinely older-only
	// entries. The EBS package now declares AoC, whose current model-setup
	// rung correctly references the prior LCF keys; exercise that separately.
	planPath := filepath.Join("regimes", "ebs", "plan.yaml")
	planBody, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	withoutMovements, _, found := strings.Cut(string(planBody), "\nmovements:\n")
	if !found {
		t.Fatal("retention fixture no longer declares its AoC section")
	}
	if err := os.WriteFile(planPath, []byte(withoutMovements+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Strip the original trailing movements section before map-based encoding
	// can reorder document keys.
	genericPVCLILifecycle(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	proj := filepath.Join(R, "projection.yaml")
	market := "market=" + filepath.Join(R, "reporting", "market.yaml")
	store := filepath.Join(R, "store")
	cli := func(verb string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
	}
	keyLine := regexp.MustCompile(`(?m)^key: (\S+)$`)
	lcfKeys := func(date string) []string {
		files, _ := filepath.Glob(filepath.Join(R, "reporting", "periods", date, "results", "*.scalars.yaml"))
		var out []string
		for _, f := range files {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if m := keyLine.FindSubmatch(raw); m != nil {
				k := string(m[1])
				if _, err := os.Stat(filepath.Join(store, "lcf", k[:2], k+".gob.gz")); err == nil {
					out = append(out, k)
				}
			}
		}
		return out
	}
	cli("new", "-model", proj, "-date", "2026-01-31", "-input", market)
	cli("run", "-model", proj, "-date", "2026-01-31")
	cli("sign", "-model", proj, "-date", "2026-01-31", "-by", "tester")
	k1 := lcfKeys("2026-01-31")
	if len(k1) < 2 {
		t.Fatalf("period 1 stored %d LCF entries, want two or more", len(k1))
	}
	if k1[0] == k1[1] {
		t.Fatal("retention fixture selected the same LCF key twice")
	}
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "run_manifest.yaml"), []byte("format_version: 1\nprogram: test\ninputs: []\nresults:\n  - {id: line/term/scenario_1, kind: lcf, key: "+k1[0]+", reads: [], reused: false}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proj, []byte(strings.Replace(string(raw), "valuation_date: 2026-01-31", "valuation_date: 2026-02-28", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	cli("new", "-model", proj, "-date", "2026-02-28", "-prior", "2026-01-31", "-input", market)
	cli("run", "-model", proj, "-date", "2026-02-28")
	// Neither selected key is current: keeping the first must depend on
	// -protect, and sweeping the second must not remove a current reference.
	for _, oldKey := range k1[:2] {
		for _, currentKey := range lcfKeys("2026-02-28") {
			if oldKey == currentKey {
				t.Fatalf("retention fixture key %s is still referenced by February", oldKey)
			}
		}
	}
	cli("sign", "-model", proj, "-date", "2026-02-28", "-by", "tester", "-protect", out)
	if _, err := os.Stat(filepath.Join(store, "lcf", k1[0][:2], k1[0]+".gob.gz")); err != nil {
		t.Errorf("the protected entry %s was swept: %v", k1[0], err)
	}
	if _, err := os.Stat(filepath.Join(store, "lcf", k1[1][:2], k1[1]+".gob.gz")); err == nil {
		t.Errorf("the unprotected entry %s, only the older period's, was kept", k1[1])
	}
}

// period list (VB01_13b, Q82): a run period's open requirement count, and
// the chain's findings after the periods.
func TestPeriodCLIListRequirementsAndFindings(t *testing.T) {
	thinSliceCopy(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	proj := filepath.Join(R, "projection.yaml")
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	// No market snapshot: the run leaves requirements open.
	cli("new", "-model", proj, "-date", "2026-01-31")
	cli("run", "-model", proj, "-date", "2026-01-31")
	// A second folder for the date: a finding.
	periods := filepath.Join(R, "reporting", "periods")
	copyTree(t, filepath.Join(periods, "2026-01-31.tmp"), filepath.Join(periods, "2026-01-31"))
	got := cli("list", "-model", proj)
	if !regexp.MustCompile(`2026-01-31  2026 Q1     \S+.* \([1-9][0-9]* requirement\(s\) open\)`).MatchString(got) {
		t.Errorf("list has no requirement count: %q", got)
	}
	if !strings.Contains(got, "error: period 2026-01-31 has two folders") {
		t.Errorf("list has no finding: %q", got)
	}
}

// The original thin EBS entity has negative BEL under the explicit liability
// sign. Its BEL remains visible; nonpositive-driver RM is unavailable and the
// CLI must refuse Sign rather than borrowing the generic control's policy.
func TestPeriodCLIEBSNonpositiveDriver(t *testing.T) {
	thinSliceCopy(t)
	root := filepath.Join("testdata", "reporting", "thin_slice")
	flags := []string{"-model", filepath.Join(root, "projection.yaml"), "-date", "2026-01-31"}
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	cli("new", append(flags, "-input", "market="+filepath.Join(root, "reporting", "market.yaml"))...)
	out := cli("run", flags...)
	if !strings.Contains(out, "requirement(s) open") || strings.Contains(out, "0 requirement(s) open") {
		t.Fatalf("missing real nonpositive-driver requirements: %s", out)
	}
	dir := filepath.Join(root, "reporting", "periods", "2026-01-31.tmp")
	graphRaw, err := os.ReadFile(filepath.Join(dir, "results", "_graph.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var graph struct {
		Aliases map[string]string `yaml:"aliases"`
	}
	if err := yaml.Unmarshal(graphRaw, &graph); err != nil {
		t.Fatal(err)
	}
	read := func(id string) *rungraph.NodeOutput {
		t.Helper()
		if canonical := graph.Aliases[id]; canonical != "" {
			id = canonical
		}
		result, err := rungraph.ReadScalars(filepath.Join(dir, "results"), id)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	bel := read("ebs/bel/block=general")
	if bel.NotComputed != "" || len(bel.Scalars) != 1 || math.IsNaN(bel.Scalars[0].Value) || math.IsInf(bel.Scalars[0].Value, 0) || bel.Scalars[0].Value >= 0 {
		t.Fatalf("signed BEL hidden or changed: %+v", bel)
	}
	rmID := "ebs/rm_entity/entity=company"
	rm := read(rmID)
	if rm.NotComputed == "" || len(rm.Scalars) != 0 || !strings.Contains(rm.NotComputed, "BEL at valuation must be positive") {
		t.Fatalf("nonpositive entity invented RM: %+v", rm)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "requirements.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := period.DecodeRequirementEntries(raw)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries {
		if entry.Category != "open" || !strings.Contains(entry.Text, "BEL at valuation must be positive") || !strings.Contains(entry.Consequence, "BEL at valuation must be positive") {
			continue
		}
		for _, id := range entry.Nodes {
			if id == rmID || id == graph.Aliases[rmID] {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing typed RM consequence: %+v", entries)
	}
	var sign bytes.Buffer
	if err := periodCommand(append([]string{"sign"}, append(flags, "-by", "tester")...), &sign); err == nil || !strings.Contains(strings.ToLower(err.Error()+sign.String()), "sign-off waits") {
		t.Fatalf("nonpositive EBS signed: %v %s", err, sign.String())
	}
	if _, err := os.Stat(filepath.Join(dir, period.SignedFile)); !os.IsNotExist(err) {
		t.Fatalf("refused Sign wrote SIGNED: %v", err)
	}
	finalized := filepath.Join(root, "reporting", "periods", "2026-01-31")
	if _, err := os.Stat(finalized); !os.IsNotExist(err) {
		t.Fatalf("refused Sign finalized period folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(finalized, period.SignedFile)); !os.IsNotExist(err) {
		t.Fatalf("refused Sign wrote finalized SIGNED: %v", err)
	}
	if got := cli("list", flags...); !regexp.MustCompile(`2026-01-31.*\([1-9][0-9]* requirement\(s\) open\)`).MatchString(got) {
		t.Fatalf("list hid requirements: %s", got)
	}
}

// EB2a §7.7: with two valuations each verb names one with -valuation; the
// thin slice's valuation closes on its own, the second (no basis) is left
// alone.
func TestPeriodCLIValuation(t *testing.T) {
	thinSliceCopy(t)
	genericPVCLILifecycle(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	proj := filepath.Join(R, "projection.yaml")
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	two := strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: ebs, file: reporting/setup.yaml}, {name: other, file: reporting/other.yaml}]", 1)
	if err := os.WriteFile(proj, []byte(two), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(R, "reporting", "other.yaml"), []byte("format_version: 1\ncloses: other_closes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-model", proj, "-valuation", "ebs", "-date", "2026-01-31"}
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	var out bytes.Buffer
	if err := periodCommand([]string{"new", "-model", proj, "-date", "2026-01-31"}, &out); err == nil || !strings.Contains(err.Error(), "ebs, other") {
		t.Fatalf("new with no valuation named: %v", err)
	}
	if out := cli("new", append(flags, "-input", "market="+filepath.Join(R, "reporting", "market.yaml"))...); !strings.Contains(out, "Period 2026-01-31 (2026 Q1) created") {
		t.Errorf("new: %q", out)
	}
	cli("run", flags...)
	cli("sign", append(flags, "-by", "tester")...)
	if out := cli("verify", flags...); !strings.Contains(out, "files the same to the bit") {
		t.Errorf("verify: %q", out)
	}
	if out := cli("list", "-model", proj, "-valuation", "ebs"); !strings.Contains(out, "2026-01-31  2026 Q1     signed") {
		t.Errorf("list: %q", out)
	}
	if out := cli("list", "-model", proj, "-valuation", "other"); !strings.Contains(out, "No periods in") {
		t.Errorf("the other valuation's list: %q", out)
	}
	if out := cli("reopen", "-model", proj, "-valuation", "ebs", "-reason", "a test", "2026-01-31"); !strings.Contains(out, "re-opened") {
		t.Errorf("reopen: %q", out)
	}
}

// period refresh and run -refresh (XL1c): a changed input is read by a run
// only once the close takes it, the way the GUI's Run does; run without
// -refresh reads the snapshot and says how to take the inputs.
func TestPeriodCLIRefresh(t *testing.T) {
	thinSliceCopy(t)
	genericPVCLILifecycle(t)
	R := filepath.Join("testdata", "reporting", "thin_slice")
	proj := filepath.Join(R, "projection.yaml")
	flags := []string{"-model", proj, "-date", "2026-01-31"}
	cli := func(verb string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append([]string{verb}, args...), &out); err != nil {
			t.Fatalf("period %s: %v\n%s", verb, err, out.String())
		}
		return out.String()
	}
	closeDir := ""
	results := func() string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(closeDir, "results", "ebs__bel__block-general.scalars.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	wl := filepath.Join(R, "inforce", "wl.csv")
	setFace := func(from, face string) {
		t.Helper()
		raw, err := os.ReadFile(wl)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(wl, []byte(strings.ReplaceAll(string(raw), ","+from+",", ","+face+",")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out := cli("new", append(flags, "-input", "market="+filepath.Join(R, "reporting", "market.yaml"))...); true {
		closeDir = strings.TrimSuffix(strings.SplitN(strings.SplitN(out, " created in ", 2)[1], ":", 2)[0], "")
	}
	if out := cli("refresh", flags...); out != "No inputs changed.\n" {
		t.Errorf("refresh with nothing changed: %q", out)
	}
	cli("run", flags...)
	base := results()

	setFace("100000", "90000")
	out := cli("run", flags...)
	if !strings.Contains(out, "Inputs changed since the snapshot (1 files, such as ") || !strings.Contains(out, "this run reads the snapshot (period refresh, or run -refresh, takes them).") {
		t.Errorf("run before refresh: %q", out)
	}
	if results() != base {
		t.Error("run without -refresh moved a result")
	}
	if out := cli("refresh", flags...); !strings.Contains(out, "1 input file(s) changed (") || !strings.Contains(out, "wl.csv") {
		t.Errorf("refresh: %q", out)
	}
	if out := cli("refresh", flags...); out != "No inputs changed.\n" {
		t.Errorf("second refresh: %q", out)
	}
	cli("run", flags...)
	moved := results()
	if moved == base {
		t.Fatal("run after refresh did not read the changed input")
	}

	// One step: the same change taken and run by run -refresh gives the same results.
	setFace("90000", "80000")
	out = cli("run", append(flags, "-refresh")...)
	if strings.Contains(out, "this run reads the snapshot") || !strings.Contains(out, "run: 0 requirement(s) open") {
		t.Errorf("run -refresh: %q", out)
	}
	if results() == moved {
		t.Error("run -refresh did not read the changed input")
	}

	// The command and the GUI's code path (Period.RefreshFromModel) record the same input hashes.
	setFace("80000", "70000")
	var buf bytes.Buffer
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, session.Options(version, &buf, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.RefreshFromModel(setup.Name); err != nil {
		t.Fatal(err)
	}
	gui, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	if out := cli("refresh", flags...); out != "No inputs changed.\n" {
		t.Errorf("refresh after the GUI path: %q", out)
	}
	setFace("70000", "60000")
	cli("refresh", flags...)
	setFace("60000", "70000")
	cli("refresh", flags...)
	p2, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := p2.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gui, cmd) {
		t.Errorf("input records differ:\n%v\n%v", gui, cmd)
	}

	// A signed close is refused, with Refresh's message, by both verbs.
	cli("run", flags...)
	cli("sign", append(flags, "-by", "tester")...)
	for _, args := range [][]string{append([]string{"refresh"}, flags...), append([]string{"run", "-refresh"}, flags...)} {
		var b bytes.Buffer
		if err := periodCommand(args, &b); err == nil || !strings.Contains(err.Error(), "period 2026-01-31 is signed: re-open it to change its inputs") {
			t.Errorf("%v on a signed close: %v", args, err)
		}
	}
}
