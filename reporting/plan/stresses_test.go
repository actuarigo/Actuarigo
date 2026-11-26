package plan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequiredStressDeclarations(t *testing.T) {
	dir := t.TempDir()
	load := func(metadata string) (*Plan, error) {
		t.Helper()
		file := filepath.Join(dir, "plan.yaml")
		text := "format_version: 1\nregime: generic\nsettings: [{name: shock, kind: rate, per: block}, {name: label, kind: text}]\n" + metadata + "\nsteps: [{id: value, kind: derived, fn: scale, args: {by: 1}}]\n"
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
		return Load(file)
	}
	p, err := load("stresses: [{file: stresses/up.yaml, shock_setting: shock}]")
	if err != nil || len(p.Stresses) != 1 || p.Stresses[0].File != filepath.Join(dir, "stresses/up.yaml") || p.Stresses[0].ShockSetting != "shock" {
		t.Fatalf("declared stress: %+v %v", p, err)
	}
	p, err = load("stresses: [{name: up, shock_setting: shock, change: {target: lapse.scalar, operator: times, direction: up}}]")
	if err != nil || p.StressChange("up") == nil || p.Stresses[0].File != "" || p.Stresses[0].Change.Direction != "up" {
		t.Fatalf("declared change: %+v %v", p, err)
	}
	for _, test := range []struct{ yaml, want string }{
		{"stresses: [{shock_setting: shock, change: {target: x, operator: times, direction: up}}]", "names the stress"},
		{"stresses: [{name: up, change: {target: x, operator: times, direction: up}}]", "names the stress"},
		{"stresses: [{name: up, shock_setting: shock, file: up.yaml, change: {target: x, operator: times, direction: up}}]", "no file"},
		{"stresses: [{name: up, shock_setting: shock, change: {target: x, operator: times, direction: up, typo: 1}}]", "typo"},
		{"stresses: [{name: up, shock_setting: shock, change: {target: x, operator: times, direction: up}}, {name: up, shock_setting: shock, change: {target: x, operator: times, direction: down}}]", "declared twice"},
		{"stresses: [{name: up, file: up.yaml}]", "name: belongs"},
		{"stresses: [{shock_setting: shock}]", "needs file"},
		{"stresses: [{file: up.yaml, shock_setting: missing}]", "not a declared setting"},
		{"stresses: [{file: up.yaml, shock_setting: label}]", "must be numeric"},
		{"stresses: [{file: up.yaml, typo: x}]", "typo"},
		{"stresses: [{file: up.yaml}, {file: up.yaml}]", "declared twice"},
		// A stress file is not compared with its shock (EB3): comparison:
		// is not a key.
		{"stresses: [{file: up.yaml, shock_setting: shock, comparison: {target: x, operator: times, direction: up}}]", "comparison"},
	} {
		if _, err := load(test.yaml); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want %s", test.yaml, err, test.want)
		}
	}
}

func TestRequiredStressInheritance(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "base")
	child := filepath.Join(root, "child")
	for _, dir := range []string{base, child} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	text := "format_version: 1\nregime: generic\nsettings: [{name: shock, kind: rate}]\nstresses: [{file: up.yaml, shock_setting: shock}]\nsteps: [{id: value, kind: derived, fn: scale, args: {by: 1}}]\n"
	if err := os.WriteFile(filepath.Join(base, "plan.yaml"), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(child, "plan.yaml")
	if err := os.WriteFile(file, []byte("extends: ../base/plan.yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	inherited, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if inherited.Stresses[0].File != filepath.Join(base, "up.yaml") {
		t.Fatalf("inherited file moved: %v", inherited.Stresses)
	}
	if err = os.WriteFile(file, []byte("extends: ../base/plan.yaml\nstresses: [{file: local_up.yaml, shock_setting: shock}]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	overridden, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(overridden.Stresses) != 1 || overridden.Stresses[0].File != filepath.Join(child, "local_up.yaml") {
		t.Fatalf("local filled copy lost: %v", overridden.Stresses)
	}
}
