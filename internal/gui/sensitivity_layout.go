package gui

// sensitivity_layout.go: the page of an every-product sensitivity file
// (SN2b §1.5): the union of the run's products' layouts, merged by
// section id in the ordering rule's order (sectionInfo, TestSectionOrder).
// A group or a row appears once; a row only some products take says which
// (its Takers, the row's tooltip: "fda, ul; not term"); a section no
// product has is left out, and so are Policies and Reinsurance (a
// sensitivity changes assumptions, not the in-force file or the treaty
// file's link). A section's title is the first product's in the run's
// order when they all title it alike (an FDA's alone, Surrenders), else
// the title a product page shows for the section by default (sectionInfo:
// Lapse, decided in SN2b).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
)

// everyLine is a line of the run, as the union reads it.
type everyLine struct{ Name, Product string }

// everyLayout is the union of the lines' products' layouts.
func everyLayout(lines []everyLine) *pageLayout {
	out := &pageLayout{}
	byID := map[string]*layoutSection{}
	var order []string
	// takers are the lines whose product's layout draws a key.
	takers := map[string][]string{}
	seenProduct := map[string]bool{}
	titles := map[string]map[string]bool{}
	for _, l := range lines {
		lay := layoutFor(l.Product)
		if lay == nil {
			continue
		}
		// A sensitivity's own groups (layout_sensitivity.go): drawn on its
		// pages only.
		lay = withSensitivity(lay, l.Product)
		lay.walk(func(it layoutItem, _ string) {
			if it.Key != "" && it.Kind == itemField && !slices.Contains(takers[it.Key], l.Name) {
				takers[it.Key] = append(takers[it.Key], l.Name)
			}
		})
		if seenProduct[l.Product] {
			continue
		}
		seenProduct[l.Product] = true
		cp := copyLayout(lay)
		// What the union already draws: a field placed elsewhere by an
		// earlier product is not drawn again (one row a key).
		placed := map[string]bool{}
		for _, sec := range out.Sections {
			for _, b := range sec.Blocks {
				markPlaced(b.Items, placed)
			}
		}
		for _, sec := range byID {
			for _, b := range sec.Blocks {
				markPlaced(b.Items, placed)
			}
		}
		for _, h := range cp.Header {
			if !slices.ContainsFunc(out.Header, func(x layoutItem) bool { return itemID(x) == itemID(h) }) {
				out.Header = append(out.Header, h)
			}
		}
		for _, sec := range cp.Sections {
			if notInSensitivity(sec.ID) {
				continue
			}
			if titles[sec.ID] == nil {
				titles[sec.ID] = map[string]bool{}
			}
			titles[sec.ID][sec.Title] = true
			have, ok := byID[sec.ID]
			sec.Blocks = pruneBlocks(sec.Blocks, have, placed)
			if !ok {
				s := sec
				byID[sec.ID] = &s
				order = append(order, sec.ID)
				continue
			}
			have.Blocks = mergeBlocks(have.Blocks, sec.Blocks, placed)
			if have.Switch == "" {
				have.Switch = sec.Switch
			}
			have.Listed = have.Listed || sec.Listed
		}
	}
	rank := map[string]int{}
	for i, s := range sectionInfo {
		rank[s.ID] = i
	}
	slices.SortStableFunc(order, func(a, b string) int { return rank[a] - rank[b] })
	for _, id := range order {
		sec := *byID[id]
		if len(titles[id]) > 1 {
			for _, s := range sectionInfo {
				if s.ID == id {
					sec.Title = s.Title
				}
			}
		}
		out.Sections = append(out.Sections, sec)
	}
	// The rows only some lines take say which, in the run's order.
	all := make([]string, 0, len(lines))
	for _, l := range lines {
		all = append(all, l.Name)
	}
	var mark func(items []layoutItem)
	mark = func(items []layoutItem) {
		for i := range items {
			if k := items[i].Key; k != "" && items[i].Kind == itemField {
				items[i].Takers = takersText(takers[k], all)
			}
			mark(items[i].Items)
		}
	}
	for si := range out.Sections {
		for bi := range out.Sections[si].Blocks {
			mark(out.Sections[si].Blocks[bi].Items)
		}
	}
	mark(out.Header)
	return out
}

// takersText is a row's tooltip on the every-product page when not every
// line takes it: "fda, ul; not term"; "" when every one does.
func takersText(take, all []string) string {
	if len(take) == len(all) {
		return ""
	}
	var not []string
	for _, n := range all {
		if !slices.Contains(take, n) {
			not = append(not, n)
		}
	}
	return strings.Join(take, ", ") + "; not " + strings.Join(not, ", ")
}

// copyLayout is a deep copy of a layout (the layouts are shared).
func copyLayout(l *pageLayout) *pageLayout {
	raw, _ := json.Marshal(l)
	var out pageLayout
	_ = json.Unmarshal(raw, &out)
	return &out
}

