package compile

// Carried groups and the node cache (VB01_7a; handoff 01 §4).
//
// A period's grouping nodes assign units stickily (projection.UnitRules.Assign)
// over the carried table, groups.csv, given as the period's input
// Files["groups"]: the prior signed period's groups.csv, or, for a first
// period, an opening groups import (formed: initial allowed). The carried
// table's hash is part of a grouping node's key, so a successor re-run
// after its prior is restated recomputes the nodes that read the prior and
// finds the rest by key (Inputs.Cache, the graph's Lookup).

import (
	"fmt"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// GroupsRole is the Inputs.Files role of the carried groups.csv.
const GroupsRole = "groups"

// Cache serves a node's output stored by an earlier run, by the node's key:
// only a portable output (Portable) is ever stored there.
type Cache interface {
	Get(key store.Hash) (*Result, bool)
}

// Portable reports whether a result is all in its exported values, so a
// cache can store it and give it back: no line values and no solve (their
// results are the LCF store's, read by key through the runner), and not a
// "not computed" result (its cause may be fixed by the next run without
// the key changing: it is computed again). A result with balances rows or
// contextual notes (VB01_7b) is not portable either. Only explicitly marked
// deterministic computation notes (NotesPortable) are cached with their path;
// nor a grouping result with records left with no unit (NoUnit, VB01_12c:
// a run requirement, so it is computed again).
func Portable(r *Result) bool {
	return r != nil && r.Line == nil && r.Lines == nil && r.Solve == nil && r.ScenarioScalars == nil && r.NotComputed == "" &&
		r.Files == nil && r.Held == nil && r.Balances == nil && (r.Notes == nil || r.NotesPortable) && r.Information == nil && r.Rolled == nil && r.NoUnit == nil && r.ScenarioReserves == nil
}

// loadCarried reads the carried table named by Inputs.Files["groups"] (at
// most one file); none is an empty table (every unit formed in this
// period). Its hash, "none" without one, is in each grouping node's key.
func (c *compiler) loadCarried() error {
	c.carried, c.carriedHash = projection.NewUnitTable(), "none"
	files := c.in.Files[GroupsRole]
	switch len(files) {
	case 0:
		return nil
	case 1:
	default:
		return fmt.Errorf("a period carries one groups.csv, not %d", len(files))
	}
	h, err := fileHash(files[0])
	if err != nil {
		return fmt.Errorf("carried groups %s: %w", files[0], err)
	}
	fh, err := yamlx.Open(files[0])
	if err != nil {
		return err
	}
	defer fh.Close()
	t, err := projection.ReadUnits(fh)
	if err != nil {
		return fmt.Errorf("carried groups %s: %w", filepath.Base(files[0]), err)
	}
	c.carried, c.carriedHash = t, h
	return nil
}

// period is the formed value of a unit assigned in this period: the
// valuation date, which names the period (D13).
func (c *compiler) period() string {
	return c.model.Settings().ValuationDate.Format(yamlx.DateLayout)
}

// groupKey is a grouping node's key: what its units read (the rule set,
// the scope, the period, the carried table, and per line kept everything
// Model.Records reads for it: runner.Model.RecordsKey, the line's base LCF
// key listing and the structure files). The carried table is the prior's:
// a node keyed on the prior.
func (c *compiler) groupKey(fs *fstep, rules *projection.UnitRules) (store.Hash, error) {
	parts := []string{"group", rules.Name, rules.SHA256, "scope " + fs.scope.hash(), "period " + c.period(), "carried " + c.carriedHash}
	for _, l := range c.model.Lines() {
		if !fs.scope.keepsLine(l) || l.Inforce == "" {
			continue
		}
		k, err := c.model.RecordsKey(l.Name)
		if err != nil {
			return "", err
		}
		parts = append(parts, "line "+l.Name+" "+string(k))
	}
	return hashText(parts...), nil
}

// lookup is the graph's Lookup with a cache: an LCF node's key read from
// the LCF store (runner.Model.StoredLine, never a projection), a run
// node's from its lines' stored values, any other key from the cache.
func (c *compiler) lookup(key store.Hash) (rungraph.Output, bool) {
	if c.gatedKeys[key] {
		return nil, false
	}
	if lr, ok := c.lcfByKey[key]; ok {
		v, ok := c.model.StoredLine(lr)
		if !ok {
			return nil, false
		}
		return &Result{Line: v, Scenarios: []int{lr.Scenario}}, true
	}
	if runs, ok := c.runByKey[key]; ok {
		out := &Result{Lines: map[string][]*runner.LineValue{}}
		for _, lr := range runs {
			v, ok := c.model.StoredLine(lr)
			if !ok {
				return nil, false
			}
			out.Lines[v.Line] = append(out.Lines[v.Line], v)
		}
		return out, true
	}
	if c.in.Cache == nil {
		return nil, false
	}
	r, ok := c.in.Cache.Get(key)
	if !ok || !Portable(r) {
		return nil, false
	}
	return r, true
}

// ungated marks the keys of the nodes behind a dynamic gate, which the
// Lookup never serves: a node reading a gate node (fs.gate), and every node
// reading one of those, whatever its kind (a run collector, a grouping
// node). The executor serves a stored output whatever its dependencies do,
// so a cached node behind a closed gate would come back cached, not "not
// needed", and its readers would read it.
func (c *compiler) ungated() {
	behind := map[string]bool{}
	for _, gate := range c.memberGates {
		behind[gate] = true
	}
	for _, fs := range c.steps {
		if fs.gate != "" {
			behind[fs.gate] = true
		}
	}
	nodes := c.g.Nodes()
	alias := c.g.Aliases()
	for _, n := range nodes {
		for i, d := range n.Deps {
			if to, ok := alias[d]; ok {
				n.Deps[i] = to
			}
		}
	}
	for grew := len(behind) > 0; grew; {
		grew = false
		for _, n := range nodes {
			if behind[n.ID] {
				continue
			}
			for _, d := range n.Deps {
				if behind[d] {
					behind[n.ID], grew = true, true
					break
				}
			}
		}
	}
	c.gatedKeys = map[store.Hash]bool{}
	for _, n := range nodes {
		if n.Key != "" && behind[n.ID] {
			c.gatedKeys[n.Key] = true
		}
	}
}
