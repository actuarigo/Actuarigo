package period

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// TestIFRS17CloseResultsNotice: an IFRS 17 close's results for the pages
// start with the basis's notice (the unvetted note, then the basis's own
// sentence) and still read back; another basis's file has none (EBS here),
// as before.
func TestIFRS17CloseResultsNotice(t *testing.T) {
	model, setup, _ := ifrs17Fixture(t, "payout")
	m, err := runner.LoadModel(runner.Options{Projection: model.Projection, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir(), ReportingProjectionKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	// Something for the pages: one record not valued (made up).
	req := compile.Requirements{EntityNotValued: []compile.EntityNotValued{{Basis: "made_up", Entity: "payout_co", Reason: "made up", Count: 1, Text: "1 record was not valued (made up)."}}}
	write := func(regime string) string {
		t.Helper()
		p, err := plan.Load(filepath.Join("..", "..", "regimes", regime, "plan.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := writeCloseResults(dir, &prepared{model: m, setup: setup, plans: []*plan.Plan{p}}, req, &rungraph.Report{}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, CloseResultsFile))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeCloseResults(raw); err != nil {
			t.Errorf("%s: %s does not read back: %v", regime, CloseResultsFile, err)
		}
		return string(raw)
	}
	raw := write("ifrs17")
	if first, _, _ := strings.Cut(raw, "\n"); first != "# "+yamlx.UnvettedNote+" These are not IFRS 17 financial statements." {
		t.Errorf("an IFRS 17 %s starts %q, want the unvetted note, then the basis's own sentence", CloseResultsFile, first)
	}
	if other := write("ebs"); strings.HasPrefix(other, "#") {
		t.Errorf("an EBS %s carries a notice:\n%s", CloseResultsFile, other)
	}
}
