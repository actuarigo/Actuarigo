package period

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// givenClose is what the scenario file tests read of a close of the EBS
// fixture: deal_7's best estimate liability, its lapse cost, each
// scenario's required starting market value, the binding scenario's note
// and the close's information.
type givenClose struct {
	bel, lapc float64
	values    []float64
	binding   string
	info      string
}

const givenSBA = "ebs/bel_sba/block=deal_7"

func readGivenClose(t *testing.T, p *Period, run *RunResult) givenClose {
	t.Helper()
	out := givenClose{bel: scalar(t, p.Dir, givenSBA), lapc: scalar(t, p.Dir, "ebs/lapc/block=deal_7"), info: readText(t, filepath.Join(p.Dir, RequirementsFile))}
	table, err := rungraph.ReadScenarios(filepath.Join(p.Dir, ResultsFolder), givenSBA)
	if err != nil || table == nil {
		t.Fatalf("scenario table %+v %v", table, err)
	}
	for _, row := range table.Rows {
		out.values = append(out.values, row.Values[0])
	}
	for _, n := range reportResult(t, run.Report, givenSBA).Notes {
		if strings.HasPrefix(n, "binding scenario ") {
			out.binding = n
		}
	}
	if out.binding == "" {
		t.Fatal("no binding scenario is named")
	}
	return out
}

// givenRun runs the EBS fixture's close after edit, which may name a
// scenario file in the copied fixture's curves file.
func givenRun(t *testing.T, edit func(dir string)) givenClose {
	t.Helper()
	model, _, dir := ebsFixture(t)
	if edit != nil {
		edit(dir)
	}
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	return readGivenClose(t, p, run)
}

// writeNine writes the nine scenarios the program builds for the fixture's
// close (the generators' bma_sba on the risk-free curve rf, to the
// valuation's 15-year horizon) as a scenario file, scenarios/<name>.yaml
// and its CSV beside the curves file, keeping the scenarios pick lists in
// that order under the numbers 1 to len(pick); it names the file in the
// curves file under the plan's set.
func writeNine(t *testing.T, dir, name string, pick []int) {
	t.Helper()
	market := filepath.Join(dir, "reporting/market.yaml")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := snap.Curve("rf")
	if err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(t.TempDir(), "built.yaml")
	if _, err := generate.Run(context.Background(), &generate.Config{Path: market, Generator: "bma_sba", Months: 15 * 12, ValuationDate: snap.ValuationDate, Curve: rf.StartingCurve,
		Deterministic: generate.DeterministicSettings{Definition: "default"}, Output: generate.OutputPaths{Interest: built}}, generate.Options{Workers: 1}); err != nil {
		t.Fatal(err)
	}
	rates, err := scenarios.LoadInterestRates(built)
	if err != nil {
		t.Fatal(err)
	}
	if len(rates.Scenarios) != 9 {
		t.Fatalf("the program builds %d scenarios", len(rates.Scenarios))
	}
	// The built file's rows by scenario, as written.
	rows := map[int][]string{}
	lines := strings.Split(strings.TrimRight(readText(t, rates.DataFile), "\n"), "\n")
	for _, l := range lines[1:] {
		var k int
		num, rest, _ := strings.Cut(l, ",")
		if _, err := fmt.Sscan(num, &k); err != nil {
			t.Fatalf("row %q: %v", l, err)
		}
		rows[k] = append(rows[k], rest)
	}
	var b strings.Builder
	b.WriteString(lines[0] + "\n")
	for i, k := range pick {
		for _, rest := range rows[k] {
			fmt.Fprintf(&b, "%d,%s\n", i+1, rest)
		}
	}
	folder := filepath.Join(dir, "reporting/scenarios")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, name+".csv"), b.String())
	layout := strings.Replace(readText(t, built), "path: "+filepath.Base(rates.DataFile), "path: "+name+".csv", 1)
	if !strings.Contains(layout, "path: "+name+".csv") {
		t.Fatalf("the built description names its data file another way:\n%s", layout)
	}
	write(t, filepath.Join(folder, name+".yaml"), layout)
	write(t, market, readText(t, market)+"shock_sets:\n  bma_sba: {file: scenarios/"+name+".yaml}\n")
}

