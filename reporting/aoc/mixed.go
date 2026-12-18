package aoc

// Additive compositions may mix a component valued on every rung with one
// valued only at the endpoints. The intermediate sum is an accounting
// reconstruction, not a new valuation: use the actual live components and
// carry each endpoint component's actual opening amount. Its genuine unwind
// and remaining endpoint movement are reported separately.

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

func (lv *ladderValues) resolveEndpointSums() {
	if len(lv.rungs) < 2 {
		return
	}
	byID := map[string][]*component{}
	for _, c := range lv.comps {
		byID[c.scal.ID()] = append(byID[c.scal.ID()], c)
	}
	state := map[*component]int{}
	var resolve func(*component) bool
	resolve = func(c *component) (ok bool) {
		if state[c] == 2 {
			return true
		}
		if state[c] == 3 {
			return false
		}
		if state[c] == 1 {
			c.notes = append(c.notes, "additive endpoint provenance contains a cycle")
			return false
		}
		state[c] = 1
		defer func() {
			if ok {
				state[c] = 2
			} else {
				state[c] = 3
			}
		}()
		if !c.sum || !c.end {
			state[c] = 2
			return true
		}
		// The closing's sources, and any the opening summed that the closing
		// does not value because its gate is off (addSwitchedOff): those are
		// 0 at the closing, their signed amount at the opening.
		ids := slices.Clone(c.scal.Provenance)
		if len(c.prov) > 0 {
			for _, id := range c.prov[0] {
				if found := byID[id]; !slices.Contains(ids, id) && len(found) == 1 && found[0].closingOff != "" {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			n := len(lv.rungs)
			// Preserve only an aggregate the engine actually computed empty at
			// both endpoints, or empty at the closing and 0 at the opening (its
			// last groups closed at 0 at the prior close). Do not fill the
			// omitted intermediate rungs.
			if len(c.emptySumProof) == n && (c.emptySumProof[0] || len(c.prov[0]) > 0) && c.emptySumProof[n-1] && c.has[0] && c.has[n-1] && c.vals[0] == 0 && c.vals[n-1] == 0 && c.base == 0 {
				return true
			}
			c.notes = append(c.notes, "additive endpoint sum has no actual component provenance")
			state[c] = 2
			return false
		}
		children := make([]*component, 0, len(ids))
		live, end := false, false
		for _, id := range ids {
			found := byID[id]
			if len(found) != 1 {
				c.notes = append(c.notes, fmt.Sprintf("additive endpoint source %s is missing or ambiguous", id))
				state[c] = 2
				return false
			}
			child := found[0]
			if !resolve(child) {
				state[c] = 2
				return false
			}
			children = append(children, child)
			if child.end {
				end = true
			} else {
				live = true
			}
		}
		n := len(lv.rungs)
		// A source not in the prior's results is a member recognized in the
		// period (a group of the close): with no value at a rung and none
		// before it, it is not there yet, 0; so is a sum not in them.
		fresh := !c.has[0]
		notYet := func(child *component, at int) bool {
			return at < len(child.has) && !slices.Contains(child.has[:at+1], true)
		}
		// The opening sums in the opening's own order, so a released source
		// reproduces it to the bit.
		ordered := func(i int) []*component {
			if i != 0 || len(c.prov[0]) == 0 {
				return children
			}
			out := make([]*component, 0, len(children))
			for _, id := range c.prov[0] {
				for _, child := range children {
					if child.scal.ID() == id && !slices.Contains(out, child) {
						out = append(out, child)
					}
				}
			}
			for _, child := range children {
				if !slices.Contains(out, child) {
					out = append(out, child)
				}
			}
			return out
		}
		compose := func(i int, carry bool) (float64, bool) {
			in := make([]runner.Scalar, 0, len(children))
			for _, child := range ordered(i) {
				at := i
				if carry && child.end {
					at = 0
				}
				s := child.scal
				if notYet(child, at) {
					s.Value = 0
					in = append(in, s)
					continue
				}
				if at >= len(child.has) || !child.has[at] {
					c.notes = append(c.notes, fmt.Sprintf("additive source %s has no value at %s", child.scal.ID(), lv.rungs[at]))
					return 0, false
				}
				s.Value = child.vals[at]
				// A nested mixed sum's actual closing includes changed
				// endpoints. Carry those recursively, not just one level.
				if carry && i == n-1 && child.closingCarried != nil {
					s.Value = *child.closingCarried
				}
				in = append(in, s)
			}
			s, e := runner.Compose("sum", runner.ComposeArgs{Name: c.scal.Name, Level: c.scal.Level, Owner: c.scal.Owner, Scenario: c.scal.Scenario}, in)
			if e != nil {
				c.notes = append(c.notes, e.Error())
				return 0, false
			}
			return s.Value, true
		}
		// Both real endpoint sums must reproduce their actual outputs exactly.
		for _, i := range []int{0, n - 1} {
			v, ok := compose(i, false)
			if !ok {
				state[c] = 2
				return false
			}
			if i == 0 && fresh && v == 0 {
				continue // none at the opening: the sum and its sources are new
			}
			if !c.has[i] || math.Float64bits(v) != math.Float64bits(c.vals[i]) {
				c.notes = append(c.notes, fmt.Sprintf("actual additive sources do not reproduce %s at %s", c.name, lv.rungs[i]))
				state[c] = 2
				return false
			}
		}
		unwind := 0.0
		for _, child := range children {
			if child.endpointUnwind != nil {
				unwind += *child.endpointUnwind
				continue
			}
			if !child.end {
				continue
			}
			exp := slices.Index(lv.rungs, Expected)
			d := lv.driver(child, exp)
			if d != nil && d[0] != 0 {
				unwind += child.vals[0]*(d[1]/d[0]) - child.vals[0]
			}
		}
		c.endpointUnwind = &unwind
		if !live {
			state[c] = 2
			return true
		} // An all-endpoint sum stays endpoint-only.
		for i := 1; i < n-1; i++ {
			v, ok := compose(i, true)
			if !ok {
				state[c] = 2
				return false
			}
			c.vals[i], c.has[i] = v, true
			c.prov[i] = slices.Clone(ids)
		}
		// A live closing change requires both actual deferred inputs and a
		// changed node/dependency key. Same-key output drift remains a defect.
		changedLive := false
		var closingPaths []string
		for _, child := range children {
			if child.end || child.mixed {
				continue
			}
			if !child.has[n-2] || !child.has[n-1] {
				c.notes = append(c.notes, fmt.Sprintf("live additive source %s has no actual closing transition", child.scal.ID()))
				return false
			}
			if math.Float64bits(child.vals[n-2]) != math.Float64bits(child.vals[n-1]) {
				if len(lv.unassigned) == 0 || child.closingProof == nil {
					c.notes = append(c.notes, fmt.Sprintf("live additive source %s changes between the last rung and closing without changed input and computation-key evidence", child.scal.ID()))
					return false
				}
				changedLive = true
				closingPaths = append(closingPaths, child.closingProof.paths...)
			}
		}
		carried, ok := compose(n-1, true)
		if !ok {
			return false
		}
		c.closingCarried = &carried
		// Nested changed live parts are preserved by the carried sum too.
		for _, child := range children {
			if child.closingLiveChange != nil {
				changedLive = true
				if child.closingProof != nil {
					closingPaths = append(closingPaths, child.closingProof.paths...)
				}
			}
		}
		if changedLive {
			if len(lv.unassigned) == 0 || len(closingPaths) == 0 {
				c.notes = append(c.notes, "closing additive reconstruction has no changed input and computation-key evidence")
				return false
			}
			slices.Sort(closingPaths)
			closingPaths = slices.Compact(closingPaths)
			c.closingProof = &closingChangeProof{paths: closingPaths}
			delta := carried - c.vals[n-2]
			c.closingLiveChange = &delta
		}
		c.end = false
		c.recomposed = true
		c.carriedEndpoint = end
		// A nested reconstructed sum carries its own endpoint amount too.
		for _, child := range children {
			if child.carriedEndpoint {
				c.carriedEndpoint = true
			}
		}
		c.recompositionNote = "recomposed from actual rung components"
		if c.carriedEndpoint {
			c.recompositionNote += "; endpoint components carried at their opening amounts"
		}
		c.mixed = c.carriedEndpoint
		state[c] = 2
		return true
	}
	for _, c := range lv.comps {
		resolve(c)
	}
}

// closingChangeProof is evidence, not permission inferred from a rung label.
// Both actual input changes and changed computation identities are required.
// In particular, cosmetic inputs cannot excuse a different value under the
// same resolved key/dependency identity. It is used only for the existing
// unassigned-to-Closing contract.
type closingChangeProof struct{ paths []string }

func closingProof(g *rungraph.Graph, before, after RungGraph, id string) *closingChangeProof {
	if g == nil {
		return nil
	}
	var paths []string
	all := map[string]bool{}
	for p := range before.Inputs.files {
		all[p] = true
	}
	for p := range after.Inputs.files {
		all[p] = true
	}
	for p := range all {
		a, aok := before.Inputs.files[p]
		b, bok := after.Inputs.files[p]
		if aok == bok && a.hash == b.hash && slices.Equal(a.roles, b.roles) {
			continue
		}
		roles := slices.Clone(a.roles)
		for _, r := range b.roles {
			if !slices.Contains(roles, r) {
				roles = append(roles, r)
			}
		}
		slices.Sort(roles)
		paths = append(paths, p+" ("+strings.Join(roles, ", ")+")")
	}
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	aliases := g.Aliases()
	nodes := map[string]rungraph.Node{}
	for _, n := range g.Nodes() {
		nodes[n.ID] = n
	}
	resolve := func(id string) string {
		for aliases[id] != "" {
			id = aliases[id]
		}
		return id
	}
	a, aok := nodes[resolve(before.ID(id))]
	b, bok := nodes[resolve(after.ID(id))]
	if !aok || !bok {
		return nil
	}
	identity := func(root rungraph.Node) (string, bool) {

		visiting := map[string]bool{}
		memo := map[string]string{}
		hasKey, valid := false, true
		var walk func(rungraph.Node) string
		walk = func(n rungraph.Node) string {
			if done, ok := memo[n.ID]; ok {
				return done
			}
			if visiting[n.ID] {
				valid = false
				return "cycle"
			}
			visiting[n.ID] = true
			defer delete(visiting, n.ID)
			hasKey = hasKey || n.Key != ""
			parts := make([]string, 0, len(n.Deps))
			for _, d := range n.Deps {
				if child, ok := nodes[resolve(d)]; ok {
					parts = append(parts, walk(child))
				} else {
					valid = false
					parts = append(parts, "missing")
				}
			}
			sum := sha256.Sum256([]byte(string(n.Key) + "(" + strings.Join(parts, ",") + ")"))
			memo[n.ID] = fmt.Sprintf("%x", sum)
			return memo[n.ID]
		}
		value := walk(root)
		return value, hasKey && valid
	}
	ak, ahas := identity(a)
	bk, bhas := identity(b)
	// Local keys alone are not assumed complete: a changed dependency
	// tuple is legitimate evidence even when the local key is unchanged.
	if !ahas || !bhas || ak == bk {
		return nil
	}

	return &closingChangeProof{paths: paths}
}
