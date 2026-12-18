package gui

// A holdings format's field given by rules or a table (walk finding 97):
// the engine names the field and the holding keys its rules read by their
// keys ("<format>.yaml: fields.rating: its rules read sector, …"); a page
// says them by the labels the class pages give them (Rating, Sector,
// Statement schedule, Amount is). The record the format reads says which
// page's labels: the same field is Par amount on bonds and Current face on
// a structured class.

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
)

var (
	// holdingsFieldMessage is a holdings format's message about one of its
	// fields: the format's path, the field, then the reason (after ": ", or
	// a table's place, "fields.par par.csv line 2 (grp G1): ...").
	// The path may hold spaces (a model folder named "My Models"): it is
	// the longest text before the field, starting the message or after a
	// ": ", that names a holdings format (holdingsFieldWords).
	holdingsFieldMessage = regexp.MustCompile(`\.ya?ml: fields\.([a-z][a-z0-9_]*)\b:? *`)
	rulesReadItself      = regexp.MustCompile(`^its rules read ([a-z][a-z0-9_]*) itself`)
	rulesReadUnknown     = regexp.MustCompile(`^its rules read ([a-z][a-z0-9_]*), which is not `)
	rulesReadBack        = regexp.MustCompile(`^its rules read ([a-z][a-z0-9_]*), which is given by rules or a table that read ([a-z][a-z0-9_]*) back \(([^)]*)\)`)
)

// holdingsRecords are the holdings records whose formats' fields the class
// pages show (assets.HoldingsRecords).
var holdingsRecords = assets.HoldingsRecords()

// holdingsFieldLabel is a holdings field's label on its class's pages: its
// home's label, else its catalog's; the key itself for none.
func holdingsFieldLabel(record, field string) string {
	for _, h := range assetHomes {
		if h.Key == field && h.Label != "" && slices.Contains(h.Records, record) {
			return h.Label
		}
	}
	if f, ok := assetFieldOf(record, field); ok && f.Label != "" {
		return f.Label
	}
	return field
}

// ruleKeyLabel is what a holdings field's rules read, in the page's words:
// a holding key or a field by its label, an attribute by its own name (the
// file's column, as the user named it).
func ruleKeyLabel(record, key string) string {
	if f, ok := assets.HoldingKeyField(key); ok {
		return holdingsFieldLabel(record, f)
	}
	if _, ok := assetFieldOf(record, key); ok {
		return holdingsFieldLabel(record, key)
	}
	return key
}

// holdingsRuleWords is the reason a holdings format gives about a field
// (after "fields.<field>: ") with the keys its rules read said by their
// labels.
func holdingsRuleWords(record, reason string) string {
	in := func(k string) string { return labelInSentence(ruleKeyLabel(record, k), false) }
	if m := rulesReadBack.FindStringSubmatchIndex(reason); m != nil {
		path := strings.Split(reason[m[6]:m[7]], " → ")
		for i, f := range path {
			path[i] = ruleKeyLabel(record, f)
		}
		return "its rules read " + in(reason[m[2]:m[3]]) + ", which is given by rules or a table that read " + in(reason[m[4]:m[5]]) +
			" back (" + strings.Join(path, " → ") + ")" + reason[m[1]:]
	}
	if m := rulesReadItself.FindStringSubmatchIndex(reason); m != nil {
		return "its rules read " + in(reason[m[2]:m[3]]) + " itself" + reason[m[1]:]
	}
	if m := rulesReadUnknown.FindStringSubmatchIndex(reason); m != nil {
		return "its rules read " + in(reason[m[2]:m[3]]) + ", which is not " + reason[m[1]:]
	}
	return reason
}

// holdingsFieldWords says a holdings format's message about one of its
// fields in the page's words: the field by its class page's label, and the
// keys its rules read by theirs. Any other message is returned as it is.
func holdingsFieldWords(msg string) string {
	m := holdingsFieldMessage.FindStringSubmatchIndex(msg)
	if m == nil {
		return msg
	}
	end := m[0] + strings.Index(msg[m[0]:], ":") // the path ends at ".yaml"
	for start := 0; start < end; start++ {
		if start > 0 && !strings.HasSuffix(msg[:start], ": ") {
			continue
		}
		rec, _ := layoutRecord(msg[start:end])
		if !slices.Contains(holdingsRecords, rec) {
			continue
		}
		lead := msg[:end]
		if !fileMessage.MatchString(msg) { // a file that cannot be found or read keeps every path
			lead = spacedPaths(lead)
		}
		return lead + ": " + holdingsFieldLabel(rec, msg[m[2]:m[3]]) + ": " + holdingsRuleWords(rec, msg[m[1]:])
	}
	return msg
}

// spacedPaths is a holdings format message's lead (the files before the
// field, ": " between them) with each absolute path that holds a space said
// by its file name, as the page says a path with none (messageWordsOf cuts
// a path at a space).
func spacedPaths(lead string) string {
	parts := strings.Split(lead, ": ")
	for i, p := range parts {
		if strings.Contains(p, " ") && filepath.IsAbs(p) && isFileExt(filepath.Ext(p)) {
			parts[i] = filepath.Base(p)
		}
	}
	return strings.Join(parts, ": ")
}

// holdingsFormatError reports whether an error's text (one or more lines)
// is a holdings format's: some line names a field of one.
func holdingsFormatError(raw string) bool {
	for _, l := range strings.Split(raw, "\n") {
		if holdingsFieldWords(l) != l {
			return true
		}
	}
	return false
}
