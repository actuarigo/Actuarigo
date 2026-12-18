package runner

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A new business line's monthly detail is held for no more policies than
// its sales plan issues: a run whose batches could hold more is not refused
// when the plan's records fit the in-flight limit.
func TestNewBusinessDetailCountsPlanRecords(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	o := Options{Projection: nbProjection(t, td+"/nb_preneed.yaml"), Nonforfeiture: "none",
		Financials: "none", Lines: "preneed_nb", Detail: "all", Workers: 2, Batch: 1000, Out: t.TempDir()}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	var pl *preparedLine
	for _, l := range lines {
		if l.Name == "preneed_nb" {
			if pl, err = prepareLine(l, sh); err != nil {
				t.Fatal(err)
			}
		}
	}
	if pl == nil {
		t.Fatal("no preneed_nb line")
	}
	n := len(pl.newIssues)
	_, each := pl.engine.InFlightDetail(1, 1, projection.RunOptions{Detail: detailFilter("all")})
	held := 2 * o.Workers * o.Batch
	if n == 0 || each == 0 || n*4 > held {
		t.Fatalf("fixture: %d new issues, %d bytes a policy, %d held by the batches", n, each, held)
	}
	// Room for the plan's records at four times a fresh buffer's size (a
	// policy's features add to it), and far less than the batches could hold.
	defer projection.SetInFlightLimitForTest(int64(4*n) * each)()
	if err := pl.engine.CheckInFlight(o.Workers, o.Batch, projection.RunOptions{Detail: detailFilter("all")}); err == nil {
		t.Fatal("fixture must exceed the limit when the plan's records are not counted")
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}
