package gui

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// statementsFiles are the financial statements files the model's
// projections, sensitivities and valuations read, each with the files it
// extends.
func (s *Server) statementsFiles(setups []string) []string {
	found := map[string]bool{}
	add := func(from, p string) {
		if p != "" && p != "none" {
			chainInto(found, s.files(), resolve(filepath.Dir(from), p))
		}
	}
	list := s.projections()
	for _, pr := range list.Projections {
		if rf, ok := readRunFileWith(s.files(), pr.RunFile); ok {
			add(pr.RunFile, rf.Financials)
		}
	}
	for _, f := range s.sensFilesOf(list) {
		for _, x := range readSensitivityForms(f) {
			add(f, x.Financials)
		}
	}
	for _, setup := range setups {
		// Its own, or the one it takes from a file it extends.
		p, from := chainSource(s.files(), projectionChain(s.files(), setup), "financials", "")
		add(from, p)
	}
	return slices.Sorted(maps.Keys(found))
}

// surplusEdits follows an entity's rename or removal into the initial
// surplus the statements files give by entity (initial_surplus: {entity:
// amount}): a run is refused on an entity the model does not have. dropped
// are the removed entities that had an amount, with it: "B (200)", each
// amount once where files give different ones: "B (200 and 300)".
func (s *Server) surplusEdits(edits []entityEdit, setups []string) (changes []yamlx.FileChange, dropped []string, err error) {
	const key = "initial_surplus"
	var lost []string              // the removed entities with an amount, in order
	given := map[string][]string{} // each one's amounts
	for _, path := range s.statementsFiles(setups) {
		raw, exists, err := readDoc(s.files(), path)
		if err != nil {
			return nil, nil, err
		}
		if !exists {
			continue
		}
		amounts, ok := parsedDoc(raw)[key].(map[string]any)
		if !ok {
			continue // one number, or none
		}
		next, changed := map[string]any{}, false
		var moves []yamlx.Move
		var gone []string
		for _, name := range slices.Sorted(maps.Keys(amounts)) {
			final := renamed([]string{name}, edits, "entity")
			switch {
			case len(final) == 0:
				changed, gone = true, append(gone, name)
				if !slices.Contains(lost, name) {
					lost = append(lost, name)
				}
				if x := surplusWord(amounts[name]); x != "" && !slices.Contains(given[name], x) {
					given[name] = append(given[name], x)
				}
				continue
			case final[0] != name:
				changed, moves = true, append(moves, yamlx.Move{From: key + "." + name, To: key + "." + final[0]})
			}
			next[final[0]] = amounts[name]
		}
		if !changed {
			continue
		}
		// With no entity left the key goes, but not where a file under this
		// one gives the company one number: that number is another surplus,
		// never read while this file gave its own.
		if len(next) == 0 && s.surplusUnder(path, key) {
			next = nil
		}
		text, err := surplusText(raw, key, gone, moves, next)
		if err != nil {
			return nil, nil, err
		}
		changes = append(changes, yamlx.FileChange{Path: path, Data: text})
	}
	for _, name := range lost {
		if len(given[name]) > 0 {
			name += " (" + joinWords(given[name]) + ")"
		}
		dropped = append(dropped, name)
	}
	return changes, dropped, nil
}

// surplusWord is an amount as a sentence writes it, "" for a blank.
func surplusWord(v any) string {
	if v == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(v))
	if x, err := yamlx.ParseFinite(text); err == nil {
		return amountText(x)
	}
	return text
}

// surplusUnder reports whether the nearest file the one at path extends
// that gives key gives it as one number, not by entity.
func (s *Server) surplusUnder(path, key string) bool {
	for _, base := range projectionChain(s.files(), path)[1:] {
		raw, exists, err := readDoc(s.files(), base)
		if err != nil || !exists {
			return false
		}
		if v, given := parsedDoc(raw)[key]; given && v != nil {
			_, byEntity := v.(map[string]any)
			return !byEntity
		}
	}
	return false
}

// surplusText is the file with the entities gone taken out of the map at
// key and moves made; where the text cannot be moved name by name (two
// names swapped), the map is written again as next. A nil next writes 0.
// Windows line endings are kept.
func surplusText(raw []byte, key string, gone []string, moves []yamlx.Move, next map[string]any) ([]byte, error) {
	if bytes.Contains(raw, []byte("\r\n")) {
		text, err := surplusText(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), key, gone, moves, next)
		return bytes.ReplaceAll(text, []byte("\n"), []byte("\r\n")), err
	}
	patch, err := yamlx.NewPatch(raw)
	if err != nil {
		return nil, err
	}
	if next == nil {
		if err := patch.Set(key, func(string) string { return " 0" }, nil); err != nil {
			return nil, err
		}
		return patch.Bytes(), nil
	}
	for _, name := range gone {
		if err := patch.Delete(key + "." + name); err != nil {
			return nil, err
		}
	}
	text := patch.Bytes()
	if len(moves) == 0 {
		return text, nil
	}
	if moved, _, err := yamlx.RewriteMoves(text, moves); err == nil {
		if got, _ := parsedDoc(moved)[key].(map[string]any); maps.EqualFunc(got, next, func(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
			return moved, nil
		}
	}
	if err := patch.Set(key, func(string) string { return " " + flow(next) }, nil); err != nil {
		return nil, err
	}
	return patch.Bytes(), nil
}
