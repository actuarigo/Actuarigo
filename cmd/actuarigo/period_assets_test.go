package main

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A close refreshed after an edit to an asset assumption solves its blocks
// again and gives what a close made from scratch gives; refreshed with
// nothing changed, it solves none (ACT-481: it kept the stored solve).
func TestPeriodRefreshAssetInputs(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	root := t.TempDir()
	for _, dir := range []string{"tables", "testdata", "regimes"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("../..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	model := filepath.Join(root, "testdata/reporting/ebs")
	clean := func() {
		for _, dir := range []string{"reporting/periods", "store", "reporting/store"} {
			if err := os.RemoveAll(filepath.Join(model, dir)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// period runs a verb and returns its log.
	period := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := periodCommand(append(args, "-model", filepath.Join(model, "projection.yaml"), "-date", "2026-01-31"), &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	fresh := func() {
		clean()
		period("new", "-input", "market="+filepath.Join(model, "reporting/market.yaml"))
		period("run")
	}
	solves := func(log string) (cached, run int) {
		for _, l := range strings.Split(log, "\n") {
			switch strings.TrimSpace(l) {
			case "cached ebs/bel_sba/block=deal_7":
				cached++
			case "start ebs/bel_sba/block=deal_7":
				run++
			}
		}
		return cached, run
	}
	// results are the close's balances and each node's results, by file.
	results := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, glob := range []string{"balances.run.csv", "results/*__*", "results/*__*/*"} {
			files, _ := filepath.Glob(filepath.Join(model, "reporting/periods/*", glob))
			for _, f := range files {
				if st, err := os.Stat(f); err != nil || st.IsDir() {
					continue
				}
				raw, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				_, name, _ := strings.Cut(f, ".tmp"+string(filepath.Separator))
				out[name] = string(raw)
			}
		}
		if len(out) < 10 {
			t.Fatalf("only %d results", len(out))
		}
		return out
	}
	bel := func() string {
		t.Helper()
		files, _ := filepath.Glob(filepath.Join(model, "reporting/periods/*/balances.run.csv"))
		if len(files) != 1 {
			t.Fatalf("balances %v", files)
		}
		f, err := os.Open(files[0])
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r[2] == "deal_7" && r[4] == "bel" {
				return r[6]
			}
		}
		t.Fatalf("no BEL in %v", rows)
		return ""
	}
	fresh()
	first := bel()
	if cached, run := solves(period("run", "-refresh")); cached == 0 || run != 0 {
		t.Errorf("nothing changed: %d solves from the store, %d run", cached, run)
	}
	for name, c := range map[string]struct {
		from, to string
		moves    bool // the BEL moves: the rules replace some of the segment's own keys
	}{
		"assets/class_assumptions.yaml": {"investment_expense: 0", "investment_expense: 0.004", true},
		"segments.yaml":                 {"portfolios: [fw_7]", "portfolios: [fw_7], opening_cash: 5000000", true},
		"assets/assumptions.yaml":       {"format_version", "# a note\nformat_version", false},
		"assets/strategy.yaml":          {"weights: {short: 0.3, middle: 0.4, long: 0.3}", "weights: {short: 0.8, middle: 0.1, long: 0.1}", false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(model, name)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(string(raw), c.from, c.to, 1)
			if body == string(raw) {
				t.Fatalf("no %q", c.from)
			}
			fresh()
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			defer os.WriteFile(path, raw, 0o644)
			if cached, run := solves(period("run", "-refresh")); cached != 0 || run == 0 {
				t.Errorf("edited: %d solves from the store, %d run", cached, run)
			}
			got, all := bel(), results()
			fresh()
			for name, body := range results() {
				if strings.Contains(all[name], "pruned: not run: only cached nodes depend on it") {
					continue
				}
				if all[name] != body {
					t.Errorf("%s: refreshed %.300s, from scratch %.300s", name, all[name], body)
				}
			}
			if want := bel(); got != want {
				t.Errorf("refreshed BEL %s, from scratch %s", got, want)
			}
			t.Logf("BEL %s, was %s", got, first)
			if (got != first) != c.moves {
				t.Errorf("BEL %s, was %s: moved %v, want %v", got, first, got != first, c.moves)
			}
		})
	}
}
