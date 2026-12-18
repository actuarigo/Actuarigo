package gui

import (
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A feature switched off over a base is written as its block set to ~
// (dividends: {interest_adjustment: ~}): the block removed from the base.
// Every key under it is the file's own, at none. The readers read such a
// key as nil (the feature's none), still the file's own; a save keeps the
// ~ only while the page leaves every key of the block at none. A save that
// gives one of its keys a value removes the ~ first, then writes the keys
// it sets (on a sensitivity, those that differ from the base: the others
// are inherited, as the page shows them). A save that sets none of its
// keys (Base) removes the ~: the block is the base's again. A feature the
// base does not set is never written as ~: switched off, its keys leave
// the file (inherited). Switched on again (the ~ removed), a key of the
// block the page leaves out that the base sets is written as key: ~, so
// none of the base's block comes back hidden.

// offAbove is the block above a dotted key that a file sets to ~: its
// dotted key, "" when no block above the key is ~ (the key itself set to ~
// is a key blanked on purpose, not a block switched off).
func offAbove(doc map[string]any, key string) string {
	parts := strings.Split(key, ".")
	if n := offDepth(doc, parts); n > 0 && n < len(parts) {
		return strings.Join(parts[:n], ".")
	}
	return ""
}

// offAt reports whether a file sets a dotted key, or a block above it, to
// ~: the key is the file's own, at none.
func offAt(doc map[string]any, key string) bool {
	return offDepth(doc, strings.Split(key, ".")) > 0
}

// offDepth is how many of parts lead to the first ~ on their path in doc
// (0: none).
func offDepth(doc map[string]any, parts []string) int {
	var cur any = doc
	for i, part := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return 0
		}
		v, ok := m[part]
		if !ok {
			return 0
		}
		if v == nil {
			return i + 1
		}
		cur = v
	}
	return 0
}

// offBlocks are a save's blocks the file on disk sets to ~, each with its
// keys, and what the save does with each: kept (still ~) or not (the ~
// removed).
type offBlocks struct {
	of      map[string]string // a key's block, by key
	kept    map[string]bool   // by block: true kept, false removed
	implied map[string]bool   // keys blanked only as their block's none, in a block removed
}

// offBlocksOf reads the blocks raw sets to ~ above any of keys, and
// whether req keeps each: every key of the block is set (or blanked) at
// none, with no operator. A block req does not keep goes whole: a key of
// it blanked (as the page opens every key of a block set to ~) is only its
// none, left out with the block. A key req switches off on its own (set
// at none, not blanked) stays off.
func offBlocksOf(raw []byte, keys []string, req docReq) offBlocks {
	b := offBlocks{of: map[string]string{}, kept: map[string]bool{}, implied: map[string]bool{}}
	doc := parsedDoc(raw)
	set, blanked := setOf(req.Overrides), setOf(req.Blanked)
	for _, k := range keys {
		g := offAbove(doc, k)
		if g == "" {
			continue
		}
		b.of[k] = g
		if _, ok := b.kept[g]; !ok {
			b.kept[g] = true
		}
		_, op := req.Operators[k]
		if !set[k] && !blanked[k] || op && set[k] || !blanked[k] && !blankValue(req.Values[k]) {
			b.kept[g] = false
		}
	}
	for k, g := range b.of {
		if !b.kept[g] && blanked[k] {
			b.implied[k] = true
		}
	}
	return b
}

// keptOff reports whether key is under a block the save keeps ~.
func (b offBlocks) keptOff(key string) bool {
	g, ok := b.of[key]
	return ok && b.kept[g]
}

// reopened reports whether key is under a block the save removes.
func (b offBlocks) reopened(key string) bool {
	g, ok := b.of[key]
	return ok && !b.kept[g]
}

// reopen is raw with the ~ of each block the save does not keep removed.
func (b offBlocks) reopen(raw []byte) ([]byte, error) {
	var p *yamlx.Patch
	for g, kept := range b.kept {
		if kept {
			continue
		}
		if p == nil {
			var err error
			if p, err = yamlx.NewPatch(raw); err != nil {
				return nil, err
			}
		}
		if err := p.Delete(g); err != nil {
			return nil, err
		}
	}
	if p == nil {
		return raw, nil
	}
	out := p.Bytes()
	if len(raw) > 0 && raw[len(raw)-1] == '\n' && (len(out) == 0 || out[len(out)-1] != '\n') {
		out = append(out, '\n')
	}
	return out, nil
}

// inherited reports whether a file's base sets a dotted key (to anything
// but ~), so that switching its block off in the file is written as
// block: ~. A base that could not be read counts as setting it (the ~ is
// written).
func inherited(base *yamlx.Node, key string) bool {
	if base == nil {
		return true
	}
	n := base.At(key)
	return n != nil && n.Kind != yamlx.NullNode
}
