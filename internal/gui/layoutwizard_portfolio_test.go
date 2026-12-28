package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// The File formats preview of a file a portfolio holds counts its rows as
// the portfolio's Holdings files card does (ACT-184): a call date with no
// price is rejected in both, the call schedule and tables the portfolio
// reads counted, through the format as edited, not only as saved. A file no
// portfolio holds keeps its reader's count, and no draft is left behind.
func TestPreviewCountsAsPortfolio(t *testing.T) {
	coverage := func(t *testing.T) (*Server, string) {
		t.Helper()
		root := t.TempDir()
		dir := filepath.Join(root, "testdata", "examples_legacy", "assets_coverage")
		if err := os.CopyFS(dir, os.DirFS("../../testdata/examples_legacy/assets_coverage")); err != nil {
			t.Fatal(err)
		}
		s, err := New("", Options{})
		if err != nil {
			t.Fatal(err)
		}
		s.prefs.RunFile = filepath.Join(dir, "run.yaml")
		return s, dir
	}
	card := func(t *testing.T, s *Server, dir, file string) (accepted, rejected int) {
		t.Helper()
		ps, _, err := modelAssets(s.files(), s.modelPath())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range summarizePortfolio(s.files(), dir, ps[0], s.holdingsDate()).Files {
			if f.File == file {
				return f.Accepted, f.Rejected
			}
		}
		t.Fatalf("no card for %s", file)
		return 0, 0
	}
	preview := func(t *testing.T, s *Server, format, sample string, edit func(string) string) *previewResp {
		t.Helper()
		raw, err := os.ReadFile(format)
		if err != nil {
			t.Fatal(err)
		}
		if edit != nil {
			raw = []byte(edit(string(raw)))
		}
		p := s.previewAssetsAt(wizardCatalogOf(assets.RecordBondHoldings), raw, &previewReq{Path: sample}, nil, format)
		if len(p.Errors) > 0 {
			t.Fatalf("preview: %v", p.Errors)
		}
		return p
	}
	noPrice := func(t *testing.T, file string) {
		t.Helper()
		raw, _ := os.ReadFile(file)
		os.WriteFile(file, []byte(strings.Replace(string(raw), "2030-01-31,1.00", "2030-01-31,", 1)), 0o644)
	}
	drafts := func() int {
		fs, _ := filepath.Glob(filepath.Join(os.TempDir(), ".actuarigo-format-*"))
		return len(fs)
	}

	s, dir := coverage(t)
	file, format := filepath.Join(dir, "assets", "bonds.csv"), filepath.Join(dir, "formats", "assets", "coverage_bonds.yaml")
	if p := preview(t, s, format, file, nil); p.Accepted != 4 || p.Rejected != 0 {
		t.Fatalf("the shipped file: %d accepted, %d rejected", p.Accepted, p.Rejected)
	}
	noPrice(t, file)
	before := drafts()
	p := preview(t, s, format, file, nil)
	if a, r := card(t, s, dir, file); a != 3 || r != 1 || p.Accepted != a || p.Rejected != r || p.Accepted+p.Rejected != p.Read {
		t.Errorf("preview %d accepted, %d rejected of %d; card %d, %d", p.Accepted, p.Rejected, p.Read, a, r)
	}
	if len(p.Rejects) != 1 || p.Rejects[0].Line != 5 || !strings.Contains(p.Rejects[0].Words, "B_CALLABLE") {
		t.Errorf("rejects %+v", p.Rejects)
	}
	if len(p.Rows) != 3 || p.Totals["par"] != 2400000 {
		t.Errorf("%d rows, par %v: the rejected bond is still in", len(p.Rows), p.Totals["par"])
	}
	// As edited, not as saved: the call dates no longer read.
	if p := preview(t, s, format, file, func(x string) string {
		return strings.Replace(x, "  call_date: {column: call_date}\n", "", 1)
	}); p.Accepted != 4 {
		t.Errorf("no call dates: %d accepted, %+v", p.Accepted, p.Rejects)
	}
	// A table the format reads, by a path relative to it.
	os.WriteFile(filepath.Join(dir, "assets", "rates.csv"), []byte("rating,value\nAA,0.001\nA,0.002\nBBB,0.003\n"), 0o644)
	if p := preview(t, s, format, file, func(x string) string {
		return x + "  default_rate: {from_table: ../../assets/rates.csv}\n"
	}); p.Accepted != 3 || p.Rejected != 1 {
		t.Errorf("with a table: %d accepted, %d rejected", p.Accepted, p.Rejected)
	}
	// A copy of the file no portfolio holds: the reader's own count.
	raw, _ := os.ReadFile(file)
	loose := filepath.Join(dir, "assets", "loose.csv")
	os.WriteFile(loose, raw, 0o644)
	if p := preview(t, s, format, loose, nil); p.Accepted != 4 {
		t.Errorf("a file no portfolio holds: %d accepted", p.Accepted)
	}
	if n := drafts(); n > before {
		t.Errorf("%d drafts left behind", n-before)
	}
}
