package gui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// textForNumber is the loader's refusal of text where a number goes
// (yamlx.KeyTypeError), found by its words: over a base the decode keeps
// an error's text, not its type.
var textForNumber = regexp.MustCompile(`(\S+) takes (?:a|a whole) number, not "(.*)"$`)

// refusedText are the texts a save would leave where a number goes in a
// list or block it changed (a survival benefit's share of 20%, a point of
// surrenders by moneyness): after is the loader's check of what the save
// wrote, was that of the file as it was, before and text the two files.
// The run refuses the file for such text, so the save is put back, as a
// table's is, rather than said saved. Text in a field the save left alone
// is not the save's; nil when there is none.
func refusedText(before, text []byte, was, after error) error {
	of := func(err error) (keys, texts []string) {
		for _, m := range splitErr(err) {
			for _, l := range strings.Split(m, "\n") {
				if g := textForNumber.FindStringSubmatch(strings.TrimSpace(l)); g != nil {
					keys, texts = append(keys, g[1]), append(texts, g[2])
				}
			}
		}
		return keys, texts
	}
	keys, texts := of(after)
	if len(keys) == 0 {
		return nil
	}
	held := map[string]bool{}
	hadKeys, hadTexts := of(was)
	for i, k := range hadKeys {
		held[k+"\n"+hadTexts[i]] = true
	}
	old, now := parsedDoc(before), parsedDoc(text)
	var out []error
	for i, key := range keys {
		f, ok := fieldOfPath(key)
		if !ok || f.Kind != kindVItemList {
			continue // every other kind is refused as it is written (emitValue)
		}
		a, _ := lookup(old, f.Key)
		b, _ := lookup(now, f.Key)
		if sameValue(a, b) {
			continue
		}
		where := f.Label
		if name := itemKeyName(f, strings.TrimPrefix(key, f.Key)); name != "" {
			where += ", " + name
		}
		why := "is not a number"
		if held[key+"\n"+texts[i]] {
			why += ": the file already held it"
		}
		out = append(out, fmt.Errorf("%s: “%s” %s. Correct it, then save again.", where, texts[i], why))
	}
	return errors.Join(out...)
}

// itemKeyName is the label of the key at path (dotted, as an error names
// it: without list indexes, a rule's value step kept) in list field f's
// items: the outermost one the items' table names, "" for none.
func itemKeyName(f assumptionField, path string) string {
	parts := strings.Split(strings.Trim(path, "."), ".")
	if len(parts) > 1 && parts[0] == "value" {
		parts = parts[1:] // a rule's
	}
	for n := 1; n <= len(parts); n++ {
		if m, ok := liabilityItemMeta[listKey(f.Key)+"[]."+strings.Join(parts[:n], ".")]; ok && m.Name != "" {
			return m.Name
		}
	}
	return ""
}
