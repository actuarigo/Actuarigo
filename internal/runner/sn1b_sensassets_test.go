package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN1b §2.4: a stress's key no class of the selected portfolios takes is
// an error, as an all-lines key no line takes is; on a pool where some
// class takes it, the run log says per class which keys it leaves alone.
func TestAssetSensitivityKeyNoClassTakes(t *testing.T) {
	dir := poolModel(t)
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("all_prepay.yaml", "prepayment: {cpr: 0.05}\n")
	write("a_calls.yaml", "extends: assumptions.yaml\nextension: {trigger: 0.01, share: 0.5, months: 12}\n")
	write("sens.yaml", "sensitivities:\n  - name: prepay\n    all_portfolios: all_prepay.yaml\n")
	o := poolOptions(t, dir)
	o.Sensitivities = filepath.Join(dir, "sens.yaml")
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "all_prepay.yaml: no asset class of the selected portfolios takes prepayment (classes ") {
		t.Errorf("all_portfolios: got %v", err)
	}
	write("sens2.yaml", "sensitivities:\n  - name: ext\n    portfolios: {treaty_a_fw: a_calls.yaml}\n")
	o.Sensitivities = filepath.Join(dir, "sens2.yaml")
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "portfolio treaty_a_fw: "+filepath.Join(dir, "a_calls.yaml")+": no asset class of the selected portfolios takes extension") {
		t.Errorf("portfolios: got %v", err)
	}

	layer := write("mixed.yaml", "investment_expense: {times: 2}\nprepayment: {cpr: 0.05}\ncalls: {threshold: 0.02}\n")
	notes, err := notTakenNotes("p", []assets.ClassSpec{{Name: "Bonds", Type: assets.ClassBonds}, {Name: "Loans", Type: assets.ClassCML}, {Name: "Any"}},
		[]yamlx.Layer{{Path: layer}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"portfolio p class Bonds: prepayment not applied (a bonds class does not take it)", "portfolio p class Loans: calls not applied (a cml class does not take it)"}
	if !slices.Equal(notes, want) {
		t.Errorf("notes %q", notes)
	}
}
