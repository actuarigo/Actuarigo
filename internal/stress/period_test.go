package stress

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// panics stands in for a close's two hooks: each panics as a program fault
// would, on the run's own goroutine.
type panics struct{ ladder bool }

func (panics) Workbook(period.ExhibitClose) ([]byte, error) { panic("the workbook broke") }
func (p panics) Ladder(*period.LadderBase) (*period.LadderPlan, error) {
	if p.ladder {
		panic("the ladder broke")
	}
	return nil, nil
}

// ACT-354: a panic in a close's run outside the graph's nodes took the
// command down (exit 2). In the results workbook it is the run's one line,
// the close run and its results kept; anywhere else it is the run's error,
// and the close reads as not run.
func TestACT354ClosePanicIsAnError(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Dir(testdata(t))
	for _, dir := range []string{"regimes", "testdata/reporting/thin_slice", "tables/USA_Mortality"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata", "reporting", "thin_slice")
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "")
	if err != nil {
		t.Fatal(err)
	}
	run := func(p panics) (*period.Period, *period.RunResult, error) {
		t.Helper()
		o := session.Options("test", nil, nil)
		o.Exhibits, o.Ladder = p, p
		f, err := period.Open(setup, model, o)
		if err != nil {
			t.Fatal(err)
		}
		c, err := f.Get("2026-01-31")
		if err != nil {
			if c, err = f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting", "market.yaml")}}}, "2026-01-31", "none"); err != nil {
				t.Fatal(err)
			}
		}
		res, err := c.Run(context.Background())
		return c, res, err
	}
	within(t, 5*time.Second, func() {
		c, res, err := run(panics{})
		if err != nil || !strings.Contains(res.WorkbookNotWritten, "internal error: the workbook broke") {
			t.Errorf("the workbook: %+v, error %v", res, err)
			return
		}
		if _, _, err := c.Waiting(); err != nil {
			t.Errorf("the close does not read as run: %v", err)
		}
		c, _, err = run(panics{ladder: true})
		if err == nil || !strings.Contains(err.Error(), "internal error: the ladder broke") {
			t.Errorf("the ladder: error %v", err)
		}
		if _, _, err := c.Waiting(); err == nil {
			t.Error("the close whose run stopped reads as run")
		}
	})
}
