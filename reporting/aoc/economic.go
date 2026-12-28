package aoc

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The economic change in two steps (CL1c). The risk-free rate update
// changes, from the rung before, the scenarios (the projection's interest
// scenario files) and, in the market snapshot, the risk-free curves and what
// is built from or read with them: a shock on a risk-free curve, a shock set
// on one, and a shock set on no curve (a scenario file the close gives, a
// GOES set). Everything else in the market snapshot (the other curves, the
// shocks and shock sets on them, the parameters, the valuation date) is the
// spread update's, which takes the period's whole snapshot, so the spread
// update's inputs are the one-step economic rung's to the byte.

// economicMarket is the market snapshot's file for the risk-free rate
// update: the rung before's snapshot (cur's first input:market file) with
// the period's (from's) risk-free entries in place of its own, written as
// one file at the period's path. curves are the risk-free curves' names.
// It returns the rung's inputs and a note saying what moved.
func economicMarket(st *store.Store, cur, from InputSet, curves []string, work string) (InputSet, []string, error) {
	next := cur.with([]InputRole{"scenarios"}, from)
	pm := from.role(period.RoleInput + "market")
	if len(pm) == 0 {
		return next.withNew(period.RoleNamed, from), nil, nil
	}
	ppath := pm[0]
	if err := from.only(period.RoleInput+"market", period.RoleNamed).materialize(st, filepath.Join(work, "period")); err != nil {
		return InputSet{}, nil, err
	}
	p, _, _, err := yamlx.LoadMerged(filepath.Join(work, "period", ppath), scenarios.MarketPathKeys)
	if err != nil {
		return InputSet{}, nil, fmt.Errorf("the risk-free rate update: the market snapshot %s: %w", ppath, err)
	}
	var c *yamlx.Node
	cm := cur.role(period.RoleInput + "market")
	whole := func(why string) (InputSet, []string, error) {
		return next.with([]InputRole{"input:market"}, from).withNew(period.RoleNamed, from), []string{"input:market: took the period's " + ppath + " whole: " + why}, nil
	}
	if len(cm) > 0 {
		if err := cur.only(period.RoleInput+"market", period.RoleNamed).materialize(st, filepath.Join(work, "before")); err != nil {
			return InputSet{}, nil, err
		}
		if c, _, _, err = yamlx.LoadMerged(filepath.Join(work, "before", cm[0]), scenarios.MarketPathKeys); err != nil {
			return whole(fmt.Sprintf("the market snapshot before it, %s, does not read: %v", cm[0], err))
		}
		if c.Kind != yamlx.MapNode {
			return whole(fmt.Sprintf("the market snapshot before it, %s, is not a map", cm[0]))
		}
		if filepath.Dir(cm[0]) != filepath.Dir(ppath) {
			yamlx.RewritePaths(c, marketFileKeys, filepath.Dir(cm[0]), filepath.Dir(ppath))
		}
	}
	if p.Kind != yamlx.MapNode {
		return whole("it is not a map")
	}
	h, moved, kept := riskFreeMarket(c, p, curves)
	text, _ := h.Canonical()
	body := append([]byte("# The market snapshot of the analysis of change's risk-free rate update (CL1c), written by actuarigo: do not edit.\n"), text...)
	hash, err := put(st, body)
	if err != nil {
		return InputSet{}, nil, err
	}
	if len(cm) > 0 {
		delete(next.files, cm[0])
	}
	next.files[ppath] = entry{roles: slices.Clone(from.files[ppath].roles), hash: hash}
	// The files the period's risk-free entries name (a curve's CSV, a shock
	// set's scenario file and the data file its layout names) are the
	// period's too, even at a path the rung before already has.
	for _, rel := range riskFreeFiles(p, curves, ppath, filepath.Join(work, "period")) {
		if e, ok := from.files[rel]; ok {
			next.files[rel] = entry{roles: slices.Clone(e.roles), hash: e.hash}
		}
	}
	note := fmt.Sprintf("input:market: the risk-free entries of %s (%s) from the period's; kept until the spread update: %s", ppath, words(moved), words(kept))
	return next.withNew(period.RoleNamed, from), []string{note}, nil
}

