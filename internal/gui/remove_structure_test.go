package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// removeFrom removes through POST /api/remove: the dry run's plan, then,
// unless it is refused, the removal.
func removeFrom(t *testing.T, s *Server, kind, name string) removePlan {
	t.Helper()
	post := func(dry bool) (removePlan, error) {
		body, _ := json.Marshal(removeReq{Kind: kind, Name: name, Dry: dry})
		v, err := s.remove(httptest.NewRequest("POST", "/api/remove", strings.NewReader(string(body))))
		if err != nil {
			return removePlan{}, err
		}
		return *v.(*removePlan), nil
	}
	plan, err := post(true)
	if err != nil {
		t.Fatalf("remove %s: %v", name, err)
	}
	if _, err := post(false); (err == nil) != (len(plan.Refused) == 0) {
		t.Fatalf("remove %s: the plan refuses %q, the removal says %v", name, plan.Refused, err)
	}
	return plan
}

func settingsLoad(t *testing.T, dir, when string) {
	t.Helper()
	if _, err := projection.LoadSettings(filepath.Join(dir, "projection.yaml")); err != nil {
		t.Errorf("%s: the model does not load: %v", when, err)
	}
}

// A product or a portfolio the structure names is taken out of it with its
// removal, and the plan says where from: left there, the model no longer
// loaded, and nothing had said so.
func TestRemoveTakesOutOfStructure(t *testing.T) {
	structure := map[string]string{
		"entities": "entities:\n  - {name: A}\n",
		"segments": "# segments\nsegments:\n  - {name: both, entity: A, portfolios: [pa, pb]} # two\n",
		"blocks":   "# blocks\nblocks:\n  - {name: x, entity: A, fungibility: pooled, segment: both, lines: [fda, spia]} # x's note\n  - {name: y, entity: A, fungibility: pooled, lines: [term]}\n",
	}
	t.Run("product", func(t *testing.T) {
		s, dir := mappingServer(t, structure)
		settingsLoad(t, dir, "before")
		if plan := removeFrom(t, s, "line", "fda"); !slices.Equal(plan.Blocks, []string{"x"}) {
			t.Errorf("the plan's blocks: %v", plan.Blocks)
		}
		settingsLoad(t, dir, "after")
		mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"# blocks\n", "spia]} # x's note", "lines: [term]"}, []string{"fda"})
		// The last product of a block: the block stays, with none.
		removeFrom(t, s, "line", "term")
		settingsLoad(t, dir, "after a block's last product")
		mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"name: y"}, []string{"term"})
	})
	t.Run("new sales in a block of their own", func(t *testing.T) {
		own := map[string]string{"entities": structure["entities"], "segments": structure["segments"],
			"blocks": "blocks:\n  - {name: x, entity: A, fungibility: pooled, lines: [fda]}\n  - {name: z, entity: A, fungibility: pooled, lines: [fda_ns]}\n"}
		s, dir := mappingServer(t, own)
		settingsLoad(t, dir, "before")
		if plan := removeFrom(t, s, "line", "fda"); !slices.Equal(plan.Blocks, []string{"x", "z"}) {
			t.Errorf("the plan's blocks: %v", plan.Blocks)
		}
		settingsLoad(t, dir, "after")
	})
	t.Run("portfolio", func(t *testing.T) {
		s, dir := mappingServer(t, structure)
		if plan := removeFrom(t, s, "portfolio", "pa"); !slices.Equal(plan.Segments, []string{"both"}) || len(plan.SegmentsGone) != 0 {
			t.Errorf("the plan's segments: %v, gone %v", plan.Segments, plan.SegmentsGone)
		}
		settingsLoad(t, dir, "after one of two")
		mustHave(t, "segments.yaml", fileText(t, dir, "segments.yaml"), []string{"# segments\n", "pb]", "# two"}, []string{"pa"})
		// The segment's last: it goes, and its block has none.
		if plan := removeFrom(t, s, "portfolio", "pb"); !slices.Equal(plan.SegmentsGone, []string{"both"}) || len(plan.Segments) != 0 {
			t.Errorf("the plan's segments: %v, gone %v", plan.Segments, plan.SegmentsGone)
		}
		settingsLoad(t, dir, "after the last")
		mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"fda, spia]", "# x's note"}, []string{"both"})
	})
	t.Run("not in the structure", func(t *testing.T) {
		s, dir := mappingServer(t, map[string]string{"entities": structure["entities"], "blocks": "blocks:\n  - {name: x, entity: A, fungibility: pooled, lines: [fda]}\n"})
		blocks := fileText(t, dir, "blocks.yaml")
		if plan := removeFrom(t, s, "line", "spia"); len(plan.Blocks) != 0 {
			t.Errorf("the plan's blocks: %v", plan.Blocks)
		}
		if got := fileText(t, dir, "blocks.yaml"); got != blocks {
			t.Errorf("blocks.yaml was written:\n%s", got)
		}
		settingsLoad(t, dir, "after")
	})
}

