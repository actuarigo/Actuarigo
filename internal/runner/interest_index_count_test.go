package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A projection's index file must have as many scenarios as the interest
// file put in its place only when a line reads it: with no line on indexed
// strategies a one-path index file is dropped, not refused.
func TestInterestScenariosIndexCountOnlyWhenRead(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("rates.csv", "scenario,time,1y\n1,0,0.01\n2,0,0.02\n3,0,0.03\n")
	interest := write("rates.yaml", "name: three\nfile: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors: [{tenor: 1y, column: 1y}]\n")
	write("index.csv", "scenario,month,IDX\n1,0,100\n1,12,110\n")
	levels, err := scenarios.LoadIndexLevels(write("index.yaml", "name: one\nfile: {path: index.csv}\nscenario: {column: scenario}\ntime: {column: month}\nindices: [{index: IDX, column: IDX}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, reads := range []bool{true, false} {
		lv := &lineVariant{}
		lv.sh.settings.IndexLevels = &levels
		err := lv.interestScenarios(interest, ScenarioIndexInherit, reads)
		switch {
		case reads && (err == nil || !strings.Contains(err.Error(), "index file")):
			t.Errorf("a line reads the index file: want the count refused, got %v", err)
		case !reads && err != nil:
			t.Errorf("no line reads the index file: %v", err)
		case !reads && lv.sh.settings.IndexLevels != nil:
			t.Error("the unread index file is kept")
		}
	}
}
