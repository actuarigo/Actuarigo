package aoc

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestAuditIFRS17PriorMaturedAssetsBlockExpectedMovement(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(scratch, "tables")); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(repo, "examples", "starter", "model")
	model := filepath.Join(scratch, "examples", "starter", "model")
	if err := os.CopyFS(model, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(model, "config")
	read := func(path string) string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(cfg, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cfg, path), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw := read("projection.yaml")
	put("projection.yaml", strings.Replace(raw, "valuations:", "valuations:\n  - {name: bermuda_ifrs17, file: bermuda/ifrs17.yaml}", 1))
	put("bermuda/ifrs17.yaml", `format_version: 1
basis: ifrs17
entities: [bermuda]
first_valuation_date: 2025-12-31
horizon_years: 45
closes: ifrs17_closes
settings:
  current_curve: rf
at_close:
  2025-12-31: {market: market.yaml}
  2026-03-31: {market: market_2026-03-31.yaml}
`)
	put("bermuda/market_2026-03-31.yaml", strings.Replace(read("bermuda/market.yaml"), "valuation_date: 2025-12-31", "valuation_date: 2026-03-31", 1))
	p := period.Model{Projection: filepath.Join(cfg, "projection.yaml"), Financials: "none", Nonforfeiture: "none"}
	proj, err := projection.LoadSettings(p.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(proj, "bermuda_ifrs17")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, p.Projection, period.Options{Version: "audit", Workers: 2, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	dec, err := f.New(p, "2025-12-31", "")
	if err != nil {
		t.Fatal(err)
	}
	decRun, err := dec.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := decRun.Failure(dec.Date); err != nil {
		t.Fatal(err)
	}
	if err := dec.Sign("Audit"); err != nil {
		t.Fatal(err)
	}
	// The signed December close's files, which March must not change.
	tree := func(dir string) map[string][]byte {
		t.Helper()
		out := map[string][]byte{}
		err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			body, err := os.ReadFile(path)
			out[path] = body
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	signed := tree(dec.Dir)

	// The 17 holdings valid in December and matured by March are removed
	// from the March inputs only. No asset cash flow is part of this
	// IFRS 17 measurement; the signed December holdings must not prevent
	// the analysis from valuing the liabilities after the assets mature.
	removed := 0
	for _, path := range []string{"holdings_bermuda_myga", "mortgages_bermuda_myga", "mortgages_bermuda_fia", "mortgages_bermuda_spia"} {
		path = "assets/" + path + ".csv"
		rows, err := csv.NewReader(strings.NewReader(read(path))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		maturity := slices.Index(rows[0], "maturity_date")
		if maturity == -1 {
			t.Fatalf("%s lacks a maturity date column", path)
		}
		var buf bytes.Buffer
		writer := csv.NewWriter(&buf)
		for i, row := range rows {
			if i > 0 && row[maturity] != "" && row[maturity] <= "2026-03-31" {
				removed++
				continue
			}
			if err := writer.Write(row); err != nil {
				t.Fatal(err)
			}
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			t.Fatal(err)
		}
		put(path, buf.String())
	}
	if removed != 17 {
		t.Fatalf("removed %d matured holdings, want 17 for this fixture", removed)
	}
	// The same in-force file, its crediting terms moved on the three
	// months to March: each FIA record's term_months_elapsed is checked
	// against its months since issue at the close date (annual terms).
	fia := "inforce/bermuda_fia.csv"
	rows, err := csv.NewReader(strings.NewReader(read(fia))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	elapsed := slices.Index(rows[0], "term_months_elapsed")
	if elapsed == -1 {
		t.Fatalf("%s lacks term_months_elapsed", fia)
	}
	for _, row := range rows[1:] {
		if row[elapsed] == "" {
			continue
		}
		e, err := strconv.Atoi(row[elapsed])
		if err != nil {
			t.Fatal(err)
		}
		row[elapsed] = strconv.Itoa((e + 3) % 12)
	}
	var fiaBuf bytes.Buffer
	fiaWriter := csv.NewWriter(&fiaBuf)
	if err := fiaWriter.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	put(fia, fiaBuf.String())
	march, err := f.New(p, "2026-03-31", "2025-12-31")
	if err != nil {
		t.Fatalf("create March with current valid files: %v", err)
	}
	// The same in-force file is allowed. This test concerns whether the
	// close can run, independently of the changed estimates it measures.
	got, err := march.Run(context.Background())
	if err != nil {
		t.Fatalf("run March after removing its matured holdings: %v", err)
	}
	if err := got.Failure(march.Date); err != nil {
		t.Fatal(err)
	}
	if err := march.Sign("Audit"); err != nil {
		t.Fatal(err)
	}
	after := tree(dec.Dir)
	if len(after) != len(signed) {
		t.Errorf("the signed December close holds %d files, %d before March", len(after), len(signed))
	}
	for path, body := range signed {
		if !bytes.Equal(after[path], body) {
			t.Errorf("March changed the signed December close's %s", path)
		}
	}
}
