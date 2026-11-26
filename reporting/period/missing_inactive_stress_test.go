package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

const missingDeclaredStressPlan = `format_version: 1
regime: t
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
  - {name: shock, kind: rate}
stresses:
  - {file: absent/up.yaml, shock_setting: shock}
steps:
  - {id: stress, kind: run, per: stress, stresses: [up], solve: {target: run_off}, when: 'setting.method == sba'}
  - {id: affected, kind: derived, per: block, fn: difference, of: [stress.up, constant], args: {floor: 0}, when: 'setting.method == sba'}
  - {id: constant, kind: derived, per: block, fn: scale, args: {by: 7}}
  - {id: close, kind: balances, write: [constant]}
`

func TestDeclaredStressPeriodGateBeforeMissingFile(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "inactive missing file", true: "active missing file"}[active], func(t *testing.T) {
			model, _, _ := chainFixture(t, missingDeclaredStressPlan)
			dir := filepath.Dir(model.Projection)
			file := filepath.Join(dir, "reporting.yaml")
			method := "standard"
			if active {
				method = "{default: standard, blocks: {a: sba}}"
			}
			write(t, file, readText(t, file)+"settings:\n  method: "+method+"\n")
			setup, err := reporting.LoadSetup(file, "v")
			if err != nil {
				t.Fatal(err)
			}
			folder := open(t, setup, model)
			p, err := folder.New(model, "2026-01-31", "")
			if err != nil {
				t.Fatalf("New eagerly opened inactive/absent stress: %v", err)
			}
			inputs, err := p.Inputs()
			if err != nil {
				t.Fatal(err)
			}
			for _, input := range inputs {
				if strings.HasSuffix(input.File, "absent/up.yaml") {
					t.Fatalf("absent stress entered frozen inputs: %+v", input)
				}
			}
			run, err := p.Run(context.Background())
			if err != nil || len(run.Failed) > 0 {
				t.Fatalf("run %+v %v", run, err)
			}
			if !active {
				if len(run.Open) > 0 {
					t.Fatal(run.Open)
				}
				for _, node := range run.Report.Nodes {
					if strings.Contains(node.ID, "/stress/") || strings.HasPrefix(node.ID, "lcf/") {
						t.Fatalf("inactive stress emitted body/key %s %s", node.ID, node.Key)
					}
				}
				return
			}
			if len(run.Open) != 1 {
				t.Fatalf("active missing stress requirements %v", run.Open)
			}
			value := reportResult(t, run.Report, "t/affected/block=a")
			if value.NotComputed == "" {
				t.Fatalf("missing stress silently became a numeric loss: %+v", value)
			}
			if _, ok := run.Report.Output("t/affected/block=b"); ok {
				t.Fatal("standard block was affected")
			}
			entries, err := p.RequirementEntries()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range entries {
				if entry.Kind == "stress" && entry.Member == "block=a" && strings.HasSuffix(entry.File, "absent/up.yaml") {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing typed file/member source: %+v", entries)
			}
			for _, node := range run.Report.Nodes {
				if strings.Contains(node.ID, "/stress/") && strings.Contains(node.ID, "block=b") {
					t.Fatal(node.ID)
				}
			}
		})
	}
}
