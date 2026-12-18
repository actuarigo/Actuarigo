package runner

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestScenariosOfOneLineSideBySide (LIM-VMS-005): the scenarios of a
// line that reads them (an FDA, an FIA) projected at once, each on its own prepared line (scenarioLine),
// give the results one at a time gives, and the same keys.
func TestScenariosOfOneLineSideBySide(t *testing.T) {
	for _, line := range []string{"fda", "fia"} {
		t.Run(line, func(t *testing.T) { sideBySide(t, line) })
	}
}

func sideBySide(t *testing.T, line string) {
	ctx := context.Background()
	seq := graphModel(t)
	pl, err := seq.line(line, variant{})
	if err != nil {
		t.Fatal(err)
	}
	var nums []int
	for sc := 1; sc <= min(pl.engine.Scenarios(), 4); sc++ {
		nums = append(nums, sc)
	}
	if len(nums) < 2 {
		t.Fatalf("the fixture has %d scenarios: the test needs two or more", len(nums))
	}
	want := map[int]*LineValue{}
	for _, sc := range nums {
		if want[sc], err = seq.ProjectLine(ctx, LineRun{Line: line, Scenario: sc}); err != nil {
			t.Fatal(err)
		}
	}
	par := graphModel(t)
	got := make([]*LineValue, len(nums))
	errs := make([]error, len(nums))
	var wg sync.WaitGroup
	for round := range 2 { // twice: the second round reads the store or a spare
		for i, sc := range nums {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got[i], errs[i] = par.ProjectLine(ctx, LineRun{Line: line, Scenario: sc})
			}()
		}
		wg.Wait()
		for i, sc := range nums {
			if errs[i] != nil {
				t.Fatalf("round %d, scenario %d: %v", round+1, sc, errs[i])
			}
			w, g := want[sc], got[i]
			if g.Key != w.Key {
				t.Errorf("scenario %d: key %s side by side, %s one at a time", sc, g.Key, w.Key)
			}
			if !reflect.DeepEqual(g.lr.res.Groups[projection.TotalGroup], w.lr.res.Groups[projection.TotalGroup]) {
				t.Errorf("round %d, scenario %d: the total differs between side by side and one at a time", round+1, sc)
			}
		}
	}
	if s, w := got[0].lr.res.Groups[projection.TotalGroup], got[1].lr.res.Groups[projection.TotalGroup]; reflect.DeepEqual(s, w) {
		t.Error("scenarios 1 and 2 give the same total: the fixture does not read its scenarios")
	}
}
