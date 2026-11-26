package aoc

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestLadderInputReadbackIsActualSortedEvidence(t *testing.T) {
	// Synthetic hashes identify different fixture contents; no input is guessed.
	prior := InputSet{files: map[string]entry{"holdings.csv": {hash: store.Hash("old"), roles: []string{"holdings"}}, "curve.yaml": {hash: store.Hash("same"), roles: []string{"named", "input:market"}}}}
	current := InputSet{files: map[string]entry{"holdings.csv": {hash: store.Hash("new"), roles: []string{"holdings"}}, "curve.yaml": {hash: store.Hash("same"), roles: []string{"named", "input:market"}}}}
	rows := inputReadback(current, &prior)
	if len(rows) != 2 || rows[0].File != "curve.yaml" || rows[0].Changed || rows[1].File != "holdings.csv" || !rows[1].Changed || rows[1].Hash != "new" {
		t.Fatal(rows)
	}
	if !reflect.DeepEqual(rows[0].Roles, []string{"input:market", "named"}) || !reflect.DeepEqual(current.files["curve.yaml"].roles, []string{"named", "input:market"}) {
		t.Fatal("display altered actual input roles")
	}
	p := &plan.Plan{Regime: "fixture", Label: "Fixture", Movements: []plan.Movement{{Name: "Trading", Rows: []string{ExperienceAsset}}}}
	rungs := []RungGraph{{Rung: Rung{Name: Opening}, Inputs: prior}, {Rung: Rung{Name: ExperienceAsset, Changes: []InputRole{"holdings"}}, Prefix: "aoc/fixture/experience_asset/", Inputs: current}}
	view := ladderReadback(p, rungs, nil, []Cost{{Rung: Opening}, {Rung: ExperienceAsset, Projections: 1, Solves: 2, Reused: 3, Lines: []string{"fda"}}})
	row := view.Rungs[1]
	if row.Name != "Trading" || !reflect.DeepEqual(row.SelectedRoles, []string{"holdings"}) || !reflect.DeepEqual(row.ChangedRoles, []string{"holdings"}) || row.Cost == nil || row.Cost.Projections != 1 || row.Cost.Solves != 2 || row.Cost.Reused != 3 {
		t.Fatal(row)
	}
}

func TestLadderLevelReadbackKeepsMissingDistinctFromZero(t *testing.T) {
	lv := &ladderValues{rungs: []string{Opening, Closing}, comps: []*component{{node: "fixture/value", step: "value", name: "value", own: owner{basis: "fixture", entity: "company"}, vals: []float64{0, 999}, has: []bool{true, false}, bind: []int{-1, -1}, end: true}}}
	rows := componentLevelReadback(lv)
	if len(rows) != 2 || rows[0].Value == nil || *rows[0].Value != 0 || rows[1].Value != nil || rows[0].Binding != nil || rows[1].Binding != nil || !rows[1].EndpointOnly {
		t.Fatal(rows)
	}
}