func words(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

// marketFileKeys are the market snapshot's keys whose values are files:
// the curves' (scenarios.MarketPathKeys) and the shock sets' definitions,
// deterministic sets that are files and the scenario and GOES files they
// name, each relative to the snapshot's file.
var marketFileKeys = append(slices.Clone(scenarios.MarketPathKeys),
	"shock_sets.*.definition", "shock_sets.*.deterministic:"+strings.Join(scenarios.DeterministicAliases, ","),
	"shock_sets.*.file", "shock_sets.*.goes.file")

// riskFreeMarket is the snapshot c (the rung before's; nil for none) with
// p's (the period's) risk-free entries in place of c's: the curves named in
// curves, the shocks on them and the shock sets on them or on no curve.
// Every other entry, and every other key, is c's. It returns, in words,
// the entries taken from p and those kept from c.
func riskFreeMarket(c, p *yamlx.Node, curves []string) (out *yamlx.Node, moved, kept []string) {
	if c == nil || len(c.Keys) == 0 {
		// No snapshot before it: the period's own keys (its date), and its
		// risk-free entries only.
		c = &yamlx.Node{Kind: yamlx.MapNode, File: p.File, Line: p.Line}
		for i, k := range p.Keys {
			if k != "curves" && k != "shocks" && k != "shock_sets" {
				c.Keys, c.Values, c.KeyPos = append(c.Keys, k), append(c.Values, p.Values[i]), append(c.KeyPos, p.KeyPos[i])
			}
		}
	}
	curve, shock, set := riskFree(curves)
	lists := map[string]func(*yamlx.Node) bool{"curves": curve, "shocks": shock}

	out = &yamlx.Node{Kind: yamlx.MapNode, File: c.File, Line: c.Line}
	add := func(key string, v *yamlx.Node, pos yamlx.Pos) {
		out.Keys, out.Values, out.KeyPos = append(out.Keys, key), append(out.Values, v), append(out.KeyPos, pos)
	}
	merged := func(key string) *yamlx.Node {
		rf, ok := lists[key]
		if !ok {
			return mergeSets(c.Get(key), p.Get(key), set, &moved, &kept)
		}
		return mergeList(key, c.Get(key), p.Get(key), rf, &moved, &kept)
	}
	for i, k := range c.Keys {
		switch k {
		case "curves", "shocks", "shock_sets":
			if v := merged(k); v != nil {
				add(k, v, c.KeyPos[i])
			}
		default:
			add(k, c.Values[i], c.KeyPos[i])
		}
	}
	for i, k := range p.Keys {
		if (k == "curves" || k == "shocks" || k == "shock_sets") && c.Get(k) == nil {
			if v := merged(k); v != nil {
				add(k, v, p.KeyPos[i])
			}
		}
	}
	return out, moved, kept
}

// riskFree are the tests of a risk-free entry: a curve named in curves, a
// shock on one, and a shock set on one or on no curve.
func riskFree(curves []string) (curve, shock, set func(*yamlx.Node) bool) {
	text := func(n *yamlx.Node, key string) (string, bool) {
		v := n.Get(key)
		if v == nil || v.Kind != yamlx.ScalarNode {
			return "", false
		}
		if v.IsStr {
			return v.Str, true
		}
		return v.Raw, true
	}
	curve = func(n *yamlx.Node) bool { s, _ := text(n, "name"); return slices.Contains(curves, s) }
	shock = func(n *yamlx.Node) bool { s, _ := text(n, "base"); return slices.Contains(curves, s) }
	set = func(n *yamlx.Node) bool { s, ok := text(n, "curve"); return !ok || slices.Contains(curves, s) }
	return curve, shock, set
}

// riskFreeFiles are the files p's (the period's snapshot at ppath)
// risk-free entries name, as paths of the input set: each curve's file and
// each shock set's files (marketFileKeys), and for a YAML among them (a
// scenario layout) the data file it names. dir holds the period's files.
func riskFreeFiles(p *yamlx.Node, curves []string, ppath, dir string) []string {
	curve, _, set := riskFree(curves)
	doc := &yamlx.Node{Kind: yamlx.MapNode}
	if l := p.Get("curves"); l != nil && l.Kind == yamlx.SeqNode {
		taken := &yamlx.Node{Kind: yamlx.SeqNode}
		for _, it := range l.Items {
			if curve(it) {
				taken.Items = append(taken.Items, it)
			}
		}
		doc.Keys, doc.Values, doc.KeyPos = append(doc.Keys, "curves"), append(doc.Values, taken), append(doc.KeyPos, yamlx.Pos{})
	}
	if m := p.Get("shock_sets"); m != nil && m.Kind == yamlx.MapNode {
		taken := &yamlx.Node{Kind: yamlx.MapNode}
		for i, k := range m.Keys {
			if set(m.Values[i]) {
				taken.Keys, taken.Values, taken.KeyPos = append(taken.Keys, k), append(taken.Values, m.Values[i]), append(taken.KeyPos, m.KeyPos[i])
			}
		}
		doc.Keys, doc.Values, doc.KeyPos = append(doc.Keys, "shock_sets"), append(doc.Values, taken), append(doc.KeyPos, yamlx.Pos{})
	}
	// Read in dir, where a file whose name holds a \ is found by that name
	// (yamlx.Rel); a path that leaves the set names none of its files.
	named := func(doc *yamlx.Node, keys []string, in string) []string {
		var rels []string
		for _, f := range yamlx.PathsAt(doc, keys, filepath.Join(dir, in)) {
			if rel, err := filepath.Rel(dir, f.Path); err == nil && filepath.IsLocal(rel) {
				rels = append(rels, rel)
			}
		}
		return rels
	}
	var out []string
	for _, rel := range named(doc, marketFileKeys, ppath) {
		out = append(out, rel)
		if ext := strings.ToLower(filepath.Ext(rel)); ext != ".yaml" && ext != ".yml" {
			continue
		}
		layout, _, _, err := yamlx.LoadMerged(filepath.Join(dir, rel), []string{"file.path"})
		if err != nil {
			continue // not a layout this rung reads: the run says what is wrong with it
		}
		out = append(out, named(layout, []string{"file.path"}, rel)...)
	}
	return out
}

// mergeList is a list of named items (curves, shocks): c's items, those rf
// marks replaced by p's of the same name (dropped when p has none), then
// p's other items rf marks. nil when the list is empty.
func mergeList(key string, c, p *yamlx.Node, rf func(*yamlx.Node) bool, moved, kept *[]string) *yamlx.Node {
	what := strings.TrimSuffix(key, "s")
	items := func(n *yamlx.Node) []*yamlx.Node {
		if n == nil || n.Kind != yamlx.SeqNode {
			return nil
		}
		return n.Items
	}
	from := map[string]*yamlx.Node{}
	for _, it := range items(p) {
		if rf(it) {
			from[itemName(it)] = it
		}
	}
	out := &yamlx.Node{Kind: yamlx.SeqNode}
	done := map[string]bool{}
	for _, it := range items(c) {
		name := itemName(it)
		if v, ok := from[name]; ok {
			out.Items = append(out.Items, v)
			done[name] = true
			*moved = append(*moved, what+" "+name)
			continue
		}
		if rf(it) {
			*moved = append(*moved, what+" "+name+" (not in the period's)")
			continue
		}
		out.Items = append(out.Items, it)
		*kept = append(*kept, what+" "+name)
	}
	for _, it := range items(p) {
		if name := itemName(it); rf(it) && !done[name] {
			out.Items = append(out.Items, it)
			*moved = append(*moved, what+" "+name)
		}
	}
	if len(out.Items) == 0 {
		return nil
	}
	if c != nil {
		out.File, out.Line = c.File, c.Line
	}
	return out
}

// mergeSets is the shock_sets map: c's sets, those rf marks replaced by
// p's of the same name (dropped when p has none), then p's other sets rf
// marks. nil when none is left.
func mergeSets(c, p *yamlx.Node, rf func(*yamlx.Node) bool, moved, kept *[]string) *yamlx.Node {
	maps := func(n *yamlx.Node) *yamlx.Node {
		if n == nil || n.Kind != yamlx.MapNode {
			return &yamlx.Node{Kind: yamlx.MapNode}
		}
		return n
	}
	cm, pm := maps(c), maps(p)
	out := &yamlx.Node{Kind: yamlx.MapNode}
	add := func(k string, v *yamlx.Node, pos yamlx.Pos) {
		out.Keys, out.Values, out.KeyPos = append(out.Keys, k), append(out.Values, v), append(out.KeyPos, pos)
	}
	for i, k := range cm.Keys {
		v := cm.Values[i]
		if pv := pm.Get(k); pv != nil && rf(pv) {
			add(k, pv, cm.KeyPos[i])
			*moved = append(*moved, "shock set "+k)
			continue
		}
		if rf(v) {
			*moved = append(*moved, "shock set "+k+" (not in the period's)")
			continue
		}
		add(k, v, cm.KeyPos[i])
		*kept = append(*kept, "shock set "+k)
	}
	for i, k := range pm.Keys {
		if v := pm.Values[i]; rf(v) && cm.Get(k) == nil {
			add(k, v, pm.KeyPos[i])
			*moved = append(*moved, "shock set "+k)
		}
	}
	if len(out.Keys) == 0 {
		return nil
	}
	return out
}

// itemName is a list item's name: key, or "".
func itemName(n *yamlx.Node) string {
	v := n.Get("name")
	if v == nil || v.Kind != yamlx.ScalarNode {
		return ""
	}
	if v.IsStr {
		return v.Str
	}
	return v.Raw
}

// riskFreeCurveNames are the curves the settings name (a basis's settings
// as the period's setup gives them, else each setting's default): a
// setting's text, or every text of a per-block or per-entity value.
func riskFreeCurveNames(settings map[string]any, plans []*plan.Plan, names []string) []string {
	var out []string
	addAll := func(v any) {
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case string:
				if x != "" && !slices.Contains(out, x) {
					out = append(out, x)
				}
			case map[string]any:
				keys := make([]string, 0, len(x))
				for k := range x {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				for _, k := range keys {
					walk(x[k])
				}
			}
		}
		walk(v)
	}
	for _, n := range names {
		if v, ok := settings[n]; ok && v != nil {
			addAll(v)
			continue
		}
		for _, p := range plans {
			for _, d := range p.Settings {
				if d.Name == n && d.Default != nil {
					addAll(d.Default)
				}
			}
		}
	}
	return out
}
