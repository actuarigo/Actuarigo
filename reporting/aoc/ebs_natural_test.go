package aoc

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The original model points and 2–5% curves are the canonical acceptance
// portfolio. Positive-premium extreme profiles are not copied into this test.
func TestEBSNaturalPortfolioSignedAoC(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"mixed", "all_standard"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			f, model, dir := ebsChain(t, false)
			ebsThreeScenarios(t, dir)
			if method == "all_standard" {
				p := filepath.Join(dir, "reporting/setup.yaml")
				write(t, p, strings.Replace(ebsRead(t, p), "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: standard", 1))
			}
			ctx := context.Background()
			prior, e := f.New(model, "2026-01-31", "")
			if e != nil {
				t.Fatal(e)
			}
			first, e := prior.Run(ctx)
			if e != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
				t.Fatalf("natural January %+v %v", first, e)
			}
			if e := prior.Sign("natural portfolio acceptance"); e != nil {
				t.Fatal(e)
			}
			ebsChange(t, dir)
			current, e := f.New(model, "2026-04-30", "2026-01-31")
			if e != nil {
				t.Fatal(e)
			}
			run, e := current.Run(ctx)
			if e != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("natural April %+v %v", run, e)
			}
			graph, e := current.ReadDisplayGraph(period.ReadbackOptions{})
			if e != nil || graph == nil || len(graph.Ladders) != 1 {
				t.Fatalf("natural ladder %+v %v", graph, e)
			}
			for _, rung := range graph.Ladders[0].Rungs {
				for _, level := range rung.Levels {
					if level.Step == "bel" && level.Value != nil && *level.Value < 0 {
						// Negative BEL is retained. The approved allocation rule gives a known
						// zero RM share, rather than changing the premium or losing that block.
						prefix := ""
						if rung.Row != Opening && rung.Row != Closing {
							prefix = "aoc/ebs/" + rung.Row + "/"
						}
						if rung.Row != Opening {
							rm := ebsResult(t, run.Report, prefix+"ebs/rm/block="+level.Block)
							if rm.NotComputed != "" || len(rm.Scalars) != 1 || rm.Scalars[0].Value != 0 {
								t.Fatalf("negative BEL lost known zero RM at %s/%s: %+v", rung.Row, level.Block, rm)
							}
						}
					}
				}
			}
			if e := current.Sign("natural portfolio acceptance"); e != nil {
				t.Fatal(e)
			}
			// The SBA ladder's cold replay is TestEBSAnalysisOfChange/endpoints'.
			if method == "mixed" {
				return
			}
			v, e := f.Verify(ctx, "2026-04-30")
			if e != nil || len(v.Differ) > 0 {
				t.Fatalf("natural Verify %+v %v", v, e)
			}
		})
	}
}

