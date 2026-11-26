package gui

import (
	"maps"
	"slices"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

const (
	vm20IndexFundsKey = "us_stat.vm20.index_funds"
	vm20IndexBlank    = "Products crediting on this index are not valued under VM-20"
	vm20IndexHint     = "With no column selected, products crediting on this index are not valued under VM-20."
)

// valuationIndexRows expands the placement template to one choice per
// named index used by the products covered by this valuation.
func valuationIndexRows(s *Server, vc *valuationCtx, h valuationHome) []valuationHome {
	indices := s.valuationIndexNames(vc, projection.ProductTakesStrategies)
	if len(indices) == 0 {
		return nil
	}
	h.Options = valuationFundOptions(vc)
	rows := make([]valuationHome, 0, len(indices))
	for _, index := range indices {
		row := h
		row.Key += "." + index
		row.Label = index
		rows = append(rows, row)
	}
	return rows
}

func (s *Server) valuationIndexNames(vc *valuationCtx, takesStrategies func(string) bool) []string {
	if vc.membersKnown && vc.members.Empty {
		return nil
	}
	scoped := map[string]bool{}
	if vc.membersKnown {
		st := vc.set.Structure
		if st == nil {
			return nil
		}
		for _, b := range st.Blocks {
			if slices.Contains(vc.members.Blocks, b.Name) {
				for _, line := range b.Lines {
					scoped[line] = true
				}
			}
		}
	}
	names := map[string]bool{}
	for _, l := range vc.set.Lines {
		if !takesStrategies(l.Product) || vc.membersKnown && !scoped[l.Name] {
			continue
		}
		b, err := s.parsed.runBasis(s.modelPath(), l.Assumptions)
		if err == nil {
			for _, name := range b.IndexNames(projection.ProductBlocks(l.Product)) {
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func valuationFundOptions(vc *valuationCtx) []choiceItem {
	options := []choiceItem{{Value: "", Label: "None"}}
	path, _, _ := vc.closeMarket()
	if path == "" {
		return options
	}
	snap, err := scenarios.LoadSnapshot(path)
	if err != nil {
		return options
	}
	exclusion, _ := snap.ShockSet("vm20_exclusion")
	if exclusion == nil || exclusion.GOESFile == "" {
		exclusion, _ = snap.ShockSet("vm20_stochastic")
	}
	if exclusion != nil && exclusion.GOESFile != "" {
		funds, _ := generate.GOESFundNames(exclusion.GOESFile)
		for _, fund := range funds {
			options = append(options, choiceItem{Value: fund, Label: fund})
		}
	}
	return options
}
