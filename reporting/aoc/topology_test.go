package aoc

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestPortfolioTopologyDoesNotInferAccountTransfer(t *testing.T) {
	base := &projection.Structure{Segments: []projection.Segment{{Name: "trust", Entity: "company", Portfolios: []string{"bonds"}, Where: map[string]string{"segment": "old"}}}, Blocks: []projection.Block{{Name: "account", Entity: "company", Segment: "trust", Fungibility: "standalone"}}}
	if !samePortfolioTopology(base, base, "bonds") {
		t.Fatal("identical topology rejected")
	}
	for _, kind := range []string{"rename", "entity", "membership", "selector", "block_account"} {
		t.Run(kind, func(t *testing.T) {
			next := *base
			next.Segments = append([]projection.Segment(nil), base.Segments...)
			next.Blocks = append([]projection.Block(nil), base.Blocks...)
			switch kind {
			case "rename":
				next.Segments[0].Name = "new"
			case "entity":
				next.Segments[0].Entity = "other"
			case "membership":
				next.Segments[0].Portfolios = []string{"other"}
			case "selector":
				next.Segments[0].Where = map[string]string{"segment": "new"}
			case "block_account":
				next.Blocks[0].Segment = "other"
			}
			if samePortfolioTopology(base, &next, "bonds") {
				t.Fatal("changed topology treated as cash transfer")
			}
		})
	}
}

func TestActualHoldingsPreservesDeferredPairs(t *testing.T) {
	held := InputSet{files: map[string]entry{"old.csv": {hash: "rolled", roles: []string{"holdings"}}, "old.layout": {hash: "rolled-layout", roles: []string{"holdings"}}, "safe.csv": {hash: "safe-rolled", roles: []string{"holdings"}}}}
	current := InputSet{files: map[string]entry{"new.csv": {hash: "actual", roles: []string{"holdings"}}, "new.layout": {hash: "actual-layout", roles: []string{"holdings"}}, "safe.csv": {hash: "safe-actual", roles: []string{"holdings"}}}}
	r := &rolled{actualHoldings: map[string]bool{"safe.csv": true}}
	got, notes := r.restoreActualHoldings(held, current)
	if got.files["old.csv"].hash != "rolled" || got.files["old.layout"].hash != "rolled-layout" || got.files["safe.csv"].hash != "safe-actual" {
		t.Fatalf("wrong transition %+v", got)
	}
	if _, ok := got.files["new.csv"]; ok {
		t.Fatal("new destination moved before closing")
	}
	if len(notes) != 4 {
		t.Fatalf("deferral evidence %v", notes)
	}
	if held.files["safe.csv"].hash != "safe-rolled" {
		t.Fatal("prior rung changed")
	}
}

func TestDeferredCashDoesNotRestoreRenamedSegment(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	prior := []byte("segments: [{name: old, entity: company, portfolios: [bonds], opening_cash: 123}]\n")
	actual := []byte("segments: [{name: new, entity: company, portfolios: [bonds], opening_cash: 987}]\n")
	h, e := put(st, prior)
	if e != nil {
		t.Fatal(e)
	}
	a, e := put(st, actual)
	if e != nil {
		t.Fatal(e)
	}
	held := InputSet{files: map[string]entry{"segments.yaml": {hash: h, roles: []string{"structure"}}}}
	current := InputSet{files: map[string]entry{"segments.yaml": {hash: a, roles: []string{"structure"}}}}
	r := &rolled{cashFields: map[string][]string{"segments.yaml": {"old"}}, actualCash: map[string]bool{"old": false}}
	got, notes, e := r.restoreHeldCash(st, held, current)
	if e != nil {
		t.Fatal(e)
	}
	if got.files["segments.yaml"].hash != h || len(notes) != 1 || !strings.Contains(notes[0], "until closing") {
		t.Fatalf("invented cash mapping %+v %v", got, notes)
	}
	if current.files["segments.yaml"].hash != a {
		t.Fatal("actual closing state mutated")
	}
}

func TestIntermediateModelDefersOnlyAssetDeclarations(t *testing.T) {
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	prior := []byte("valuation_date: 2026-01-31\nhorizon_years: 2\nstructure: {segments: old.yaml}\nasset_portfolios: [{name: bonds, classes: [{name: bonds, file: old.csv}]}]\nlines_of_business: [{name: life, assumptions: old.yaml}]\n")
	actual := []byte("valuation_date: 2026-04-30\nhorizon_years: 3\nstructure: {segments: new.yaml}\nasset_portfolios: [{name: bonds, classes: [{name: bonds, file: new.csv}]}]\nlines_of_business: [{name: life, assumptions: new.yaml}]\n")
	h, e := put(st, prior)
	if e != nil {
		t.Fatal(e)
	}
	a, e := put(st, actual)
	if e != nil {
		t.Fatal(e)
	}
	old := InputSet{files: map[string]entry{"projection.yaml": {hash: h, roles: []string{"model"}}}}
	current := InputSet{files: map[string]entry{"projection.yaml": {hash: a, roles: []string{"model"}}}}
	got, e := preserveAssetDeclarations(st, old, current)
	if e != nil {
		t.Fatal(e)
	}
	body, e := blobBytes(st, got.files["projection.yaml"].hash)
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"2026-04-30", "horizon_years: 3", "segments: old.yaml", "file: old.csv", "assumptions: new.yaml"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("lost model role %s: %s", want, body)
		}
	}
	b, e := blobBytes(st, current.files["projection.yaml"].hash)
	if e != nil || !bytes.Equal(b, actual) {
		t.Fatal("closing actual model changed")
	}
}

func TestChangedFinancialOwnersAreExplicitlyUnavailable(t *testing.T) {
	base := &Compiled{val: &valuation{plans: []*plan.Plan{{Regime: "test"}}}}
	rungs := []RungGraph{{financialOwners: []string{"block prior in entity company", "entity company"}}, {financialOwners: []string{"block current in entity company", "entity company"}}}
	m, e := BuildMovements(base, Ladder{Basis: "test", Rungs: []Rung{{Name: Opening}, {Name: Closing}}}, rungs, nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(m.Rows) != 0 || len(m.Defects) != 1 || !strings.Contains(m.Defects[0].What, "block prior") || !strings.Contains(m.Defects[0].What, "block current") {
		t.Fatalf("owner disappearance/zero fabricated: %+v", m)
	}
}

func TestDeferredDealPortfolioRetainsActualFinancialTerms(t *testing.T) {
	prior := []byte("deal: account\nassets: {kind: funds_withheld, portfolio: old}\ntreaties: [{name: quota, share: 0.5}]\n")
	actual := []byte("deal: account\nassets: {kind: funds_withheld, portfolio: new}\ntreaties: [{name: quota, share: 0.7}]\n")
	body, changed, e := deferDealPortfolio(prior, actual)
	if e != nil || !changed {
		t.Fatalf("%s %v", body, e)
	}
	if !strings.Contains(string(body), "portfolio: old") || !strings.Contains(string(body), "share: 0.7") {
		t.Fatalf("actual financial terms lost: %s", body)
	}
	if !strings.Contains(string(actual), "portfolio: new") {
		t.Fatal("closing mutated")
	}
	_, _, e = deferDealPortfolio(prior, []byte("assets: {kind: trust, portfolio: new}\n"))
	var unavailable *topologyUnavailable
	if !errors.As(e, &unavailable) {
		t.Fatalf("kind+account change invented a transfer: %v", e)
	}
}
