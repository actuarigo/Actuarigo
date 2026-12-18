package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
)

// Engine returns what it returned before CL2a: the stamp with the whole
// commit (buildstamp.Engine), so a close's period.yaml comes out the same,
// character for character, and every stored close still checks. Under go
// test the binary records no commit.
func TestEngineUnchanged(t *testing.T) {
	for v, want := range map[string]string{"": "actuarigo dev (rev unknown)", "0.1.0": "actuarigo 0.1.0 (rev unknown)"} {
		if got := Engine(v); got != want {
			t.Errorf("Engine(%q) = %q, want %q", v, got, want)
		}
	}
	if got, want := Engine("0.2.0"), buildstamp.Engine("0.2.0", buildstamp.Read()); got != want {
		t.Errorf("Engine = %q, buildstamp.Engine = %q", got, want)
	}
}

// A close's run_log.txt starts with the line a projection run's log
// starts with: the build's stamp and when the run started (the period's
// clock). period.yaml's engine is unchanged.
func TestRunLogStartsWithStamp(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(p.Dir, RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(raw), "\n"); first != "actuarigo test (rev unknown), started 2026-02-03T09:12:00Z" {
		t.Errorf("run_log.txt's first line %q", first)
	}
	if p.Meta.Engine != "actuarigo test (rev unknown)" {
		t.Errorf("period.yaml's engine %q", p.Meta.Engine)
	}
}