// blockID is what makes two products' blocks one group: its heading and
// sub-page (and table widget).
func blockID(b layoutBlock) string {
	id := b.Heading + "|" + b.Sub + "|" + b.Title + "|" + b.TableOf
	if b.Table != nil {
		id += "|" + b.Table.Widget
	}
	return id
}

// itemID is what makes two products' items one row.
func itemID(it layoutItem) string {
	return it.Kind + "|" + it.Key + "|" + it.Feature + "|" + it.Sub
}

// markPlaced records the field keys items draw.
func markPlaced(items []layoutItem, placed map[string]bool) {
	for _, it := range items {
		if it.Kind == itemField && it.Key != "" {
			placed[it.Key] = true
		}
		markPlaced(it.Items, placed)
	}
}

// pruneBlocks drops from a product's blocks the field rows the union
// already draws in another group (have: the union's section, nil when it
// has none yet); a group left with nothing to draw goes.
func pruneBlocks(bs []layoutBlock, have *layoutSection, placed map[string]bool) []layoutBlock {
	var out []layoutBlock
	for _, b := range bs {
		same := have != nil && slices.ContainsFunc(have.Blocks, func(x layoutBlock) bool { return blockID(x) == blockID(b) })
		if same {
			// A group both have merges row by row (mergeItems).
			out = append(out, b)
			continue
		}
		had := hasField(b.Items)
		b.Items = pruneItems(b.Items, placed)
		if had && !hasField(b.Items) {
			continue // every row it drew is drawn in another group
		}
		out = append(out, b)
	}
	return out
}

// pruneItems drops the field rows placed already.
func pruneItems(items []layoutItem, placed map[string]bool) []layoutItem {
	var out []layoutItem
	for _, it := range items {
		if it.Kind == itemField && placed[it.Key] {
			continue
		}
		if it.Kind == itemFeature {
			had := hasField(it.Items)
			it.Items = pruneItems(it.Items, placed)
			if had && !hasField(it.Items) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// hasField reports whether items draw a field.
func hasField(items []layoutItem) bool {
	for _, it := range items {
		if it.Kind == itemField || hasField(it.Items) {
			return true
		}
	}
	return false
}

// mergeBlocks adds to have the blocks of more it lacks, each where it
// comes in more's order (after the last block both hold), and the items a
// shared block lacks.
func mergeBlocks(have, more []layoutBlock, placed map[string]bool) []layoutBlock {
	at := -1
	for _, b := range more {
		i := slices.IndexFunc(have, func(x layoutBlock) bool { return blockID(x) == blockID(b) })
		if i >= 0 {
			have[i].Items = mergeItems(have[i].Items, b.Items, placed)
			at = i
			continue
		}
		have = slices.Insert(have, at+1, b)
		at++
	}
	return have
}

// mergeItems adds to have the items of more it lacks, in more's order; a
// feature's chunk held by both merges its items.
func mergeItems(have, more []layoutItem, placed map[string]bool) []layoutItem {
	at := -1
	for _, it := range more {
		i := slices.IndexFunc(have, func(x layoutItem) bool { return itemID(x) == itemID(it) })
		if i < 0 && it.Kind == itemField && placed[it.Key] {
			continue
		}
		if i < 0 && it.Kind == itemFeature {
			had := hasField(it.Items)
			if it.Items = pruneItems(it.Items, placed); had && !hasField(it.Items) {
				continue
			}
		}
		if i >= 0 {
			if it.Kind == itemFeature {
				have[i].Items = mergeItems(have[i].Items, it.Items, placed)
			}
			at = i
			continue
		}
		have = slices.Insert(have, at+1, it)
		at++
	}
	return have
}

// everyProductLayout serves GET /api/layout/every: the run's every-product
// page (everyLayout over the run's lines); with ?line=, one product's
// sensitivity page (everyLayout over that line: its layout with the
// sensitivity's own groups, layout_sensitivity.go).
func (s *Server) everyProductLayout(r *http.Request) (any, error) {
	_, ctx, err := s.sensContext()
	if err != nil {
		return nil, err
	}
	one := r.URL.Query().Get("line")
	lines := make([]everyLine, 0, len(ctx.Lines))
	for _, l := range ctx.Lines {
		if one == "" || l.Name == one {
			lines = append(lines, everyLine{l.Name, l.Product})
		}
	}
	if one != "" && len(lines) == 0 {
		return nil, fmt.Errorf("the model has no product %s", one)
	}
	lay := everyLayout(lines)
	// The industry table picked by name (layout_sensitivity.go).
	withShippedPicks(lay, s.files(), filepath.Dir(s.prefs.RunFile))
	return map[string]any{"layout": lay}, nil
}

// notInSensitivity: the product page's sections a sensitivity does not
// have: Policies, Current balances (in-force data, CB1) and Reinsurance
// (web/pages/sensproduct.js NOT_SECTIONS).
func notInSensitivity(id string) bool {
	return id == secPolicies || id == secBalances || id == secReinsurance
}
