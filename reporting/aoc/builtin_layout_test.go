package aoc

import (
	"context"
	"encoding/csv"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// Two closes on holdings read through the built-in layout (ACT-360): they
// are not rolled forward, so the ladder's steps differ from those through an
// equivalent layout file, and its notes say so in plain words. Every
// component still sums from opening to closing, and both equal the layout
// file's.
func TestTwoClosesBuiltinHoldingsLayout(t *testing.T) {
	t.Parallel()
	builtin, err := assets.BuiltinLayoutFiles()
	if err != nil {
		t.Fatal(err)
	}
	// run signs a January close, changes the model and runs April's: the
	// movements by component and row, and the notes of its steps.
	run := func(t *testing.T, layout string) (map[string]map[string]float64, map[string]string) {
		f, model, dir := ebsChain(t, false)
		ebsThreeScenarios(t, dir)
		write(t, filepath.Join(dir, "assets/own.yaml"), string(builtin["legacy_bond_holdings.yaml"]))
		edit := func(path, from, to string) {
			t.Helper()
			path = filepath.Join(dir, path)
			raw := ebsRead(t, path)
			if strings.Count(raw, from) != 1 {
				t.Fatalf("%s: %q is there %d times", path, from, strings.Count(raw, from))
			}
			write(t, path, strings.Replace(raw, from, to, 1))
		}
		edit("projection.yaml", "layout: assets/layout.yaml", "layout: "+layout)
		// The built-in layout has no sba_category, the file's last column.
		holdings := filepath.Join(dir, "assets/holdings.csv")
		lines := strings.Split(strings.TrimSpace(ebsRead(t, holdings)), "\n")
		for i, l := range lines {
			lines[i] = l[:strings.LastIndex(l, ",")]
		}
		write(t, holdings, strings.Join(lines, "\n")+"\n")
		closeAt := func(date, prior string) *period.Period {
			t.Helper()
			p, err := f.New(model, date, prior)
			if err != nil {
				t.Fatal(err)
			}
			r, err := p.Run(context.Background())
			if err != nil || len(r.Open) > 0 || len(r.Failed) > 0 {
				t.Fatalf("%s: open %v failed %v %v", date, r.Open, r.Failed, err)
			}
			return p
		}
		if err := closeAt("2026-01-31", "").Sign("test"); err != nil {
			t.Fatal(err)
		}
		ebsChange(t, dir)
		p := closeAt("2026-04-30", "2026-01-31")
		cr := csv.NewReader(strings.NewReader(ebsRead(t, filepath.Join(p.Dir, period.MovementsFile))))
		cr.Comment = '#'
		rows, err := cr.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		col := map[string]int{}
		for i, h := range rows[0] {
			col[h] = i
		}
		moves := map[string]map[string]float64{}
		for _, r := range rows[1:] {
			k := strings.Join([]string{r[col["entity"]], r[col["block"]], r[col["unit"]], r[col["component"]]}, "/")
			v, err := strconv.ParseFloat(r[col["value"]], 64)
			if err != nil {
				t.Fatal(err)
			}
			if moves[k] == nil {
				moves[k] = map[string]float64{}
			}
			moves[k][r[col["row"]]] += v
		}
		graph, err := p.ReadDisplayGraph(period.ReadbackOptions{})
		if err != nil || graph == nil || len(graph.Ladders) != 1 {
			t.Fatalf("ladder %+v %v", graph, err)
		}
		notes := map[string]string{}
		for _, r := range graph.Ladders[0].Rungs {
			notes[r.Row] = strings.Join(r.Notes, "\n")
		}
		return moves, notes
	}
	var file, own map[string]map[string]float64
	var notes map[string]string
	t.Run("closes", func(t *testing.T) {
		t.Run("file", func(t *testing.T) { t.Parallel(); file, _ = run(t, "assets/own.yaml") })
		t.Run("builtin", func(t *testing.T) { t.Parallel(); own, notes = run(t, assets.BuiltinLegacyHoldings) })
	})
	if t.Failed() {
		return
	}
	if len(own) == 0 || len(own) != len(file) {
		t.Fatalf("%d components, through the layout file %d", len(own), len(file))
	}
	last := false
	for k, rows := range own {
		sum := 0.0
		for row, v := range rows {
			if row != Closing {
				sum += v
			}
		}
		if c := rows[Closing]; math.Abs(sum-c) > 1e-9*math.Max(1, math.Abs(c)) {
			t.Errorf("%s: opening and movements %v, closing %v", k, sum, c)
		}
		for _, row := range []string{Opening, Closing} {
			if rows[row] != file[k][row] {
				t.Errorf("%s %s: %v, through the layout file %v", k, row, rows[row], file[k][row])
			}
		}
		if strings.HasSuffix(k, "/deal_7//bel") {
			t.Logf("%s\nbuilt-in %v\nfile     %v", k, rows, file[k])
			last = math.Abs(rows[RowOtherEndpoint]) > 1 && rows[ExperienceAsset] == 0
		}
	}
	if !last {
		t.Error("the holdings' movement is not in the last step, as the notes say")
	}
	for _, row := range []string{Expected, ExperienceAsset} {
		if strings.Count(notes[row], "is read through a built-in layout, so its holdings are not rolled forward between closes. Their whole movement is shown in the last step before closing; the opening and closing balances are right.") != 1 {
			t.Errorf("%s notes:\n%s", row, notes[row])
		}
	}
	for row, n := range notes {
		if strings.Contains(n, "cannot place") || strings.Contains(n, "account membership changed") || strings.Contains(n, "no account transfer inferred") {
			t.Errorf("%s notes:\n%s", row, n)
		}
	}
}
