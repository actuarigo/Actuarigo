package projection

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ST1a: a linked new-sales line no block lists is in its product's block; a
// block that lists it keeps it; one whose product is in no declared block
// is a loose line.

// newSalesModel is structureModel with linked new-sales lines of deal7_wl
// and other.
func newSalesModel(t *testing.T, block string, files map[string]string) (Settings, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "structure"), 0o755); err != nil {
		t.Fatal(err)
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, "structure", n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linked := "  - {name: deal7_wl_nb, new_sales_of: deal7_wl, new_business: p.yaml}\n  - {name: other_nb, new_sales_of: other, new_business: p.yaml}\n"
	body := strings.Replace(structureBase, "asset_portfolios:\n", linked+"asset_portfolios:\n", 1) + block
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSettings(p)
}

func TestNewSalesFollowTheirProduct(t *testing.T) {
	s, err := newSalesModel(t, fullStructure, fullFiles)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if b := st.BlockOf("deal7_wl_nb"); b == nil || b.Name != "deal7" || b.LinesFrom != LinesSetHere ||
		!slices.Equal(b.Lines, []string{"deal7_wl", "deal7_term", "deal7_wl_nb"}) {
		t.Errorf("deal7_wl_nb's block %+v", b)
	}
	// other is in no declared block: its new sales are loose too.
	if b := st.BlockOf("other_nb"); b == nil || b.Name != DefaultBlock || !slices.Equal(b.Lines, []string{"other", "other_nb"}) {
		t.Errorf("other_nb's block %+v", b)
	}

	// A block that lists the new sales keeps them.
	files := withFile(fullFiles, "blocks.yaml", "format_version: 1\nblocks:\n"+
		"  - {name: deal7, entity: re_bm, fungibility: standalone, segment: trust_tr07, lines: [deal7_wl, deal7_term]}\n"+
		"  - {name: sales, entity: re_bm, fungibility: pooled, lines: [deal7_wl_nb]}\n")
	if s, err = newSalesModel(t, fullStructure, files); err != nil {
		t.Fatal(err)
	}
	if b := s.Structure.BlockOf("deal7_wl_nb"); b == nil || b.Name != "sales" {
		t.Errorf("deal7_wl_nb's block %+v", b)
	}
	if b := s.Structure.BlockOf("deal7_wl"); !slices.Equal(b.Lines, []string{"deal7_wl", "deal7_term"}) {
		t.Errorf("deal7's lines %v", b.Lines)
	}

	// Two entities: new sales of a mapped product follow it; those of an
	// unmapped one are in no entity with it.
	files = map[string]string{
		"entities.yaml": "format_version: 1\nentities:\n  - {name: a}\n  - {name: b}\n",
		"blocks.yaml":   "format_version: 1\nblocks:\n  - {name: ba, entity: a, fungibility: pooled, lines: [deal7_wl, deal7_term]}\n",
	}
	if s, err = newSalesModel(t, "structure: {entities: structure/entities.yaml, blocks: structure/blocks.yaml}\n", files); err != nil {
		t.Fatal(err)
	}
	if b := s.Structure.BlockOf("deal7_wl_nb"); b == nil || b.Name != "ba" {
		t.Errorf("deal7_wl_nb's block %+v", b)
	}
	if b := s.Structure.BlockOf("other_nb"); b == nil || b.Name != UnassignedBlock || !slices.Equal(b.Lines, []string{"other", "other_nb"}) {
		t.Errorf("other_nb's block %+v", b)
	}
}
