package projection

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// goldenProjections are the golden subset's projection files
// (internal/drift/golden_test.go runs them).
var goldenProjections = []string{"projection.yaml", "projection_par.yaml", "projection_alm.yaml", "projection_wl.yaml", "projection_av.yaml", "projection_iul_loans.yaml", "projection_rates.yaml", "projection_structured_settlement.yaml"}

// notInBasisBlocks reads the feature-table keys basisBlocks does not
// report (so CheckBasis never checks them against the product; their loader
// does, assumptions.go): whether a basis sets each. The scalar defaults to 1,
// so a scalar of 1 everywhere reads as not set.
var notInBasisBlocks = map[string]func(*assumptions.Basis) bool{
	blockGuaranteeLapse: func(b *assumptions.Basis) bool {
		u := guaranteedUL(b)
		return u != nil && u.HasZeroAVLapse
	},
	blockGuaranteeScalar: func(b *assumptions.Basis) bool {
		u := guaranteedUL(b)
		return u != nil && slices.ContainsFunc(u.LapseScalarWhileGuaranteed.Values(), func(x float64) bool { return x != 1 })
	},
}

// guaranteedUL is a basis' universal life block, UL's or IUL's, or nil.
func guaranteedUL(b *assumptions.Basis) *assumptions.UniversalLife {
	if b.IndexedUniversalLife != nil {
		return b.IndexedUniversalLife.UL
	}
	return b.UniversalLife
}

// Every block and key of the feature table is on in at least one basis of
// the golden subset: a new block without golden coverage fails here. (Here
// and not in internal/drift: basisBlocks is the engine's own reading of a
// basis, and unexported.)
func TestGoldenCoversFeatureTable(t *testing.T) {
	covered := map[string][]string{}
	for _, f := range goldenProjections {
		s, err := LoadSettings(filepath.Join("../testdata/golden/inputs", f))
		if err != nil {
			t.Fatal(err)
		}
		opts := assumptions.LoadOptions{InterestRates: s.InterestRates, IndexLevels: s.IndexLevels, ScenarioFromProjection: s.HasScenarios()}
		for _, l := range s.Lines {
			b, err := assumptions.LoadBasisWith(l.Assumptions, opts)
			if err != nil {
				t.Fatalf("%s line %s: %v", f, l.Name, err)
			}
			if err := CheckBasis(l.Product, b); err != nil {
				t.Fatalf("%s line %s: %v", f, l.Name, err)
			}
			for _, k := range basisBlocks(b) {
				covered[k] = append(covered[k], l.Name)
			}
			for k, set := range notInBasisBlocks {
				if set(b) {
					covered[k] = append(covered[k], l.Name)
				}
			}
		}
	}
	var missing []string
	for _, k := range FeatureBlocks() {
		if len(covered[k]) == 0 {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("feature-table blocks on in no golden basis (testdata/golden/inputs): %v; add a line or a key that sets each, then regenerate the goldens", missing)
	}
}