// Real CompileLadder proof: the current block retains its financial identity
// while its segment is renamed. All intermediate models retain the old
// topology; Closing uses the actual new segment. No transfer is inferred.
func TestEBSSegmentRenameDefersTopologyThroughFullLadder(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"segment_rename", "model_holdings_destination"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			f, model, dir := productOracleInputs(t)
			ctx := context.Background()
			prior, e := f.New(model, "2026-01-31", "")
			if e != nil {
				t.Fatal(e)
			}
			first, e := prior.Run(ctx)
			if e != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
				t.Fatalf("opening %+v %v", first, e)
			}
			if e := prior.Sign("topology acceptance"); e != nil {
				t.Fatal(e)
			}
			write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "2026-01-31", "2026-04-30", 1))
			writeOracleMarket(t, dir, "2026-04-30", .03)
			holdings := filepath.Join(dir, "assets/holdings.csv")
			body := ebsRead(t, holdings)
			var rows []string
			for _, line := range strings.Split(body, "\n") {
				if !strings.HasPrefix(line, "maturing,") {
					rows = append(rows, line)
				}
			}
			write(t, holdings, strings.Join(rows, "\n"))
			if change == "segment_rename" {
				for _, name := range []string{"blocks.yaml", "segments.yaml"} {
					p := filepath.Join(dir, name)
					body := ebsRead(t, p)
					if name == "blocks.yaml" {
						body = strings.Replace(body, "segment: fw_7", "segment: renamed", 1)
					} else {
						body = strings.Replace(body, "name: fw_7", "name: renamed", 1)
					}
					write(t, p, body)
				}
			} else {
				old := filepath.Join(dir, "assets/holdings.csv")
				write(t, filepath.Join(dir, "assets/actual.csv"), ebsRead(t, old))
				write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "assets/holdings.csv", "assets/actual.csv", 1))
			}
			current, e := f.New(model, "2026-04-30", "2026-01-31")
			if e != nil {
				t.Fatal(e)
			}
			run, e := current.Run(ctx)
			if e != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("segment rename stopped ladder %+v %v", run, e)
			}
			graph, e := current.ReadDisplayGraph(period.ReadbackOptions{})
			if e != nil || graph == nil || len(graph.Ladders) != 1 {
				t.Fatalf("ladder %+v %v", graph, e)
			}
			deferred := false
			for _, r := range graph.Ladders[0].Rungs {
				if r.Row == ExperienceAsset {
					for _, note := range r.Notes {
						deferred = deferred || strings.Contains(note, "until closing")
					}
				}
			}
			if !deferred {
				t.Fatal("missing topology deferral evidence")
			}

			st, e := store.Open(f.StoreDir)
			if e != nil {
				t.Fatal(e)
			}
			for _, r := range graph.Ladders[0].Rungs {
				if change == "segment_rename" {
					for _, in := range r.Inputs {
						if strings.HasSuffix(in.File, "/segments.yaml") || in.File == "segments.yaml" {
							body, e := blobBytes(st, in.Hash)
							if e != nil {
								t.Fatal(e)
							}
							if strings.Contains(string(body), "name: renamed") != (r.Row == Closing) {
								t.Fatalf("topology moved at %s: %s", r.Row, body)
							}
						}
					}
				}
				if change == "model_holdings_destination" {
					for _, in := range r.Inputs {
						if strings.HasSuffix(in.File, "/projection.yaml") || in.File == "projection.yaml" {
							body, e := blobBytes(st, in.Hash)
							if e != nil {
								t.Fatal(e)
							}
							if strings.Contains(string(body), "assets/actual.csv") != (r.Row == Closing) {
								t.Fatalf("model destination moved at %s: %s", r.Row, body)
							}
						}
					}
				}
			}
			if e := current.Sign("topology acceptance"); e != nil {
				t.Fatal(e)
			}
			v, e := f.Verify(ctx, "2026-04-30")
			if e != nil || len(v.Differ) > 0 {
				t.Fatalf("topology Verify %+v %v", v, e)
			}
		})
	}
}

