package aoc

// VB01_8a assigns changes by input role; VB01_12b maps the expected roll
// onto the prior model's destinations. Structure is unassigned and therefore
// changes at Closing. A renamed account is never an instruction to transfer cash.

import (
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/goccy/go-yaml"
)

func samePortfolioTopology(prior, current *projection.Structure, portfolio string) bool {
	if prior == nil || current == nil {
		return prior == nil && current == nil
	}
	a, b := prior.SegmentOf(portfolio), current.SegmentOf(portfolio)
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		i := slices.IndexFunc(b, func(y *projection.Segment) bool { return x.Name == y.Name })
		if i < 0 {
			return false
		}
		y := b[i]
		if x.Entity != y.Entity || !reflect.DeepEqual(x.Portfolios, y.Portfolios) || !reflect.DeepEqual(x.Where, y.Where) {
			return false
		}
		// Block-to-account membership also determines whose cash is being restored.
		var old, now []string
		for _, z := range prior.Blocks {
			if z.Segment == x.Name {
				old = append(old, z.Name+"/"+z.Entity+"/"+z.Fungibility)
			}
		}
		for _, z := range current.Blocks {
			if z.Segment == y.Name {
				now = append(now, z.Name+"/"+z.Entity+"/"+z.Fungibility)
			}
		}
		slices.Sort(old)
		slices.Sort(now)
		if !slices.Equal(old, now) {
			return false
		}
	}
	return true
}

func (r *rolled) prepareAssetTransition(in rollIn) {
	r.actualHoldings = map[string]bool{}
	r.actualCash = map[string]bool{}
	r.builtinHoldings = map[string]bool{}
	old := in.prior.AssetFiles()
	current := in.current.AssetFiles()
	priorStructure, currentStructure := in.prior.AssetStructure(), in.current.AssetStructure()
	for _, f := range old {
		if f.Role != "holdings" {
			continue
		}
		hp, e := filepath.Rel(in.dir, f.File)
		if e != nil {
			continue
		}
		if layout.Builtin(f.Layout) {
			r.builtinHoldings[hp] = true
			continue
		}
		lp, e := filepath.Rel(in.dir, f.Layout)
		if e != nil {
			continue
		}
		matches := 0
		for _, g := range current {
			h, e1 := filepath.Rel(in.curDir, g.File)
			l, e2 := filepath.Rel(in.curDir, g.Layout)
			if e1 == nil && e2 == nil && g.Role == f.Role && g.Portfolio == f.Portfolio && g.Record == f.Record && h == hp && l == lp {
				matches++
			}
		}
		if matches == 1 && samePortfolioTopology(priorStructure, currentStructure, f.Portfolio) {
			r.actualHoldings[hp] = true
			r.actualHoldings[lp] = true
		}
	}
	if priorStructure != nil {
		for _, s := range priorStructure.Segments {
			compatible := true
			for _, p := range s.Portfolios {
				compatible = compatible && samePortfolioTopology(priorStructure, currentStructure, p)
			}
			r.actualCash[s.Name] = compatible
		}
	}
}

// builtinHoldingsNote says, on the steps it touches, what the analysis of
// change does with the holdings in file, read through a built-in layout.
func builtinHoldingsNote(file string) string {
	return fmt.Sprintf("holdings: %s is read through a built-in layout, so its holdings are not rolled forward between closes. Their whole movement is shown in the last step before closing; the opening and closing balances are right. Use a layout file to see the steps.", file)
}

// noteBuiltin notes the prior's holdings files (names) when those read
// through a built-in layout keep any from being rolled.
func (r *rolled) noteBuiltin(names []string, note noteFunc) {
	var others []string
	for _, n := range names {
		if r.builtinHoldings[n] {
			note("%s", builtinHoldingsNote(n))
		} else {
			others = append(others, n)
		}
	}
	if len(others) > 0 {
		note("holdings: kept the prior's %s too: none are rolled forward when some cannot be", strings.Join(others, ", "))
	}
}

