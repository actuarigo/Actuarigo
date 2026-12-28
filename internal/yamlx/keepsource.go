package yamlx

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"
)

// Removed are the rows a save takes out of the before text's lists, by the
// list's key: their places, from 0. It tells one of several identical rows
// from the others, whose notes differ; with none, the first row's stays.
type Removed map[string][]int

// KeepSource gives proposed, the text a save would write over before, with
// the file's own text for everything the save leaves as it was, inside the
// lists and maps it changes as well as beside them: a changed value is
// written in place, and its neighbors keep their order, spelling and notes.
// What proposed says never changes; a field this cannot be done for stays
// as proposed.
func KeepSource(before, proposed []byte, removed Removed) []byte {
	if bytes.Equal(before, proposed) {
		return proposed
	}
	old, err := sequenceMap(before)
	if err != nil {
		return proposed
	}
	next, err := sequenceMap(proposed)
	if err != nil {
		return proposed
	}
	k := &sourceKeeper{before: before, now: proposed, equal: sourceComparison(before, proposed), removed: removed}
	k.walk("", old, next)
	if len(k.edits) == 0 {
		return proposed
	}
	if out := applySourceEdits(proposed, slices.Clone(k.edits)); sameYAML(out, proposed, nil) {
		return out
	}
	// One of them cannot be kept: each on its own.
	var kept []sourceEdit
	for _, e := range k.edits {
		if try := append(slices.Clone(kept), e); sameYAML(applySourceEdits(proposed, slices.Clone(try)), proposed, nil) {
			kept = append(kept, e)
		}
	}
	return applySourceEdits(proposed, kept)
}

type sourceKeeper struct {
	before, now []byte
	equal       func(a, b ast.Node) bool
	edits       []sourceEdit // of now
	removed     Removed
}

func (k *sourceKeeper) walk(parent string, a, b *ast.MappingNode) {
	for _, g := range b.Values {
		key := g.Key.GetToken().Value
		f := sequenceField(a, key)
		if f == nil || a.IsFlowStyle || b.IsFlowStyle || f.Key.GetToken().Position.Column != g.Key.GetToken().Position.Column {
			continue
		}
		if parent != "" {
			key = parent + "." + key
		}
		from := sourceOffset(k.before, f.Key.GetToken())
		to := sourceLineEnd(k.before, fieldEnd(k.before, f, false))
		var edits []sourceEdit
		if !k.equal(f.Value, g.Value) {
			m, isMap := f.Value.(*ast.MappingNode)
			n, isMap2 := g.Value.(*ast.MappingNode)
			_, isSeq := f.Value.(*ast.SequenceNode)
			_, isSeq2 := g.Value.(*ast.SequenceNode)
			switch {
			case isMap && isMap2 && !m.IsFlowStyle && !n.IsFlowStyle && !k.rewritten(f, g):
				k.walk(key, m, n)
				continue
			case (isMap && isMap2 && len(n.Values) > 0) || (isSeq && isSeq2 && valueKind(f.Value) == valueKind(g.Value)):
				// (Rules that became a list by year, or back, are another
				// value: written as the save has it.)
				var err error
				if edits, err = reconcileSourceField(k.before, k.now, f.Value, g.Value, k.removed[key], k.equal); err != nil {
					continue
				}
			case valueKind(f.Value) != "scalar" || scalarKind(valueKind(g.Value)) != "scalar":
				continue
			default:
				// A block written anew with one value changed: the note on
				// its line is still the value's.
				line := func(raw []byte, f *ast.MappingValueNode) string {
					_, end := sourceSpan(raw, f.Value)
					return string(raw[end:sourceLineEnd(raw, end)])
				}
				if noteAt(line(k.before, f)) < 0 || noteAt(line(k.now, g)) >= 0 {
					continue
				}
				s, e := sourceSpan(k.before, f.Value)
				edits = []sourceEdit{{s, e, renderedText(k.now, g.Value)}}
			}
		}
		for i := range edits {
			edits[i].start -= from
			edits[i].end -= from
		}
		text := strings.TrimRight(string(applySourceEdits(k.before[from:to], edits)), "\r\n")
		s, e := sourceOffset(k.now, g.Key.GetToken()), fieldEnd(k.now, g, false)
		if string(k.now[s:e]) != text {
			k.edits = append(k.edits, sourceEdit{s, e, text})
		}
	}
}

