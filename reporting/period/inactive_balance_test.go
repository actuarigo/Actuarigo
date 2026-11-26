package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

const optionalBalancePlan = `format_version: 1
regime: t
settings:
  - {name: active, kind: bool, per: block}
  - {name: amount, kind: number, per: block}
steps:
  - {id: optional, kind: derived, per: block, fn: scale, args: {by: setting.amount}, when: 'setting.active == true'}
  - {id: close, kind: balances, per: block, write: [optional]}
`

func TestBalanceWriteInactiveSource(t *testing.T) {
	for _, tc := range []struct {
		name, settings, replace string
		wantRows                int
		missing                 bool
	}{
		{"all false", "active: false", "", 0, false},
		{"one true one false", "active: {default: false, blocks: {a: true}}\n  amount: 7", "", 1, false},
		{"unknown gate", "amount: 7", "", 0, true},
		{"active missing input", "active: true", "", 0, true},
		{"unknown source", "active: false", "unknown", 0, true},
		{"active runtime failure", "active: true", "runtime", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := optionalBalancePlan
			if tc.replace == "unknown" {
				text = strings.Replace(text, "write: [optional]", "write: [unknown]", 1)
			}
			if tc.replace == "runtime" {
				text = strings.Replace(text, "  - {id: optional", "  - {id: one, kind: derived, fn: scale, args: {by: 1}}\n  - {id: zero, kind: derived, fn: scale, args: {by: 0}}\n  - {id: optional", 1)
				text = strings.Replace(text, "fn: scale, args: {by: setting.amount}", "fn: ratio, of: [one,zero]", 1)
			}
			if tc.replace == "unknown" {
				registry := plan.NewRegistry()
				if err := compile.Register(registry); err != nil {
					t.Fatal(err)
				}
				_, err := plan.LoadWith(write(t, filepath.Join(t.TempDir(), "plan.yaml"), text), registry)
				if err == nil || !strings.Contains(err.Error(), "write names \"unknown\"") {
					t.Fatalf("unknown write silently omitted: %v", err)
				}
				return
			}
			model, _, _ := chainFixture(t, text)
			file := filepath.Join(filepath.Dir(model.Projection), "reporting.yaml")
			write(t, file, readText(t, file)+"settings:\n  "+tc.settings+"\n")
			setup, err := reporting.LoadSetup(file, "v")
			if err != nil {
				t.Fatal(err)
			}
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil || len(run.Failed) > 0 {
				t.Fatalf("run %+v %v", run, err)
			}
			if (len(run.Open) > 0) != tc.missing {
				t.Fatalf("requirements %v", run.Open)
			}
			rows, duplicates := closing(run.Report)
			if len(rows) != tc.wantRows || len(duplicates) > 0 {
				t.Fatalf("ledger rows %+v duplicates %v", rows, duplicates)
			}
			for _, row := range rows {
				if row.Name != "optional" || row.Value != 7 || row.Block != "a" {
					t.Fatalf("unexpected ledger value %+v", row)
				}
			}
		})
	}
}
