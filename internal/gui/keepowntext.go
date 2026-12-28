package gui

import (
	"bytes"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// patchedRunFile is a run file's new text (whole, runner.RunFileText) as a
// patch of the file at path, raw: the settings that changed alone are
// written. A file that does not read, or a patch that would not read as
// whole does, gives whole.
func patchedRunFile(path string, raw, whole []byte) []byte {
	read := func(text []byte) ([]byte, bool) {
		var rf runner.RunFile
		if _, err := yamlx.Parse(text, path, &rf); err != nil {
			return nil, false
		}
		out, err := runner.RunFileText(path, rf)
		return out, err == nil
	}
	from, ok := read(raw)
	if !ok {
		return whole
	}
	text, ok := patchChanges(raw, from, whole)
	if !ok {
		return whole
	}
	if now, ok := read(text); !ok || !bytes.Equal(now, whole) {
		return whole
	}
	return text
}

// patchedOnto is whole, the text a save writes from nothing (an
// every-product file, a template, the list of sensitivities), as a patch of
// raw, the file it replaces: only what differs is written, so the file keeps
// its own header, notes, order and spelling. Where that would not say
// exactly what whole says, it is whole.
func patchedOnto(raw, whole []byte) (text []byte, patched bool) {
	if text, ok := patchChanges(raw, raw, whole); ok && sameDocument(text, whole) {
		return text, true
	}
	return whole, false
}

// patchChanges writes into raw the keys whose values differ between two
// texts, from and whole; the caller checks what the result says.
func patchChanges(raw, from, whole []byte) (text []byte, ok bool) {
	was := parsedDoc(from)
	var is yaml.MapSlice
	if yamlx.Unmarshal(whole, &is, yaml.UseOrderedMap()) != nil {
		return nil, false
	}
	if _, versioned := was[yamlx.FormatVersionKey]; versioned && len(was) == 1 {
		// A file just made, no settings yet: what the save writes, below.
		if _, body, ok := strings.Cut(string(whole), "\n"+yamlx.FormatVersionKey+":"); ok {
			_, body, _ = strings.Cut(body, "\n")
			if strings.TrimSpace(body) == "" {
				return raw, true
			}
			return []byte(strings.TrimRight(string(raw), " \r\n") + "\n\n" + strings.TrimLeft(body, "\n")), true
		}
	}
	p, err := yamlx.NewPatch(raw)
	if err != nil {
		return nil, false
	}
	var write func(parent string, was map[string]any, is yaml.MapSlice) error
	write = func(parent string, was map[string]any, is yaml.MapSlice) error {
		kept := map[string]bool{}
		var before []string
		for _, it := range is {
			name, _ := it.Key.(string)
			key := parent + name
			kept[name] = true
			old, has := was[name]
			oldMap, wasMap := old.(map[string]any)
			newMap, isMap := it.Value.(yaml.MapSlice)
			switch {
			case has && sameValue(jsonRound(plain(old)), jsonRound(plain(it.Value))):
			case wasMap && isMap && len(oldMap) > 0 && len(newMap) > 0:
				if err := write(key+".", oldMap, newMap); err != nil {
					return err
				}
			default:
				value, err := entryValue(whole, key, it.Value)
				if err != nil {
					return err
				}
				if err := p.Set(key, func(ind string) string { return strings.ReplaceAll(value, "\n", "\n"+ind) }, before); err != nil {
					return err
				}
			}
			before = append(before, key)
		}
		for _, name := range slices.Sorted(maps.Keys(was)) {
			if !kept[name] && p.Has(parent+name) {
				if err := p.Delete(parent + name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if write("", was, is) != nil {
		return nil, false
	}
	text = p.Bytes()
	if len(text) > 0 && text[len(text)-1] != '\n' {
		text = append(text, '\n')
	}
	return yamlx.KeepSource(raw, text, nil), true
}

// entryValue is the text after a key's colon in raw, dedented to the key's
// own column; in a block written on one line, v on one line.
func entryValue(raw []byte, key string, v any) (string, error) {
	text, ok, err := yamlx.EntryText(raw, key)
	if err != nil || !ok {
		return " " + flowOrdered(v), nil
	}
	lines := strings.Split(text, "\n")
	for len(lines) > 1 && (strings.TrimSpace(lines[0]) == "" || strings.HasPrefix(strings.TrimSpace(lines[0]), "#")) {
		lines = lines[1:]
	}
	_, value, _ := strings.Cut(strings.Join(lines, "\n"), ":")
	return strings.TrimRight(value, " \n"), nil
}
