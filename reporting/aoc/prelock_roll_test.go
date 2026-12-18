package aoc

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestExpectedRollsEverySegmentHoldingsFile(t *testing.T) {
	f, model, dir := productOracleInputs(t)
	extra := []struct{ stem, typ, row string }{
		{"mortgage", "cml", "loan,fixed,100,100,100,0.05,12,2025-01-31,2030-01-31,120,0,CM1,industrial,,,approval"},
		{"clo", "clo", "clo1,fixed,100,100,100,0.05,4,,,2027-01-31,2029-01-31,2030-01-31,A,2027-01-31,,approval"},
		{"abs", "abs", "abs1,fixed,100,100,100,0.05,12,,,2027-01-31,2029-01-31,2030-01-31,A,,equipment,approval"},
	}
	for _, v := range extra {
		head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,index,spread,window_start_date,window_end_date,legal_final_date,rating,reinvestment_end_date,collateral,sba_category"
		if v.typ == "cml" {
			head = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,payment_frequency,origination_date,maturity_date,amortization_months,io_months,rating,property_type,ltv,dscr,sba_category"
		}
		record := "structured_holdings"
		if v.typ == "cml" {
			record = "mortgage_holdings"
		}
		var layout strings.Builder
		fmt.Fprintf(&layout, "name: %s\nrecord: %s\nfile: {type: delimited, header: true}\nfields:\n", v.stem, record)
		for _, column := range strings.Split(head, ",") {
			fmt.Fprintf(&layout, "  %s: {column: %s}\n", column, column)
		}
		if v.typ != "cml" {
			fmt.Fprintf(&layout, "  structure: {value: %s}\n", v.typ)
		}
		write(t, filepath.Join(dir, "assets", v.stem+".yaml"), layout.String())
		write(t, filepath.Join(dir, "assets", v.stem+".csv"), head+"\n"+v.row+"\n")
	}
	proj := strings.Replace(ebsRead(t, model.Projection), "assumptions: assets/class_assumptions.yaml}]}", "assumptions: assets/class_assumptions.yaml}, "+
		"{name: mortgage, type: cml, file: assets/mortgage.csv, layout: assets/mortgage.yaml}, "+
		"{name: clo, type: clo, file: assets/clo.csv, layout: assets/clo.yaml}, "+
		"{name: abs, type: abs, file: assets/abs.csv, layout: assets/abs.yaml}]}", 1)
	write(t, model.Projection, proj)
	p := runExpectedSegmentClose(t, f, model, dir)
	got := expectedHoldings(t, f, p)
	for file, id := range map[string]string{"holdings.csv": "retained", "mortgage.csv": "loan", "clo.csv": "clo1", "abs.csv": "abs1"} {
		if !strings.Contains(got[file], "default_survival") || !strings.Contains(got[file], "\n"+id+",") {
			t.Errorf("expected %s in %s, got %s", id, file, got[file])
		}
	}
}

func runExpectedSegmentClose(t *testing.T, f *period.Folder, model period.Model, dir string, edit ...func()) *period.Period {
	t.Helper()
	ctx := context.Background()
	prior, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := prior.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Open) > 0 || len(first.Failed) > 0 {
		t.Fatalf("opening: %v, requirements %v, failures %v", err, first.Open, first.Failed)
	}
	if err := prior.Sign("holdings roll regression"); err != nil {
		t.Fatal(err)
	}
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "2026-01-31", "2026-04-30", 1))
	writeOracleMarket(t, dir, "2026-04-30", .03)
	for _, change := range edit {
		change()
	}
	hp := filepath.Join(dir, "assets/holdings.csv")
	var rows []string
	for _, row := range strings.Split(ebsRead(t, hp), "\n") {
		if !strings.HasPrefix(row, "maturing,") {
			rows = append(rows, row)
		}
	}
	write(t, hp, strings.Join(rows, "\n"))
	close, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	result, err := close.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Open) > 0 || len(result.Failed) > 0 {
		t.Fatalf("closing: %v, requirements %v, failures %v", err, result.Open, result.Failed)
	}
	return close
}

func expectedHoldings(t *testing.T, f *period.Folder, p *period.Period) map[string]string {
	t.Helper()
	return rungHoldings(t, f, p, Expected)
}

func rungHoldings(t *testing.T, f *period.Folder, p *period.Period, row string) map[string]string {
	t.Helper()
	graph, err := p.ReadDisplayGraph(period.ReadbackOptions{})
	if err != nil || graph == nil || len(graph.Ladders) != 1 {
		t.Fatalf("ladder: %v %v", graph, err)
	}
	st, err := store.Open(f.StoreDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rung := range graph.Ladders[0].Rungs {
		if rung.Row != row {
			continue
		}
		got := map[string]string{}
		for _, in := range rung.Inputs {
			if filepath.Ext(in.File) != ".csv" || filepath.Base(filepath.Dir(in.File)) != "assets" {
				continue
			}
			b, err := blobBytes(st, in.Hash)
			if err != nil {
				t.Fatal(err)
			}
			got[filepath.Base(in.File)] = string(b)
		}
		return got
	}
	t.Fatalf("missing rung %s", row)
	return nil
}