func (r *rolled) restoreActualHoldings(held, current InputSet) (InputSet, []string) {
	if r.actualHoldings == nil {
		return held.with([]InputRole{"holdings"}, current), nil
	}
	out := held.clone()
	var notes []string
	for _, p := range current.paths() {
		e := current.files[p]
		if !e.has([]InputRole{"holdings"}) {
			continue
		}
		if r.actualHoldings[p] {
			out.files[p] = e
		} else if !r.builtinHoldings[p] {
			notes = append(notes, fmt.Sprintf("holdings: %s deferred until closing because its declared destination or account membership changed; prior rolled state retained", p))
		}
	}
	for _, p := range held.paths() {
		e := held.files[p]
		if e.has([]InputRole{"holdings"}) && r.builtinHoldings[p] {
			notes = append(notes, builtinHoldingsNote(p))
		} else if e.has([]InputRole{"holdings"}) && !r.actualHoldings[p] {
			notes = append(notes, fmt.Sprintf("holdings: prior destination %s retained until closing; no account transfer inferred", p))
		}
	}
	return out, notes
}

func blobBytes(st *store.Store, h store.Hash) ([]byte, error) {
	f, e := st.Open(h)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return io.ReadAll(f)
}

// preserveAssetDeclarations keeps intermediate models pointing at the prior
// topology and holdings roles. Other current model fields, including date,
// retain the canonical Expected model transition.
func preserveAssetDeclarations(st *store.Store, prior, current InputSet) (InputSet, error) {
	out := current.clone()
	for _, path := range current.role("model") {
		old, ok := prior.files[path]
		if !ok {
			continue
		}
		now := current.files[path]
		a, e := blobBytes(st, old.hash)
		if e != nil {
			return InputSet{}, e
		}
		b, e := blobBytes(st, now.hash)
		if e != nil {
			return InputSet{}, e
		}
		var before, after yaml.MapSlice
		if e = yamlx.Unmarshal(a, &before, yaml.UseOrderedMap()); e != nil {
			return InputSet{}, e
		}
		if e = yamlx.Unmarshal(b, &after, yaml.UseOrderedMap()); e != nil {
			return InputSet{}, e
		}
		changed := false
		for _, key := range []string{"structure", "asset_portfolios", "asset_strategies"} {
			i := slices.IndexFunc(before, func(x yaml.MapItem) bool { return x.Key == key })
			j := slices.IndexFunc(after, func(x yaml.MapItem) bool { return x.Key == key })
			if i >= 0 && j >= 0 && reflect.DeepEqual(before[i].Value, after[j].Value) {
				continue
			}
			if i < 0 && j < 0 {
				continue
			}
			changed = true
			switch {
			case i < 0:
				after = slices.Delete(after, j, j+1)
			case j < 0:
				after = append(after, before[i])
			default:
				after[j] = before[i]
			}
		}
		if changed {
			body, e := yaml.Marshal(after)
			if e != nil {
				return InputSet{}, e
			}
			now.hash, e = put(st, body)
			if e != nil {
				return InputSet{}, e
			}
			out.files[path] = now
		}
	}

	for _, path := range current.role("reinsurance") {
		old, ok := prior.files[path]
		if !ok {
			continue
		}
		now := current.files[path]
		a, e := blobBytes(st, old.hash)
		if e != nil {
			return InputSet{}, e
		}
		b, e := blobBytes(st, now.hash)
		if e != nil {
			return InputSet{}, e
		}
		body, changed, e := deferDealPortfolio(a, b)
		if e != nil {
			return InputSet{}, e
		}
		if changed {
			now.hash, e = put(st, body)
			if e != nil {
				return InputSet{}, e
			}
			out.files[path] = now
		}
	}
	return out, nil
}

type topologyUnavailable struct{ why string }

func (e *topologyUnavailable) Error() string { return e.why }

