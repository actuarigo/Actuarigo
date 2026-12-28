package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestDeclaredStressInputs(t *testing.T) {
	dir := t.TempDir()
	stress := write(t, dir, "stress.yaml", "format_version: 2\nsensitivities:\n  - {name: generic, all_lines: input.yaml}\n")
	declaration := []plan.StressDecl{{File: stress, ShockSetting: "user_shock"}}
	for _, body := range []string{"format_version: 2\n", "format_version: 2\nlapse: {}\n", "format_version: 2\nlapse: {rates_by_policy_year: []}\n"} {
		file := write(t, dir, "input.yaml", body)
		missing := DeclaredStressRequirement(stress, declaration)
		if missing == nil || missing.Kind != "stress" || missing.File != file || !strings.Contains(missing.What, "user_shock") {
			t.Fatalf("missing required operator: %+v", missing)
		}
		if value := DeclaredStressRequirement(stress, nil); value != nil {
			t.Fatalf("legacy identity stress rejected: %+v", value)
		}
	}
	for _, operator := range []string{"times: 1", "times: 1.2", "plus: 0"} {
		write(t, dir, "input.yaml", "format_version: 2\nlapse: {scalar: {"+operator+"}}\n")
		if missing := DeclaredStressRequirement(stress, declaration); missing != nil {
			t.Fatal(missing)
		}
	}
	// Its file named with \, as a file saved on Windows can hold.
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	filled := write(t, dir, filepath.Join("sub", "input.yaml"), "format_version: 2\nlapse: {scalar: {times: 1.2}}\n")
	named := write(t, dir, "named.yaml", "format_version: 2\nsensitivities:\n  - {name: generic, all_lines: sub\\input.yaml}\n")
	if missing := DeclaredStressRequirement(named, []plan.StressDecl{{File: named, ShockSetting: "user_shock"}}); missing != nil {
		t.Fatalf("%s: %+v", filled, missing)
	}
	// Exact declared-file matching: a different stress gets no new contract.
	write(t, dir, "input.yaml", "format_version: 2\n")
	if missing := DeclaredStressRequirement(stress, []plan.StressDecl{{File: filepath.Join(dir, "other.yaml"), ShockSetting: "user_shock"}}); missing != nil {
		t.Fatal(missing)
	}
}

func TestDeclaredStressClearedCompile(t *testing.T) {
	dir := t.TempDir()
	stress := write(t, dir, "up.yaml", "format_version: 2\nsensitivities:\n  - {name: up, all_lines: input.yaml}\n")
	input := write(t, dir, "input.yaml", "format_version: 2\n")
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: required
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
  - {name: shock, kind: rate}
stresses:
  - {file: up.yaml, shock_setting: shock}
steps:
  - {id: stress, kind: run, per: stress, stresses: [up], solve: {target: run_off}, when: 'setting.method == sba'}
`))
	_, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"required": {"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}, "shock": 0.2}}}, []*plan.Plan{p}, fixture(t), Inputs{Stresses: map[string]map[string]string{"required": {"up": stress}}})
	if err != nil || len(req.Inputs) != 1 || req.Inputs[0].Kind != "stress" || req.Inputs[0].File != input || req.Inputs[0].Member != "block=trad" {
		t.Fatalf("scoped missing shock: %v %+v", err, req)
	}
	// The same legacy no-op sensitivity remains valid without an explicit
	// paired-shock declaration; no new default requirement is introduced.
	p.Stresses = nil
	_, legacy, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"required": {"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}, "shock": 0.2}}}, []*plan.Plan{p}, fixture(t), Inputs{Stresses: map[string]map[string]string{"required": {"up": stress}}})
	if err != nil || !legacy.Empty() {
		t.Fatalf("legacy identity sensitivity changed: %v %+v", err, legacy)
	}

}
