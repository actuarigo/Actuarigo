//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product's allowance override from a table (ACT-482) is kept by a save of
// the deal's treaty page, a new name for the treaty included, and the run
// pays the allowance of the same values typed (it paid none).
func TestTreatyPageKeepsOverrideFromTable(t *testing.T) {
	e := newEnvWith(t, dealProjection)
	e.createClosedBlock(false)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	swap := func(old, with string) {
		t.Helper()
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		after := bytes.Replace(raw, []byte(old), []byte(with), 1)
		if bytes.Equal(after, raw) {
			t.Fatalf("the projection has no %q:\n%s", old, raw)
		}
		if err := os.WriteFile(p, after, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const typed, table = "funds_withheld_1: [0.05]", "funds_withheld_1: {from_table: term_allowance.csv}"
	if err := os.WriteFile(filepath.Join(e.td, "term_allowance.csv"), []byte("policy_year,rate\n1,0.05\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	swap(typed, table)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.typeIn(`#treaty-page [data-keys~='name'] input[type=text]`, "fw_block")
	e.typeIn(`#treaty-page [data-keys~='modco_rate'] input[type=text]`, "0.045")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	e.noErrors("a deal with an override from a table")
	ceded := func() string {
		t.Helper()
		out := t.TempDir()
		if err := runner.Run(context.Background(), runner.Options{Projection: p, Lines: "term", Nonforfeiture: "none", Financials: "none", Out: out, Workers: 1}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(out, "term/reinsurance_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	fromTable := ceded()
	swap(strings.Replace(table, "funds_withheld_1", "fw_block", 1), "fw_block: [0.05]")
	if fromTable != ceded() {
		t.Error("the run on the saved table is not the run on its values typed")
	}
	swap("fw_block: [0.05]", "fw_block: []")
	if fromTable == ceded() {
		t.Error("the override pays no allowance")
	}
}