// Where taking the name out would leave something wrong the removal is
// refused, says why, and writes nothing: a strategy a block uses, a
// portfolio alone in the segment a product credits off, a portfolio or a
// product a deal names.
func TestRemoveRefusedByStructure(t *testing.T) {
	treaty := func(body string) func(string) {
		return func(dir string) {
			p := filepath.Join(dir, "projection.yaml")
			raw, _ := os.ReadFile(p)
			text := strings.Replace(string(raw), "assumptions: s.yaml}", "assumptions: s.yaml, reinsurance: deal.yaml}", 1)
			if text == string(raw) {
				t.Fatal("the fixture's products moved")
			}
			os.WriteFile(p, []byte(text), 0o644)
			os.WriteFile(filepath.Join(dir, "deal.yaml"), []byte("format_version: 2\ndeal: d\n"+body+"treaties:\n  - {name: t, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n"), 0o644)
		}
	}
	// The deal's names in a file it extends.
	under := func(body string) func(string) {
		return func(dir string) {
			treaty(body)(dir)
			p := filepath.Join(dir, "deal.yaml")
			if err := os.Rename(p, filepath.Join(dir, "base_deal.yaml")); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(p, []byte("extends: base_deal.yaml\n"), 0o644)
		}
	}
	// The EBS fixture, its products loading (their tables are the
	// repository's), without its deal.
	ebs := func(func(string)) (*Server, string) {
		tables, err := filepath.Abs("../../tables")
		if err != nil {
			t.Fatal(err)
		}
		s, dir := blockModel(t, nil, func(dir string) {
			files, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
			for _, p := range files {
				raw, _ := os.ReadFile(p)
				text := strings.ReplaceAll(string(raw), "../../../tables", filepath.ToSlash(tables))
				os.WriteFile(p, []byte(strings.ReplaceAll(text, "    reinsurance: deal_7.yaml\n", "")), 0o644)
			}
		})
		// Its statements: the product credits off the portfolio in them.
		os.WriteFile(filepath.Join(dir, "run.yaml"), []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: out\n"), 0o644)
		return s, dir
	}
	small := func(edit func(string)) (*Server, string) {
		s, dir := mappingServer(t, nil)
		edit(dir)
		return s, dir
	}
	for name, c := range map[string]struct {
		model      func(func(string)) (*Server, string)
		edit       func(string)
		kind, item string
		says       string
	}{
		"a block's strategy":        {ebs, nil, "strategy", "synthetic_strategy", "used by block deal_7: choose another strategy there first"},
		"a segment credited off":    {ebs, nil, "portfolio", "fw_7", "segment fw_7 holds only fw_7, and fda credits off its earned rate: put another portfolio in block deal_7 on Structure › Mapping first"},
		"a deal's assets":           {small, treaty("assets: {kind: trust, portfolio: pa}\n"), "portfolio", "pa", "used by deal deal.yaml: change that deal first"},
		"a deal that does not load": {small, treaty("assets: {kind: nothing, portfolio: pa}\n"), "portfolio", "pa", "used by deal deal.yaml: change that deal first"},
		"a base deal's assets":      {small, under("assets: {kind: trust, portfolio: pa}\n"), "portfolio", "pa", "used by deal deal.yaml: change that deal first"},
		"a base deal assumed":       {small, under("intercompany: {assumed_by: [term]}\n"), "line", "term", "used by deal deal.yaml: change that deal first"},
		"a base deal not loading":   {small, under("intercompany: {assumed_by: [term], wrong: 1}\n"), "line", "term", "used by deal deal.yaml: change that deal first"},
		"a product assuming deals":  {small, treaty("intercompany: {assumed_by: [term]}\n"), "line", "term", "used by deal deal.yaml: change that deal first"},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := c.model(c.edit)
			before := folderTexts(t, dir)
			plan := removeFrom(t, s, c.kind, c.item)
			if !slices.Contains(plan.Refused, c.says) {
				t.Errorf("refused: %q, want %q", plan.Refused, c.says)
			}
			for p, text := range folderTexts(t, dir) {
				if before[p] != text {
					t.Errorf("the refused removal wrote %s", filepath.Base(p))
				}
			}
		})
	}
}

// folderTexts are the texts of the files under dir, by path.
func folderTexts(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		out[p] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
