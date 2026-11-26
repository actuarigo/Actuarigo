package parquetcache_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/parquetcache"
	"github.com/actuarigo/actuarigo/projection"
)

// Exercise actual shipped layout catalogues without coupling the cache package
// to the engine. These are the adapter calls future loader wiring will use.
func TestShippedRecordAdapters(t *testing.T) {
	inforce, err := projection.LoadInforceLayout("../../testdata/examples_legacy/alm/inforce_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	flows, err := assets.LoadLayout("../../assets/layouts/legacy_external_cashflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The legacy loader removes the absent date column for a month-based
	// file. Pass that effective layout to the transformer, as it will.
	flows = flows.Without("date")
	holdings, err := assets.LoadLayout("../../testdata/assets_scheduled/formats/bonds.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, source string
		layout       *layout.Layout
	}{
		{"inforce", "../../testdata/examples_legacy/alm/inforce.csv", inforce.Layout},
		{"fixed_asset_cashflows", "../../testdata/assets/external_cashflows.csv", flows},
		{"holdings", "../../testdata/assets_scheduled/bonds.csv", holdings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parquetcache.FromLayout(tc.source, tc.layout, nil)
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(t.TempDir(), ".actuarigo-cache", "parquet")
			first, err := parquetcache.Build(context.Background(), root, req)
			if err != nil {
				t.Fatal(err)
			}
			if first.Rows == 0 {
				t.Fatal("no converted records")
			}
			second, err := parquetcache.Build(context.Background(), root, req)
			if err != nil || !second.Cached || second.Key != first.Key {
				t.Fatalf("cache reuse: %+v %v", second, err)
			}
			// Source files still exist and retain their original format.
			if b, err := os.ReadFile(tc.source); err != nil || len(b) < 4 || string(b[:4]) == "PAR1" {
				t.Fatal("source was replaced")
			}
		})
	}
}

func TestShippedScenarioAdapter(t *testing.T) {
	req, err := parquetcache.FromCSV("../../testdata/interest_scenarios.csv", layout.CSVSpec{Header: true}, []parquetcache.CSVColumn{
		{Name: "scenario", Kind: layout.Integer}, {Name: "month", Column: "time", Kind: layout.Integer},
		{Name: "3m", Kind: layout.Number}, {Name: "5y", Kind: layout.Number}, {Name: "10y", Kind: layout.Number},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := parquetcache.Build(context.Background(), t.TempDir(), req)
	if err != nil || r.Rows == 0 {
		t.Fatalf("scenario conversion: %+v %v", r, err)
	}
}
