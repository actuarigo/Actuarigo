package gui

// The product page's class note (EM_2b): the in-force file's (sex,
// smoker, class) combinations a keyed table the line's basis reads has no
// block for, compared through the engine's own check
// (assumptions.ClassGaps, the run loader's), as the one quiet note at the
// top of the product's page. It is read with the line's summary, so it
// follows the file attached, re-read or remapped and the basis as saved.
// Nothing blocks a save; the run is refused at load, and the projection
// page's Run and Home say the product won't run.

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// classNote is the note: its words in parts (a part with Href a link: a
// table's input, the In-force file's class row), the field the In-force
// file link opens (uw_class, smoker or sex), the policies holding a
// combination some table has no rates for, and Short, the note's head for
// Home's "Can't run".
type classNote struct {
	Parts    []notePart `json:"parts"`
	Field    string     `json:"field"`
	Policies int        `json:"policies"`
	Short    string     `json:"short"`
}

// notePart is a piece of a note: text, a link when Href is set.
type notePart struct {
	Text string `json:"text"`
	Href string `json:"href,omitempty"`
}

// Text is the note's words.
func (n *classNote) Text() string {
	var b strings.Builder
	for _, p := range n.Parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// readsClasses reports whether the summary's pass reads every record's
// key (sex, smoker, uw_class): false when the layout gives one by rules
// or a table (UI03), read per record from fields the pass does not see.
func readsClasses(l *projection.InforceLayout) bool {
	for _, d := range l.Derived() {
		if d.Field == "sex" || d.Field == "smoker" || d.Field == "uw_class" {
			return false
		}
	}
	return true
}

// classNoteOf is the line's class note on its basis' inputs and the file's
// combinations (counts); nil when every combination finds its rates.
func classNoteOf(line string, inputs []assumptions.ClassInput, counts map[assumptions.TableKey]int) *classNote {
	gaps := assumptions.ClassGaps(inputs, counts)
	if len(gaps) == 0 {
		return nil
	}
	n := &classNote{}
	for k, c := range counts {
		if len(assumptions.ClassGaps(inputs, map[assumptions.TableKey]int{k: c})) > 0 {
			n.Policies += c
		}
	}
	lineHref := func(h string) string { return strings.ReplaceAll(h, "{line}", url.PathEscape(line)) }
	var cols []string
	for i, g := range gaps {
		label, href := filepath.Base(g.Tables[0]), ""
		if p, ok := placeOf(g.Key); ok && g.Key != "" {
			label, href = p.label, lineHref(p.href)
		}
		if i > 0 {
			n.Parts = append(n.Parts, notePart{Text: " "})
		}
		n.Parts = append(n.Parts, notePart{Text: fmt.Sprintf("%d %s classes the ", g.Records, policiesHave(g.Records))},
			notePart{Text: label, Href: href})
		combos := make([]string, len(g.Combos))
		for j, c := range g.Combos {
			combos[j] = fmt.Sprintf("%s (%d)", assumptions.ClassWords(c.Key, g.Columns), c.Records)
		}
		n.Parts = append(n.Parts, notePart{Text: " has no rates for: " + strings.Join(combos, ", ") + "."})
		if i == 0 {
			n.Short = fmt.Sprintf("%d %s classes the %s has no rates for", g.Records, policiesHave(g.Records), labelInSentence(label, false))
		}
		cols = append(cols, g.Columns...)
	}
	if len(gaps) > 1 {
		n.Short = fmt.Sprintf("%d %s classes its tables have no rates for", n.Policies, policiesHave(n.Policies))
	}
	for _, f := range []string{"uw_class", "smoker", "sex"} {
		if n.Field == "" && slices.Contains(cols, f) {
			n.Field = f
		}
	}
	n.Parts = append(n.Parts, notePart{Text: " Map the class on "},
		notePart{Text: "Policies › In-force file", Href: lineHref(hrefInforce) + "?src=" + n.Field},
		notePart{Text: ", or choose another table."})
	return n
}

// policiesHave is "policy has" or "policies have", by n.
func policiesHave(n int) string {
	if n == 1 {
		return "policy has"
	}
	return "policies have"
}
