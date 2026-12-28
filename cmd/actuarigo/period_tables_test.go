package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A close takes its own copy of every file the model reads, so a model whose
// treaty, deal, allowance override or asset class reads a number from a table
// can be closed, and the close lists the table (ACT-481, ACT-482).
func TestPeriodNewTakesTables(t *testing.T) {
	for name, c := range map[string]struct{ model, file, from, to, table string }{
		"a treaty":       {"ifrs17", "reinsurance/coins_50.yaml", "quota_share: 0.50", "quota_share: {from_table: own.csv}", "0.5"},
		"a deal":         {"ebs", "deal_7.yaml", "quota_share: 0.5", "quota_share: {from_table: own.csv}", "0.5"},
		"an override":    {"ifrs17", "projection.yaml", "reinsurance: reinsurance/coins_50.yaml", "reinsurance: [{file: reinsurance/coins_50.yaml, allowance_overrides: {coins_term_50: {from_table: own.csv}}}]", "rate"},
		"an asset class": {"ebs", "assets/class_assumptions.yaml", "investment_expense: 0", "investment_expense: {from_table: own.csv}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"tables", "testdata"} {
				if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("../..", dir))); err != nil {
					t.Fatal(err)
				}
			}
			model := filepath.Join(root, "testdata/reporting", c.model)
			file := filepath.Join(model, c.file)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(string(raw), c.from, c.to, 1)
			if body == string(raw) {
				t.Fatalf("%s has no %q", c.file, c.from)
			}
			table := "sex,value\nM," + c.table + "\nF," + c.table + "\n"
			if c.table == "" {
				table = "kind,value\nbonds,0.001\n"
			}
			if c.table == "rate" {
				table = "policy_year,rate\n1,0.5\n"
			}
			own := filepath.Join(filepath.Dir(file), "own.csv")
			for path, text := range map[string]string{file: body, own: table} {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			args := []string{"new", "-model", filepath.Join(model, "projection.yaml"), "-date", "2026-01-31"}
			if err := periodCommand(args, &out); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			listed := false
			err = filepath.WalkDir(model, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.Name() != "inputs.csv" {
					return err
				}
				b, err := os.ReadFile(p)
				listed = listed || strings.Contains(string(b), "own.csv,")
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if !listed {
				t.Error("the close's inputs.csv does not list the table")
			}
		})
	}
}
