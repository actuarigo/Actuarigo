package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// lcfKeyOf is the key of line's result in the golden main run on the inputs
// under root, with o's options changed by change and the line's engine on
// scenario sc (0: as loaded).
func lcfKeyOf(t *testing.T, root, line string, change func(*Options), sc int) (lcfKey, *preparedLine) {
	t.Helper()
	in := func(f string) string { return filepath.Join(root, "testdata/golden/inputs", f) }
	o := Options{Projection: in("projection.yaml"), Reserves: in("reserves/reserves.yaml"),
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: in("financials.yaml"),
		PolicySummary: true, LoadReport: true, Workers: 1, Batch: 100, Log: io.Discard}
	if change != nil {
		change(&o)
	}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		if l.Name != line {
			continue
		}
		pl, err := prepareLine(l, sh)
		if err != nil {
			t.Fatal(err)
		}
		if sc != 0 {
			if err := pl.engine.SetScenario(sc); err != nil {
				t.Fatal(err)
			}
		}
		k, err := pl.lcfKey(o, sh, "none", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return k, pl
	}
	t.Fatalf("no line %s", line)
	return lcfKey{}, nil
}

// TestLCFKeyListing pins the listing's shape on a golden line, and checks
// what moves the hash: a table file's bytes, the batch size, the
// scenario number (of a line reading scenarios) and reject_rows do; the
// worker count does not.
func TestLCFKeyListing(t *testing.T) {
	root := copyTree(t) // testdata and tables, so a table can change

	base, pl := lcfKeyOf(t, root, "preneed", nil, 0)
	sha := regexp.MustCompile(`[0-9a-f]{64}`)
	quoted := regexp.MustCompile(`^(engine|revision) ".*"$`)
	var shape []string
	for _, line := range regexp.MustCompile("\n").Split(base.String(), -1) {
		line = quoted.ReplaceAllString(line, `$1 "…"`)
		shape = append(shape, sha.ReplaceAllString(line, "<sha256>"))
	}
	want := []string{
		"lcf 1",
		`engine "…"`,
		`revision "…"`,
		`line "preneed"`,
		`product "preneed"`,
		"inforce <sha256>",
		"layout <sha256>",
		"plan none",
		"cells none",
		"basis <sha256>",
		`basis_input "mortality.table" <sha256>`,
		`basis_input "riders[].claim_rate.table" <sha256>`,
		`basis_input "riders[].claim_cost_per_1000.table" <sha256>`,
		`basis_input "riders[].premium_per_1000.table" <sha256>`,
		"reserve <sha256>",
		"nonforfeiture <sha256>",
		"reinsurance <sha256>",
		"ledger none",
		`input "table" <sha256>`, // the nonforfeiture basis's tables (VB01_11a)
		`input "table" <sha256>`,
		"valuation_date 2026-01-31",
		"horizon_years 15",
		"cash_flow_timing 0.5",
		"interest_scenarios <sha256> <sha256>",
		"index_scenarios none",
		"scenario 0",
		"batch 100",
		"seriatim false",
		"reject_rows false",
		"keep_records none",
		"policy_summary true",
		"overlay none",
		"earned_path none",
		"anchor_factors none",
		"",
	}
	if len(shape) != len(want) {
		t.Fatalf("listing has %d lines, want %d:\n%s", len(shape), len(want), base)
	}
	for i := range want {
		if shape[i] != want[i] {
			t.Errorf("listing line %d: %q, want %q", i+1, shape[i], want[i])
		}
	}
	if len(base.Hash()) != 64 {
		t.Errorf("hash %q is not a SHA-256 in hex", base.Hash())
	}

	same := func(what string, k lcfKey) {
		t.Helper()
		if k.Hash() != base.Hash() {
			t.Errorf("%s moved the hash:\n%s\nvs\n%s", what, k, base)
		}
	}
	moved := func(what string, k lcfKey) {
		t.Helper()
		if k.Hash() == base.Hash() {
			t.Errorf("%s did not move the hash", what)
		}
	}
	again, _ := lcfKeyOf(t, root, "preneed", nil, 0)
	same("nothing", again)
	k, _ := lcfKeyOf(t, root, "preneed", func(o *Options) { o.Workers = 4 }, 0)
	same("the worker count", k)
	k, _ = lcfKeyOf(t, root, "preneed", func(o *Options) { o.Batch = 50 }, 0)
	moved("the batch size", k)
	k, _ = lcfKeyOf(t, root, "preneed", nil, 2)
	same("the scenario number, on a line reading no scenario", k)
	fda1, fda := lcfKeyOf(t, root, "fda", nil, 1)
	if !readsScenarios(fda) {
		t.Fatal("the golden fda line reads no scenario")
	}
	if fda2, _ := lcfKeyOf(t, root, "fda", nil, 2); fda2.Hash() == fda1.Hash() {
		t.Error("the scenario number did not move the hash of a line reading scenarios")
	}
	k, _ = lcfKeyOf(t, root, "preneed", func(o *Options) { o.RejectRows = true }, 0)
	moved("reject_rows", k)
	k, _ = lcfKeyOf(t, root, "preneed", func(o *Options) { o.unitRules = &projection.UnitRules{Name: "u", SHA256: strings.Repeat("a", 64)} }, 0)
	moved("reporting unit rules (Options.unitRules)", k)
	if !strings.Contains(k.String(), "\nunit_rules "+strings.Repeat("a", 64)+" ") {
		t.Errorf("no unit_rules item:\n%s", k)
	}

	if len(pl.basis.InputFiles) == 0 {
		t.Fatal("the line reads no table")
	}
	table := pl.basis.InputFiles[0].Path
	f, err := os.OpenFile(table, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	k, _ = lcfKeyOf(t, root, "preneed", nil, 0)
	moved("a table file's bytes", k)
}

// The anchoring factors a line holds (a base run's, taken by a later
// scenario or sensitivity) are in the key: other factors, another key.
func TestLCFKeyAnchorFactors(t *testing.T) {
	in := func(f string) string { return filepath.Join("../../testdata/golden/inputs", f) }
	o := Options{Projection: in("projection.yaml"), Reserves: in("reserves/reserves.yaml"),
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: in("financials.yaml"),
		PolicySummary: true, LoadReport: true, Workers: 1, Batch: 100, Log: io.Discard}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(lines, func(l projection.Line) bool { return l.Name == "preneed" })
	if i < 0 {
		t.Fatal("no line preneed")
	}
	pl, err := prepareLine(lines[i], sh)
	if err != nil {
		t.Fatal(err)
	}
	key := func(f map[string]float64) lcfKey {
		t.Helper()
		pl.factors = f
		k, err := pl.lcfKey(o, sh, "none", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	none := key(nil)
	one := key(map[string]float64{"ALL": 1.0})
	other := key(map[string]float64{"ALL": 1.01})
	if !strings.Contains(none.String(), "anchor_factors none\n") {
		t.Errorf("no factors listed as:\n%s", none)
	}
	if one.Hash() == none.Hash() {
		t.Error("anchoring factors did not move the key")
	}
	if other.Hash() == one.Hash() {
		t.Error("another anchoring factor did not move the key")
	}
}

// TestLCFKeyCoversRunInputs runs every golden run on a disk store and, for
// each line's result in run_manifest.yaml, checks the line's key covers
// every file run_inputs.csv records for the line (the manifest's reads):
// its hash is in the key's listing, or it is a file of the line's basis
// (hashed together in the listing's basis item), or a file of the run
// (the projection and its scenario files, whose settings the key lists
// item by item). Each result row carries its key (VB01_11a).
func TestLCFKeyCoversRunInputs(t *testing.T) {
	for _, r := range lineResultRuns {
		t.Run(r.name, func(t *testing.T) {
			o := storeOptions("../../testdata/golden/inputs", r.projection, r.financials, r.sensitivities)
			st, out := filepath.Join(t.TempDir(), "store"), filepath.Join(t.TempDir(), "out")
			storeRun(t, o, out, st, true)
			m, err := ReadManifest(out)
			if err != nil {
				t.Fatal(err)
			}
			o.Log = io.Discard
			sh, lines, err := load(o, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			run := map[store.Hash]bool{} // the run's own files
			roles := map[store.Hash][]string{}
			for _, in := range m.Inputs {
				roles[in.Hash] = append(roles[in.Hash], in.Role+" "+in.File)
				if in.Role == "projection" {
					run[in.Hash] = true
				}
			}
			if r := sh.settings.InterestRates; r != nil {
				run[store.Hash(r.LayoutSHA256)], run[store.Hash(r.DataSHA256)] = true, true
			}
			if l := sh.settings.IndexLevels; l != nil {
				run[store.Hash(l.LayoutSHA256)], run[store.Hash(l.DataSHA256)] = true, true
			}
			checked := 0
			for _, l := range lines {
				pl, err := prepareLine(l, sh)
				if err != nil {
					t.Fatal(err)
				}
				basis := map[store.Hash]bool{}
				bh := sha256.New()
				for _, f := range pl.basis.SourceFiles {
					sha, err := fileSHA256(f)
					if err != nil {
						t.Fatal(err)
					}
					basis[store.Hash(sha)] = true
					fmt.Fprintf(bh, "%s\n", sha)
				}
				basisItem := "basis " + hex.EncodeToString(bh.Sum(nil)) + "\n"
				for _, res := range m.Results {
					if res.Kind != "lcf" || !strings.HasPrefix(res.ID, "line/"+l.Name+"/") {
						continue
					}
					if res.Key == "" {
						t.Errorf("%s: no key", res.ID)
						continue
					}
					listing := mustReadFile(t, filepath.Join(st, "lcf", res.Key[:2], res.Key+".key.txt"))
					if !strings.Contains(listing, basisItem) {
						t.Fatalf("%s: the basis files are not the listing's basis:\n%s", res.ID, listing)
					}
					for _, h := range res.Reads {
						if run[h] || basis[h] || strings.Contains(listing, string(h)) {
							continue
						}
						t.Errorf("%s: run_inputs.csv records %v for the line; its key does not cover it:\n%s", res.ID, roles[h], listing)
					}
					checked++
				}
			}
			if checked == 0 {
				t.Fatal("no line result checked")
			}
		})
	}
}

// A line projected without its treaties (Options.Gross) keys none of
// them: no allowance_override item (a line's allowance_overrides on its
// treaty links, VB01_11a) and no input item for a treaty file or a table
// a treaty reads; projected with them, both are there.
func TestLCFKeyGrossDropsTreatyItems(t *testing.T) {
	root := copyTree(t)
	proj := filepath.Join(root, "testdata/golden/inputs/projection.yaml")
	body := mustReadFile(t, proj)
	with := strings.Replace(body, "    reinsurance: reinsurance_preneed.yaml\n",
		"    reinsurance:\n      - file: reinsurance_preneed.yaml\n        allowance_overrides:\n          coins_mp5_50: [0.60, 0.10]\n", 1)
	if with == body {
		t.Fatal("the golden preneed line names no reinsurance_preneed.yaml")
	}
	if err := os.WriteFile(proj, []byte(with), 0o644); err != nil {
		t.Fatal(err)
	}
	net, _ := lcfKeyOf(t, root, "preneed", nil, 0)
	gross, _ := lcfKeyOf(t, root, "preneed", func(o *Options) { o.Gross = true }, 0)
	if !strings.Contains(net.String(), "\nallowance_override 0 \"coins_mp5_50\" ") {
		t.Errorf("the net key has no allowance_override item:\n%s", net)
	}
	if strings.Contains(gross.String(), "allowance_override") {
		t.Errorf("the gross key lists an allowance_override:\n%s", gross)
	}
	if len(net.Overrides) == 0 || len(gross.Overrides) != 0 {
		t.Errorf("overrides: net %v, gross %v", net.Overrides, gross.Overrides)
	}
	if len(gross.Inputs) >= len(net.Inputs) {
		t.Errorf("the gross key keeps the treaties' files: net inputs %v, gross %v", net.Inputs, gross.Inputs)
	}
}