func TestEBSFundsWithheldPortfolioRenameDefersDealReference(t *testing.T) {
	t.Parallel()
	f, model, dir := ebsChain(t, false)
	ebsThreeScenarios(t, dir)
	ctx := context.Background()
	prior, e := f.New(model, "2026-01-31", "")
	if e != nil {
		t.Fatal(e)
	}
	first, e := prior.Run(ctx)
	if e != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
		t.Fatalf("January %+v %v", first, e)
	}
	if e := prior.Sign("owned portfolio transition"); e != nil {
		t.Fatal(e)
	}
	// Isolate the ownership transition: baseline economic/assumption inputs
	// are unchanged. The full natural mutation recipe remains tested above.
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "2026-01-31", "2026-04-30", 1))
	market := filepath.Join(dir, "reporting/market.yaml")
	write(t, market, strings.Replace(ebsRead(t, market), "2026-01-31", "2026-04-30", 1))

	p := model.Projection
	body := ebsRead(t, p)
	if !strings.Contains(body, "name: fw_7") {
		t.Fatal("missing declared portfolio")
	}
	write(t, p, strings.Replace(body, "name: fw_7", "name: actual_owned", 1))
	p = filepath.Join(dir, "segments.yaml")
	write(t, p, strings.Replace(ebsRead(t, p), "portfolios: [fw_7]", "portfolios: [actual_owned]", 1))
	p = filepath.Join(dir, "deal_7.yaml")
	write(t, p, strings.Replace(ebsRead(t, p), "portfolio: fw_7", "portfolio: actual_owned", 1))
	current, e := f.New(model, "2026-04-30", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	run, e := current.Run(ctx)
	if e != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("owned portfolio transition %+v %v", run, e)
	}
	graph, e := current.ReadDisplayGraph(period.ReadbackOptions{})
	if e != nil || graph == nil || len(graph.Ladders) != 1 {
		t.Fatalf("ladder %+v %v", graph, e)
	}
	st, e := store.Open(f.StoreDir)
	if e != nil {
		t.Fatal(e)
	}
	seenNonEconomic, seenClosing := false, false
	for _, r := range graph.Ladders[0].Rungs {
		if r.Row != NonEconomic && r.Row != Closing {
			continue
		}
		for _, in := range r.Inputs {
			if !strings.HasSuffix(in.File, "/deal_7.yaml") && in.File != "deal_7.yaml" {
				continue
			}
			body, e := blobBytes(st, in.Hash)
			if e != nil {
				t.Fatal(e)
			}
			want := "portfolio: fw_7"
			if r.Row == Closing {
				want = "portfolio: actual_owned"
				seenClosing = true
			} else {
				seenNonEconomic = true
			}
			if !strings.Contains(string(body), want) {
				t.Fatalf("deal reference moved at %s: %s", r.Row, body)
			}
		}
	}
	if !seenNonEconomic || !seenClosing {
		t.Fatal("missing retained deal input proof")
	}
	if e := current.Sign("owned portfolio transition"); e != nil {
		t.Fatal(e)
	}
	v, e := f.Verify(ctx, "2026-04-30")
	if e != nil || len(v.Differ) > 0 {
		t.Fatalf("owned portfolio Verify %+v %v", v, e)
	}
	goodModel := ebsRead(t, model.Projection)
	segmentPath := filepath.Join(dir, "segments.yaml")
	goodSegments := ebsRead(t, segmentPath)
	dealPath := filepath.Join(dir, "deal_7.yaml")
	goodDeal := ebsRead(t, dealPath)
	reopened, e := f.Reopen("2026-04-30", "unsupported account declaration controls")
	if e != nil {
		t.Fatal(e)
	}
	for _, variant := range []string{"kind_and_portfolio", "new_deal_file", "inherited_deal", "inherited_model"} {
		t.Run(variant, func(t *testing.T) {
			actualModel := strings.Replace(goodModel, "name: actual_owned", "name: unsupported_owned", 1)
			actualDeal := strings.Replace(goodDeal, "portfolio: actual_owned", "portfolio: unsupported_owned", 1)
			write(t, segmentPath, strings.Replace(goodSegments, "portfolios: [actual_owned]", "portfolios: [unsupported_owned]", 1))
			switch variant {
			case "kind_and_portfolio":
				actualDeal = strings.Replace(actualDeal, "kind: funds_withheld", "kind: trust", 1)
			case "new_deal_file":
				write(t, filepath.Join(dir, "renamed_deal.yaml"), actualDeal)
				actualModel = strings.ReplaceAll(actualModel, "deal_7.yaml", "renamed_deal.yaml")
			case "inherited_deal":
				write(t, filepath.Join(dir, "inherited_deal.yaml"), actualDeal)
				actualDeal = "format_version: 2\nextends: inherited_deal.yaml\n"
			case "inherited_model":
				write(t, filepath.Join(dir, "inherited_projection.yaml"), actualModel)
				// The leaf carries its own dates (PJ1a: none is read from a base).
				actualModel = "extends: inherited_projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\ncash_flow_timing: 0.5\n"
			}
			write(t, dealPath, actualDeal)
			write(t, model.Projection, actualModel)
			// Refresh validates the actual base model through its normal loaders.
			// The subsequent successful base financial outputs prove the typed
			// consequence belongs to the intermediate AoC, not an invalid current run.
			if e := reopened.Refresh(model.Files); e != nil {
				t.Fatalf("actual base loader %s: %v", variant, e)
			}
			actual, e := reopened.Run(ctx)
			if e != nil || len(actual.Failed) > 0 {
				t.Fatalf("base run stopped for %s: %+v %v", variant, actual, e)
			}
			for _, step := range []string{"bel_entity", "tp_entity"} {
				r := ebsResult(t, actual.Report, "ebs/"+step+"/entity=reinsurer_a")
				if r.NotComputed != "" || len(r.Scalars) != 1 {
					t.Fatalf("actual base unavailable %s/%s: %+v", variant, step, r)
				}
			}
			unavailable := false
			for _, note := range actual.Open {
				unavailable = unavailable || strings.Contains(note, "analysis of change is unavailable")
			}
			if !unavailable {
				t.Fatalf("missing explicit AoC consequence %s: %v", variant, actual.Open)
			}
			graph, e := reopened.ReadDisplayGraph(period.ReadbackOptions{})
			if e != nil {
				t.Fatal(e)
			}
			if graph != nil && len(graph.Ladders) != 0 {
				t.Fatalf("unsupported account produced ladder values %+v", graph.Ladders)
			}
			if e := reopened.Sign("must refuse unavailable AoC"); e == nil {
				t.Fatal("signed unsupported intermediate account mapping")
			}
		})
	}

}