// The account reference follows the deferred model topology. Every other
// actual treaty/asset term stays at its declared NonEconomic transition.
func deferDealPortfolio(prior, current []byte) ([]byte, bool, error) {
	var a, b yaml.MapSlice
	if e := yamlx.Unmarshal(prior, &a, yaml.UseOrderedMap()); e != nil {
		return nil, false, e
	}
	if e := yamlx.Unmarshal(current, &b, yaml.UseOrderedMap()); e != nil {
		return nil, false, e
	}
	index := func(m yaml.MapSlice, key string) int {
		return slices.IndexFunc(m, func(x yaml.MapItem) bool { return x.Key == key })
	}
	ai, bi := index(a, "assets"), index(b, "assets")
	if ai < 0 || bi < 0 {
		return current, false, nil
	}
	old, ok1 := a[ai].Value.(yaml.MapSlice)
	now, ok2 := b[bi].Value.(yaml.MapSlice)
	if !ok1 || !ok2 {
		return current, false, nil
	}
	op, np := index(old, "portfolio"), index(now, "portfolio")
	if op < 0 || np < 0 || reflect.DeepEqual(old[op].Value, now[np].Value) {
		return current, false, nil
	}
	okind, nkind := index(old, "kind"), index(now, "kind")
	if okind < 0 || nkind < 0 || !reflect.DeepEqual(old[okind].Value, now[nkind].Value) {
		return nil, false, &topologyUnavailable{why: "the deal asset kind and portfolio both changed; the intermediate account reference cannot be identified without assuming a transfer"}
	}
	now[np] = old[op]
	b[bi].Value = now
	body, e := yaml.Marshal(b)
	return body, true, e
}

// Identity changes have no implicit transfer policy. Names remain visible in an
// unavailable ladder consequence instead of disappearing or opening at zero.
func financialOwnerIDs(st *projection.Structure) []string {
	if st == nil {
		return nil
	}
	var ids []string
	for _, e := range st.Entities {
		ids = append(ids, "entity "+e.Name)
	}
	for _, b := range st.Blocks {
		ids = append(ids, "block "+b.Name+" in entity "+b.Entity)
	}
	slices.Sort(ids)
	return ids
}

// Unsupported declaration layouts are identified from actual loaded model and
// deal facts before an intermediate model is loaded. This does not mask an
// unrelated file/loader error, or reject an ordinary treaty without assets.
func checkDeferredAssetDeclarations(in rollIn) error {
	refs := func(m *runner.Model, root string) []string {
		fs := m.AssetFiles()
		var out []string
		for _, f := range fs {
			if f.Role != "holdings" {
				continue
			}
			h, _ := filepath.Rel(root, f.File)
			l, _ := filepath.Rel(root, f.Layout)
			out = append(out, f.Portfolio+"/"+f.Record+"/"+h+"/"+l)
		}
		slices.Sort(out)
		return out
	}
	changed := !slices.Equal(refs(in.prior, in.dir), refs(in.current, in.curDir))
	currentStructure := in.current.AssetStructure()
	if st := in.prior.AssetStructure(); st != nil {
		for _, s := range st.Segments {
			for _, p := range s.Portfolios {
				changed = changed || !samePortfolioTopology(st, currentStructure, p)
			}
		}
	}
	aFile, aFiles := period.ModelSources(in.prior.Settings())
	bFile, bFiles := period.ModelSources(in.current.Settings())
	ap, _ := filepath.Rel(in.dir, aFile)
	bp, _ := filepath.Rel(in.curDir, bFile)
	if changed && (ap != bp || len(aFiles) > 1 || len(bFiles) > 1) {
		return &topologyUnavailable{why: "asset account membership or input destinations changed across a moved or inherited model declaration; the intermediate prior account references cannot be identified"}
	}
	type dealRef struct {
		path      string
		inherited bool
		assets    reinsurance.DealAssets
	}
	deals := func(m *runner.Model, root string) (map[string]dealRef, error) {
		out := map[string]dealRef{}
		seen := map[string]bool{}
		for _, l := range m.Lines() {
			for _, link := range l.Reinsurance {
				if seen[link.Path] {
					continue
				}
				seen[link.Path] = true
				ts, e := reinsurance.Load(link.Path)
				if e != nil {
					return nil, e
				}
				if ts.Assets == nil {
					continue
				}
				p, e := filepath.Rel(root, link.Path)
				if e != nil {
					return nil, e
				}
				out[ts.Deal] = dealRef{path: p, inherited: len(ts.SourceFiles) > 1, assets: *ts.Assets}
			}
		}
		return out, nil
	}
	old, e := deals(in.prior, in.dir)
	if e != nil {
		return e
	}
	now, e := deals(in.current, in.curDir)
	if e != nil {
		return e
	}
	for name, n := range now {
		p, ok := old[name]
		associationChanged := !ok || p.assets != n.assets
		if associationChanged && (!ok || p.path != n.path || p.inherited || n.inherited) {
			return &topologyUnavailable{why: fmt.Sprintf("the asset association for deal %s changed across a new or inherited declaration; no intermediate account transfer is assumed", name)}
		}
	}
	return nil
}
