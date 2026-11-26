package period

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
)

// Per-entity standard BEL remains partitioned; the former specified-RM
// assertions migrate to the supplied-ECR CoC RM tests in VB03_3b.
func TestEBSStandardPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, twoEntities := range []bool{false, true} {
		t.Run(map[bool]string{false: "one entity", true: "two entities"}[twoEntities], func(t *testing.T) {
			model, _, dir := thinSlice(t)
			entities := "format_version: 1\nentities:\n  - {name: a}\n  - {name: empty}\n"
			second := "a"
			if twoEntities {
				entities += "  - {name: b}\n"
				second = "b"
			}
			write(t, filepath.Join(dir, "entities.yaml"), entities)
			write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: trad, entity: a, fungibility: pooled, lines: [term]}\n  - {name: life, entity: "+second+", fungibility: pooled, lines: [wl]}\n")
			write(t, model.Projection, readText(t, model.Projection)+"\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n")
			set, err := projection.LoadSettings(model.Projection)
			if err != nil {
				t.Fatal(err)
			}
			setup, err := LoadValuation(set, "")
			if err != nil {
				t.Fatal(err)
			}
			folder := open(t, setup, model)
			p, err := folder.New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			result, err := p.Run(context.Background())
			if err != nil || len(result.Failed) > 0 || len(result.Open) == 0 {
				t.Fatalf("run %+v %v", result, err)
			}
			for _, entity := range []string{"a", second} {
				bel := reportResult(t, result.Report, "ebs/bel_entity/entity="+entity)
				if len(bel.Scalars) != 1 || len(bel.Path) == 0 || bel.Path[0] != bel.Scalars[0].Value {
					t.Fatalf("signed scalar/path mismatch: %+v", bel)
				}
				if bel.Scalars[0].Value <= 0 {
					rm := reportResult(t, result.Report, "ebs/rm_entity/entity="+entity)
					if !strings.Contains(rm.NotComputed, "BEL at valuation must be positive") || len(rm.Scalars) > 0 || len(result.Open) == 0 {
						t.Fatalf("nonpositive entity supplied RM: %+v", rm)
					}
					continue
				}
				wantRM := handRMFromPath(t, p, model, entity, "ebs_risk_free", 0.06, 1000)
				actualRM := scalar(t, p.Dir, "ebs/rm_entity/entity="+entity)
				if math.Abs(actualRM-wantRM) > 1e-12*math.Max(1, math.Abs(wantRM)) {
					t.Fatalf("entity %s signed RM %.17g != hand %.17g", entity, actualRM, wantRM)
				}
			}
			trad, life := scalar(t, p.Dir, "ebs/bel/block=trad"), scalar(t, p.Dir, "ebs/bel/block=life")
			if twoEntities {
				if scalar(t, p.Dir, "ebs/bel_entity/entity=a") != trad || scalar(t, p.Dir, "ebs/bel_entity/entity=b") != life {
					t.Fatal("entity BEL partition")
				}
			} else if scalar(t, p.Dir, "ebs/bel_entity/entity=a") != trad+life {
				t.Fatal("entity BEL sum")
			}
			if trad <= 0 || life >= 0 || trad+life >= 0 {
				t.Fatalf("corrected signed partition premise changed: trad%g life%g", trad, life)
			}
			if twoEntities {
				entityRM := scalar(t, p.Dir, "ebs/rm_entity/entity=a")
				blockRM := scalar(t, p.Dir, "ebs/rm/block=trad")
				if blockRM <= 0 || blockRM != entityRM {
					t.Fatal("positive entity RM was not allocated entirely to trad")
				}
				tradTP := scalar(t, p.Dir, "ebs/tp/block=trad")
				if tradTP != trad+blockRM || scalar(t, p.Dir, "ebs/tp_entity/entity=a") != tradTP {
					t.Fatal("positive entity/block TP partition")
				}
			}
			badEntity := "a"
			unavailableBlocks := []string{"trad", "life"}
			if twoEntities {
				badEntity = "b"
				unavailableBlocks = []string{"life"}
			}
			for _, step := range []string{"rm_entity", "rm_by_block", "tp_entity"} {
				if got := reportResult(t, result.Report, "ebs/"+step+"/entity="+badEntity); !strings.Contains(got.NotComputed, "BEL at valuation must be positive") || len(got.Scalars) != 0 {
					t.Fatalf("nonpositive entity supplied %s: %+v", step, got)
				}
			}
			for _, block := range unavailableBlocks {
				for _, step := range []string{"rm", "tp"} {
					if got := reportResult(t, result.Report, "ebs/"+step+"/block="+block); !strings.Contains(got.NotComputed, "BEL at valuation must be positive") || len(got.Scalars) != 0 {
						t.Fatalf("nonpositive entity supplied %s for %s: %+v", step, block, got)
					}
				}
			}
			if _, err := rungraph.ReadScalars(filepath.Join(p.Dir, ResultsFolder), "ebs/bel_entity/entity=empty"); err == nil {
				t.Fatal("empty entity has a result")
			}
			entries, err := p.RequirementEntries()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range entries {
				if entry.Category == "open" && strings.Contains(entry.Consequence, "BEL at valuation must be positive") && slices.Contains(entry.Nodes, "ebs/rm_entity/entity="+badEntity) {
					found = true
				}
			}
			if !found {
				t.Fatalf("nonpositive entity reason missing from typed requirement artifact: %+v", entries)
			}
			if err := p.Sign("tester"); err == nil {
				t.Fatal("signed unavailable allocation partition")
			}

		})
	}
}
