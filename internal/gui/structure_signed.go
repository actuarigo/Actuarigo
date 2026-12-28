package gui

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// cloneKinds are the kinds documents gives, copied.
func cloneKinds(documents map[string]map[string]any) docSet {
	out := cloneDocs(documents)
	maps.DeleteFunc(out, func(kind string, _ map[string]any) bool { _, given := documents[kind]; return !given })
	return out
}

// movedFrom are the entities (by their names before) whose results a later
// close would no longer find under the same names: one renamed or removed,
// one holding a block renamed or removed, and those a product put in
// another block leaves and joins. A name changed and changed back is no
// change.
func (mm *mappingModel) movedFrom(before, after docSet, edits []entityEdit) []string {
	found := map[string]bool{}
	// follow is where the edits leave a name, "" for one removed.
	follow := func(name, kind string) string {
		if out := renamed([]string{name}, edits, kind); len(out) == 1 {
			return out[0]
		}
		return ""
	}
	was := map[string]string{} // an entity's name before, by its name now
	for _, e := range before.entityNames() {
		if now := follow(e, "entity"); now != e {
			found[e] = true
			was[now] = e
		} else {
			was[e] = e
		}
	}
	for _, b := range before.list("blocks") {
		if name := str(b["name"]); follow(name, "block") != name {
			found[before.entityOf(b)] = true
		}
	}
	// A product's entity and block, "" for one in none; new sales with no
	// block of their own are with their product.
	place := func(d docSet, l projection.Line) (entity, block string) {
		b := d.blockListing(l.Name)
		if b == nil && l.NewSalesOf != "" {
			b = d.blockListing(l.NewSalesOf)
		}
		if b != nil {
			return d.entityOf(b), str(b["name"])
		}
		if ents := d.entityNames(); len(ents) == 1 {
			return ents[0], projection.DefaultBlock
		}
		return "", ""
	}
	for _, l := range mm.lines {
		if _, ok := mm.readOnly[rowKey(mapProduct, l.Name)]; ok {
			continue // a deal's block: not placed here
		}
		entity, block := place(before, l)
		if entity == "" {
			continue
		}
		if e, b := place(after, l); e != follow(entity, "entity") || b != follow(block, "block") {
			// The entity it left, and the one whose block takes its
			// contracts issued since (one added now has no close).
			found[entity] = true
			if from := was[e]; from != "" {
				found[from] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// signedCloseWarning says which valuations of the entities have a signed
// close, and what their next one does where the names, or the block a
// product is in, differ from it: on every basis a name the signed close does
// not have leaves its analysis of change unavailable, which stops sign-off,
// and IFRS 17 also starts new groups. Off IFRS 17 a product in another block,
// or two blocks' names swapped, does not stop it: the opening balances stay
// under the names they had, and the difference is a change no rung makes. It
// is said of any change to them, one that puts them back as they were at that
// close too, so its words are true of both. "" for none. The save is not
// refused.
func (s *Server) signedCloseWarning(model string, entities []string) string {
	if len(entities) == 0 {
		return ""
	}
	_, vals, err := s.modelValuations(model)
	if err != nil {
		return ""
	}
	var names, ifrs17 []string // the valuations: every other basis, and IFRS 17
	for _, v := range vals {
		// As its page reads it: a file a run refuses for something the page
		// puts right still has its signed closes.
		setup, _, err := reporting.ReadSetup(yamlx.Resolve(filepath.Dir(model), v.File), v.Name)
		if err != nil {
			continue // its own page says why
		}
		covers := setup.Scope[setup.Regime].Entities // nil for every one
		if covers != nil && !slices.ContainsFunc(entities, func(e string) bool { return slices.Contains(covers, e) }) {
			continue
		}
		idx, err := period.Scan(setup.Periods)
		if err == nil && slices.ContainsFunc(idx.Periods, func(e period.Entry) bool { return e.Signed != "" }) {
			if setup.Regime == "ifrs17" {
				ifrs17 = append(ifrs17, v.Name)
			} else {
				names = append(names, v.Name)
			}
		}
	}
	return strings.TrimSpace(signedCloseText(ifrs17, "Where a name, or the block a product is in, differs from the signed close, contracts issued since then may go in groups of their own, and the next close may not be possible to sign.") +
		" " + signedCloseText(names, "Where a name differs from the signed close, the next close may not be possible to sign. Where a product is in a different block, its opening balance stays with the block it was in."))
}

// signedCloseText is the warning for the valuations names, "" for none; then
// is what their next close does.
func signedCloseText(names []string, then string) string {
	have := fmt.Sprintf("Valuations %s have signed closes.", joinWords(names))
	switch len(names) {
	case 0:
		return ""
	case 1:
		have = fmt.Sprintf("Valuation %s has a signed close.", names[0])
	}
	return have + " The next close finds the signed one's results by entity and block. " + then + " Check that they match before the next close."
}