// rewritten reports whether proposed writes the block map f anew at g, not
// only the keys it changes: its keys in another order, or the lines between
// two that stay together not the file's, or the note on its own line gone.
func (k *sourceKeeper) rewritten(f, g *ast.MappingValueNode) bool {
	between := func(raw []byte, f *ast.MappingValueNode) ([]string, map[string]string) {
		var keys []string
		gaps := map[string]string{}
		at := sourceOffset(raw, f.Key.GetToken()) + len(f.Key.GetToken().Value)
		last := ""
		for _, v := range f.Value.(*ast.MappingNode).Values {
			key := v.Key.GetToken().Value
			gaps[last+"\x00"+key] = strings.ReplaceAll(string(raw[at:sourceOffset(raw, v.Key.GetToken())]), "\r", "")
			keys = append(keys, key)
			at, last = fieldEnd(raw, v, false), key
		}
		return keys, gaps
	}
	was, before := between(k.before, f)
	is, now := between(k.now, g)
	shared := func(keys, other []string) []string {
		return slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return !slices.Contains(other, key) })
	}
	head := func(raw []byte, f *ast.MappingValueNode) string {
		at := sourceOffset(raw, f.Key.GetToken())
		return strings.TrimSpace(string(raw[at:sourceLineEnd(raw, at)]))
	}
	if head(k.before, f) != head(k.now, g) || !slices.Equal(shared(was, is), shared(is, was)) {
		return true
	}
	for pair, gap := range before {
		if other, ok := now[pair]; ok && other != gap {
			return true
		}
	}
	return false
}

// reconcileSourceField is sourceReconcile of a field's value; a block list
// emptied is [] where it stood. gone are the rows taken out of a list.
func reconcileSourceField(raw, nextRaw []byte, a, b ast.Node, gone []int, equal func(a, b ast.Node) bool) ([]sourceEdit, error) {
	if emptiedBlockList(a, b) {
		return nil, fmt.Errorf("emptied")
	}
	if x, ok := a.(*ast.SequenceNode); ok {
		if y, ok := b.(*ast.SequenceNode); ok {
			return reconcileSourceSequence(raw, nextRaw, x, y, gone, equal)
		}
	}
	return sourceReconcile(raw, nextRaw, a, b, equal)
}

// rowOrigins are the rows of a that the named rows of b are, by position:
// the one of its name, or, where a name has moved in the same change (a row
// removed and another given its name, two names exchanged), the row it
// says the same as. taken are the names now on another row.
func rowOrigins(a, b *ast.SequenceNode, equal func(a, b ast.Node) bool) (from map[int]int, taken map[string]bool) {
	left, right := namedRows(a), namedRows(b)
	from, taken = map[int]int{}, map[string]bool{}
	changed := map[string]bool{}
	for name, j := range right {
		if i, ok := left[name]; ok && i >= 0 && j >= 0 {
			from[j] = i
			changed[name] = !equal(a.Values[i], b.Values[j])
		}
	}
	// alike counts the fields two rows share, names aside.
	alike := func(i, j int) (n int, all bool) {
		x, y := a.Values[i].(*ast.MappingNode), b.Values[j].(*ast.MappingNode)
		for _, f := range x.Values {
			k := f.Key.GetToken().Value
			if g := sequenceField(y, k); k != "name" && g != nil && equal(f.Value, g.Value) {
				n++
			}
		}
		return n, n > 0 && len(x.Values) == len(y.Values) && n == len(x.Values)-1
	}
	type move struct{ to, from int }
	var moves []move
	for name, j := range right {
		if !changed[name] {
			continue
		}
		best, _ := alike(from[j], j)
		at, tie := -1, false
		for other, i := range left {
			_, stays := right[other]
			if i < 0 || other == name || stays && !changed[other] {
				continue
			}
			switch n, all := alike(i, j); {
			case n > best || all && n == best && at < 0 && !stays:
				best, at, tie = n, i, false
			case n == best && at >= 0:
				tie = true
			}
		}
		if at >= 0 {
			taken[name] = true
			if !tie {
				moves = append(moves, move{j, at})
			}
			delete(from, j)
		}
	}
	used := map[int]int{}
	for _, m := range moves {
		used[m.from]++
	}
	for _, i := range from {
		used[i]++
	}
	for _, m := range moves {
		if used[m.from] == 1 {
			from[m.to] = m.from
		}
	}
	return from, taken
}

