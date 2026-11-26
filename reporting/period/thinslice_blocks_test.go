package period

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
)

// thinSliceBlocks is the thin slice with structure: the entities and the
// blocks given (term in block trad, wl in block life), and the setup's
// risk margin setting rm (e.g. "share_of_bel" with value v). It returns
// the period after New and Run.
func thinSliceBlocks(t *testing.T, entities, blocks, rm, v string) *Period {
	t.Helper()
	model, _, m := thinSlice(t)
	root := filepath.Dir(filepath.Dir(filepath.Dir(m)))
	write(t, filepath.Join(root, "regimes", "legacy_specified_rm", "plan.yaml"), legacySpecifiedRMPlan)
	for name, text := range map[string]string{"entities.yaml": entities, "blocks.yaml": blocks} {
		if err := os.WriteFile(filepath.Join(m, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj := readText(t, model.Projection) + "\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	setupFile := filepath.Join(m, "reporting", "setup.yaml")
	setupText := "format_version: 1\nbasis: ../../../../regimes/legacy_specified_rm\nhorizon_years: 15\ncloses: periods\nsettings:\n  sa_spread: 0.005\n  risk_margin: " + rm + "\n  risk_margin_value: " + v + "\n"
	for f, text := range map[string]string{model.Projection: proj, setupFile: setupText} {
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	return p
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The EBS standard package's risk margin is the entity's (VB01_12e, Q99),
// allocated to the entity's blocks by BEL: on two blocks of one entity the
// block RMs sum to the entity's RM, each in its block's share of BEL, and
// TP = BEL + RM by block and by entity; as a share of BEL and as an amount.
// With two entities each entity's RM goes to its own block only.
func TestThinSliceTwoBlocks(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const oneEntity = "format_version: 1\nentities:\n  - {name: re_bm}\n"
	const twoBlocks = "format_version: 1\nblocks:\n  - {name: trad, entity: re_bm, fungibility: pooled, lines: [term]}\n  - {name: life, entity: re_bm, fungibility: pooled, lines: [wl]}\n"
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }
	for _, c := range []struct {
		rm, v string
		want  func(bel float64) float64 // the entity's RM from its BEL
	}{
		{"share_of_bel", "0.06", func(bel float64) float64 { return 0.06 * bel }},
		{"amount", "5000", func(float64) float64 { return 5000 }},
	} {
		t.Run(c.rm, func(t *testing.T) {
			dir := thinSliceBlocks(t, oneEntity, twoBlocks, c.rm, c.v).Dir
			v := func(n string) float64 { return scalar(t, dir, "legacy_specified_rm/"+n) }
			belT, belL := v("bel/block=trad"), v("bel/block=life")
			bel := v("bel_entity/entity=re_bm")
			rm := v("rm_entity/entity=re_bm")
			if bel != belT+belL || !near(rm, c.want(bel)) {
				t.Fatalf("entity BEL %v (blocks %v + %v), RM %v want %v", bel, belT, belL, rm, c.want(bel))
			}
			rmT, rmL := v("rm/block=trad"), v("rm/block=life")
			if !near(rmT+rmL, rm) {
				t.Errorf("block RMs %v + %v = %v, entity RM %v", rmT, rmL, rmT+rmL, rm)
			}
			if !near(rmT, rm*belT/bel) || !near(rmL, rm*belL/bel) {
				t.Errorf("block RMs %v, %v not in BEL's shares %v, %v of %v", rmT, rmL, belT/bel, belL/bel, rm)
			}
			for b, x := range map[string][2]float64{"trad": {belT, rmT}, "life": {belL, rmL}} {
				if tp := v("tp/block=" + b); !near(tp, x[0]+x[1]) {
					t.Errorf("block %s: TP %v, BEL + RM %v", b, tp, x[0]+x[1])
				}
			}
			if tp := v("tp_entity"); !near(tp, bel+rm) {
				t.Errorf("entity TP %v, BEL + RM %v", tp, bel+rm)
			}
			// The entity's own scalars name it as their owner.
			for _, n := range []string{"rm_" + map[string]string{"share_of_bel": "share", "amount": "amount"}[c.rm] + "/entity=re_bm", "rm_entity/entity=re_bm", "bel_entity/entity=re_bm"} {
				if o := nodeOut(t, dir, "legacy_specified_rm/"+n); len(o.Scalars) != 1 || o.Scalars[0].Owner != "re_bm" {
					t.Errorf("%s: %+v, want one scalar owned by re_bm", n, o.Scalars)
				}
			}
		})
	}

	// Two entities with a block each, and a third with none: c has
	// nothing to value, so no per-entity node and no requirement, and the
	// period signs.
	t.Run("two entities", func(t *testing.T) {
		p := thinSliceBlocks(t, "format_version: 1\nentities:\n  - {name: a}\n  - {name: b}\n  - {name: c}\n",
			"format_version: 1\nblocks:\n  - {name: trad, entity: a, fungibility: pooled, lines: [term]}\n  - {name: life, entity: b, fungibility: pooled, lines: [wl]}\n",
			"amount", "5000")
		dir := p.Dir
		v := func(n string) float64 { return scalar(t, dir, "legacy_specified_rm/"+n) }
		for e, b := range map[string]string{"a": "trad", "b": "life"} {
			if bel, blk := v("bel_entity/entity="+e), v("bel/block="+b); bel != blk {
				t.Errorf("entity %s BEL %v, its block %s's %v", e, bel, b, blk)
			}
			if rm := v("rm/block=" + b); rm != 5000 {
				t.Errorf("block %s: RM %v, its entity's 5000", b, rm)
			}
			if o := nodeOut(t, dir, "legacy_specified_rm/rm_by_block/entity="+e); len(o.Scalars) != 1 {
				t.Errorf("entity %s's allocation: %+v", e, o.Scalars)
			}
		}
		for _, n := range []string{"bel_entity", "rm_amount", "rm_entity", "rm_by_block"} {
			if _, err := rungraph.ReadScalars(filepath.Join(dir, ResultsFolder), "legacy_specified_rm/"+n+"/entity=c"); err == nil {
				t.Errorf("%s has a node for entity c, which has no blocks", n)
			}
		}
		if open, failed, err := p.Waiting(); err != nil || len(open) != 0 || len(failed) != 0 {
			t.Fatalf("waiting: open %v failed %v %v", open, failed, err)
		}
		if err := p.Sign("tester"); err != nil {
			t.Errorf("sign: %v", err)
		}
	})
}

// This synthetic legacy plan preserves the generic specified-RM allocation
// and ownership contract while the shipped package deliberately changes to CoC.
const legacySpecifiedRMPlan = `# Bermuda EBS, standard approach (BEL as a PV at a curve plus spread, a specified risk margin).
# UNVETTED. Not a BMA return. See README.md.
format_version: 1
regime: legacy_specified_rm
label: Bermuda EBS, standard approach (thin slice)
settings:
  - {name: sa_spread, kind: rate, label: Spread added to the risk-free curve}
  - {name: risk_margin, kind: choice, values: [amount, share_of_bel], label: Risk margin}
  - {name: risk_margin_value, kind: number, label: "Risk margin: an amount or a share of BEL"}
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market, curves: [ebs_risk_free]}
  - {id: opening_tp, kind: balances, per: block, read: [tp], opening: {tp: zero_if_absent}}
  - {id: base, kind: run, scenarios: market.ebs_risk_free}
  - {id: bel, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.ebs_risk_free, spread: setting.sa_spread}}
  # The risk margin is the entity's (a cost of capital on the entity's capital), allocated to its
  # blocks by BEL for reporting, so TP = BEL + RM by block and by entity.
  - {id: bel_entity, kind: compose, fn: sum, level: entity, per: entity, of: [bel]}
  - {id: rm_amount, kind: derived, per: entity, fn: scale, args: {by: setting.risk_margin_value}, when: "setting.risk_margin == amount"}
  - {id: rm_share, kind: derived, per: entity, fn: scale, of: [bel_entity], args: {by: setting.risk_margin_value}, when: "setting.risk_margin == share_of_bel"}
  - {id: rm_entity, kind: compose, fn: sum, level: entity, per: entity, of: [rm_amount, rm_share]}
  - {id: rm_by_block, kind: compose, fn: allocate, level: entity, per: entity, allocate_to: block, of: [rm_entity], by: bel}
  - {id: rm, kind: compose, fn: sum, level: block, per: block, of: [rm_by_block]}
  - {id: tp, kind: compose, fn: sum, level: block, per: block, of: [bel, rm]}
  - {id: tp_entity, kind: compose, fn: sum, level: entity, of: [tp]}
  - {id: close, kind: balances, write: [tp, bel, rm]}
output: waterfall
`
