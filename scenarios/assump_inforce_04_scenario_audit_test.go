//go:build audit

package scenarios

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditDuplicateScenarioHeaderR2(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "rates.yaml")
	write(t, p, "file: {path: rates.csv}\nscenario: {column: s}\ntime: {column: t}\ntenors: [{tenor: 1y, column: r}]\n")
	write(t, filepath.Join(d, "rates.csv"), "s,t,r,R\n1,0,0.05,0.50\n")
	got, err := LoadInterestRates(p)
	if err == nil {
		t.Fatalf("duplicate rate column accepted; selected %g", got.Rate(1, 0, 0))
	}
	if !strings.Contains(strings.ToLower(err.Error()), "duplic") && !strings.Contains(err.Error(), "twice") {
		t.Fatal(err)
	}
}