// EF1c: a close's curves file may name a scenario file for the
// scenario-based approach. The nine the program builds, written out and
// named, give the same best estimate liability, lapse cost, scenario
// values and binding scenario; three of them run as three; the nine in
// another order give the same result, the binding scenario named by the
// file's own number.
func TestEBSScenarioFile(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	built := givenRun(t, nil)
	if len(built.values) != 9 || strings.Contains(built.info, "scenarios read from") || strings.Contains(built.info, "Scenario file") {
		t.Fatalf("the close with no scenario file: %d scenarios\n%s", len(built.values), built.info)
	}
	var b int
	if _, err := fmt.Sscanf(built.binding, "binding scenario %d:", &b); err != nil {
		t.Fatalf("%q: %v", built.binding, err)
	}

	given := givenRun(t, func(dir string) { writeNine(t, dir, "nine", []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) })
	if given.bel != built.bel || given.lapc != built.lapc {
		t.Errorf("from the file: BEL %.17g lapse cost %.17g; built: %.17g and %.17g", given.bel, given.lapc, built.bel, built.lapc)
	}
	for k := range built.values {
		if len(given.values) != 9 || given.values[k] != built.values[k] {
			t.Fatalf("scenario values from the file %v, built %v", given.values, built.values)
		}
	}
	if want := fmt.Sprintf("binding scenario %d: scenario %d of nine.csv", b, b); given.binding != want {
		t.Errorf("%q, want %q (built: %q)", given.binding, want, built.binding)
	}
	if !strings.Contains(given.info, "9 scenarios read from nine.csv.") || strings.Contains(given.info, "is not used") || strings.Contains(given.info, "carried") {
		t.Errorf("the close's information:\n%s", given.info)
	}
	if !strings.Contains(given.info, yamlx.UnvettedNote) {
		t.Errorf("the unvetted note is gone:\n%s", given.info)
	}

	three := givenRun(t, func(dir string) { writeNine(t, dir, "three", []int{1, 2, 3}) })
	if len(three.values) != 3 || !strings.Contains(three.info, "3 scenarios read from three.csv.") {
		t.Fatalf("three scenarios: %v\n%s", three.values, three.info)
	}
	want := max(built.values[0], built.values[1], built.values[2])
	if three.bel != want {
		t.Errorf("three scenarios: BEL %.17g, want the greatest of the built first three %.17g", three.bel, want)
	}
	for k := range three.values {
		if three.values[k] != built.values[k] {
			t.Errorf("scenario %d: %.17g from the file of three, %.17g built", k+1, three.values[k], built.values[k])
		}
	}

	order := []int{9, 8, 7, 6, 5, 4, 3, 2, 1}
	turned := givenRun(t, func(dir string) { writeNine(t, dir, "turned", order) })
	if turned.bel != built.bel || turned.lapc != built.lapc {
		t.Errorf("in another order: BEL %.17g lapse cost %.17g; built: %.17g and %.17g", turned.bel, turned.lapc, built.bel, built.lapc)
	}
	for i, k := range order {
		if turned.values[i] != built.values[k-1] {
			t.Errorf("the file's scenario %d is built scenario %d: %.17g, built %.17g", i+1, k, turned.values[i], built.values[k-1])
		}
	}
	if want := fmt.Sprintf("binding scenario %d: scenario %d of turned.csv", 10-b, 10-b); turned.binding != want {
		t.Errorf("%q, want %q", turned.binding, want)
	}
	t.Logf("BEL %.17g lapse cost %.17g, %s; from the file %s; turned %s", built.bel, built.lapc, built.binding, given.binding, turned.binding)
}

// A named scenario file that is not there stops the close with one message
// naming it; one that is there and does not read stops the run the same
// way. Nothing is valued on the built scenarios in its place.
func TestEBSScenarioFileMissing(t *testing.T) {
	model, setup, dir := ebsFixture(t)
	market := filepath.Join(dir, "reporting/market.yaml")
	curves := readText(t, market)
	write(t, market, curves+"shock_sets:\n  bma_sba: {file: scenarios/gone.yaml}\n")
	_, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err == nil || !strings.Contains(err.Error(), "gone.yaml cannot be found") {
		t.Fatalf("a missing scenario file: %v", err)
	}

	// The description is there; its data file is not.
	model, setup, dir = ebsFixture(t)
	market = filepath.Join(dir, "reporting/market.yaml")
	write(t, market, curves+"shock_sets:\n  bma_sba: {file: scenarios/nine.yaml}\n")
	write(t, filepath.Join(dir, "reporting/scenarios/nine.yaml"), "file: {path: nine.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n")
	if _, err = open(t, setup, model).New(model, "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), "nine.csv cannot be found") {
		t.Fatalf("a missing data file: %v", err)
	}

	// Both are there; the data is not a scenario table.
	write(t, filepath.Join(dir, "reporting/scenarios/nine.csv"), "scenario,time,1y\n1,0,not a rate\n")
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	if setup, err = LoadValuation(set, ""); err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "the scenario file nine.yaml cannot be read") {
		t.Fatalf("a scenario file that does not read: %v", err)
	}
}

// A later close with no curves entry of its own reads the earlier close's,
// scenario file included, and says so.
func TestEBSScenarioFileCarried(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	model, _, dir := ebsFixture(t)
	writeNine(t, dir, "nine", []int{1, 2, 3, 4, 5, 6, 7, 8, 9})
	folderOf := func() *Folder {
		set, err := projection.LoadSettings(model.Projection)
		if err != nil {
			t.Fatal(err)
		}
		setup, err := LoadValuation(set, "")
		if err != nil {
			t.Fatal(err)
		}
		return open(t, setup, model)
	}
	jan, err := folderOf().New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if run, err := jan.Run(context.Background()); err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	if info := readText(t, filepath.Join(jan.Dir, RequirementsFile)); !strings.Contains(info, "9 scenarios read from nine.csv.") || strings.Contains(info, "carried") {
		t.Fatalf("January's information:\n%s", info)
	}
	// The signed close holds the file: it verifies from its own snapshot.
	if err := jan.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	if verified, err := folderOf().Verify(context.Background(), "2026-01-31"); err != nil || len(verified.Differ) > 0 {
		t.Fatalf("verify %+v %v", verified, err)
	}
	// April names no curves file: January's entry is the latest.
	later := model
	later.Files = nil
	apr, err := folderOf().New(later, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err := apr.Run(context.Background())
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	info := readText(t, filepath.Join(apr.Dir, RequirementsFile))
	for _, want := range []string{"9 scenarios read from nine.csv.", "Curves carried from 31 Jan 2026", "Scenario file nine.csv carried from 31 Jan 2026."} {
		if !strings.Contains(info, want) {
			t.Errorf("April's information lacks %q:\n%s", want, info)
		}
	}
	table, err := rungraph.ReadScenarios(filepath.Join(apr.Dir, ResultsFolder), givenSBA)
	if err != nil || table == nil || len(table.Rows) != 9 {
		t.Fatalf("April's scenario table %+v %v", table, err)
	}
}
