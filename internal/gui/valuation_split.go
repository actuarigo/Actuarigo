package gui

// Whether a block of the valuation holds records of more than one reserve
// method (UP2d §2, P9): the rows of the split of a block's starting assets
// between them are drawn only then (valuationHome.DrawnIf). The server
// decides: from the current close's own counts where its run wrote them
// (requirements.yaml, records:, as Covered business reads them), else from
// the model, each block's in-force records read through the basis's rule
// table (compile.BlockChapters). Only the blocks of the entities the
// valuation covers count.

import (
	"path/filepath"
	"slices"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// condMixedBlocks names the condition: a block holds records of more than
// one reserve method.
const condMixedBlocks = "mixed_blocks"

// mixedBlocks reports whether a block of an entity the valuation covers
// holds records of more than one reserve method.
func mixedBlocks(s *Server, vc *valuationCtx) bool {
	st := vc.set.Structure
	if st == nil || vc.plan == nil || vc.plan.Methods == nil {
		return false
	}
	members, _ := s.valuationEntities(vc)
	covered := map[string]bool{}
	for _, m := range members {
		covered[m.Name] = m.Covered
	}
	byBlock, counted := s.closeMethods(vc)
	if !counted {
		model, err := compile.PreviewModel(runner.Options{Projection: s.modelPath(), Reserves: "none", Nonforfeiture: "none", Financials: "none"}, vc.date, vc.setup.HorizonYears)
		if err != nil {
			return false
		}
		if byBlock, err = compile.BlockChapters(vc.setup, vc.plan, model); err != nil {
			return false
		}
	}
	for _, b := range st.Blocks {
		if covered[b.Entity] && len(byBlock[b.Name]) > 1 {
			return true
		}
	}
	return false
}

// closeMethods are the reserve methods each block's records are valued
// under at the current close, as its last run counted them, and whether
// the close has counts at all.
func (s *Server) closeMethods(vc *valuationCtx) (map[string][]string, bool) {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return nil, false
	}
	i := slices.IndexFunc(idx.Periods, func(e period.Entry) bool { return e.Date == vc.date })
	if i < 0 {
		return nil, false
	}
	raw, err := s.files().Read(filepath.Join(idx.Periods[i].Dir, period.RequirementsFile))
	if err != nil {
		return nil, false
	}
	var file struct {
		Records []compile.RecordCount `yaml:"records"`
	}
	if yaml.Unmarshal(raw, &file) != nil || len(file.Records) == 0 {
		return nil, false
	}
	out := map[string][]string{}
	for _, r := range file.Records {
		if r.Valued > 0 && !slices.Contains(out[r.Block], r.Method) {
			out[r.Block] = append(out[r.Block], r.Method)
		}
	}
	return out, true
}