// repeatedRows pairs the rows both lists have in the same words: in order,
// and where b has fewer of one, those that keep b's order; free tells the
// rows still to pair, and gone those the save took out. Of copies with
// notes of their own whose order does not tell them apart the first stays.
func repeatedRows(raw []byte, a, b *ast.SequenceNode, freeA, freeB func(int) bool, gone []int, equal func(x, y ast.Node) bool) map[int]int {
	n, m := len(a.Values), len(b.Values)
	same := func(i, j int) bool { return freeA(i) && freeB(j) && equal(a.Values[i], b.Values[j]) }
	pairs := map[int]int{}
	used := map[int]bool{}
	pair := func(i, j int) { pairs[j], used[i] = i, true }
	// The rows that agree at each end, then the longest run in order
	// between them.
	lo := 0
	for lo < n && lo < m && same(lo, lo) {
		pair(lo, lo)
		lo++
	}
	hiA, hiB := n, m
	for hiA > lo && hiB > lo && same(hiA-1, hiB-1) {
		hiA, hiB = hiA-1, hiB-1
		pair(hiA, hiB)
	}
	rows, cols := hiA-lo, hiB-lo
	if rows*cols > MaxRowPairs {
		// Too many to compare each with each: in order, a few rows apart.
		at := lo
		for j := lo; j < hiB; j++ {
			for i := at; i < min(at+64, hiA); i++ {
				if same(i, j) {
					pair(i, j)
					at = i + 1
					break
				}
			}
		}
		return pairs
	}
	alike := make([]bool, rows*cols)
	for i := range rows {
		for j := range cols {
			alike[i*cols+j] = same(lo+i, lo+j)
		}
	}
	length := make([]int32, (rows+1)*(cols+1))
	run := func(i, j int) *int32 { return &length[i*(cols+1)+j] }
	for i := rows - 1; i >= 0; i-- {
		for j := cols - 1; j >= 0; j-- {
			*run(i, j) = max(*run(i+1, j), *run(i, j+1))
			if alike[i*cols+j] {
				*run(i, j) = max(*run(i, j), *run(i+1, j+1)+1)
			}
		}
	}
	for i, j := 0, 0; i < rows && j < cols; {
		switch {
		case alike[i*cols+j] && *run(i, j) == *run(i+1, j+1)+1:
			pair(lo+i, lo+j)
			i, j = i+1, j+1
		case *run(i, j) == *run(i+1, j):
			i++
		default:
			j++
		}
	}
	for j := range cols { // moved rows
		if _, ok := pairs[lo+j]; ok {
			continue
		}
		for i := range rows {
			if alike[i*cols+j] && !used[lo+i] {
				pair(lo+i, lo+j)
				break
			}
		}
	}
	// A copy left over beside its twins: the row the save took out is the
	// one that goes; else one with a note stays, the first of several.
	at := map[int]int{}
	for j, i := range pairs {
		at[i] = j
	}
	notes := map[int]string{}
	note := func(i int) string {
		if _, ok := notes[i]; !ok {
			notes[i] = rowNotes(raw, a, i)
		}
		return notes[i]
	}
	better := func(k, i int) bool {
		if x, y := slices.Contains(gone, k), slices.Contains(gone, i); x != y {
			return y
		}
		x, y := note(k), note(i)
		return x != y && (y == "" || x != "" && k < i)
	}
	for k := range n {
		if used[k] || !freeA(k) {
			continue
		}
		worst := -1
		for _, d := range []int{-1, 1} {
			for i := k + d; i >= 0 && i < n; i += d {
				if j, ok := at[i]; ok {
					if !equal(a.Values[k], b.Values[j]) {
						break
					}
					if worst < 0 || better(worst, i) {
						worst = i
					}
				} else if freeA(i) && sourceInline(a.Values[i]) != sourceInline(a.Values[k]) || !freeA(i) {
					break
				}
			}
		}
		if worst >= 0 && better(k, worst) {
			j := at[worst]
			delete(at, worst)
			used[worst] = false
			at[k] = j
			pair(k, j)
		}
	}
	return pairs
}

// rowNotes are the notes of a list's row: the comment lines above it and
// those on its own lines.
func rowNotes(raw []byte, a *ast.SequenceNode, i int) string {
	if a.IsFlowStyle {
		return ""
	}
	start := sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
	_, end := sourceSpan(raw, a.Values[i])
	above := start
	for above > 0 {
		at := sourceLineStart(raw, above-1)
		if !blankOrComment(string(raw[at : above-1])) {
			break
		}
		above = at
	}
	var notes []string
	for _, l := range strings.Split(string(raw[above:sourceLineEnd(raw, end)]), "\n") {
		if at := noteAt(l); at >= 0 {
			notes = append(notes, strings.TrimSpace(l[at:]))
		}
	}
	return strings.Join(notes, "\n")
}
