package gui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-351: the numbers a page offers Scale and Add on only over a base that
// gives them (NumericKey.NeedsBase, declared on the loader's fields) are the
// ones the loader refuses an operator on when the base leaves them out: each
// number is taken out of every fixture, readied to take it (recordSetup),
// and × written over it. One the loader takes an operator on in some fixture
// has a default; a refusal in another says only that its type or method does
// not take the key.
func TestOperatorNeedsBase(t *testing.T) {
	td := copyTree(t)
	refused, taken := map[string]string{}, map[string]string{}
	base, child := filepath.Join(td, "operator_base.yaml"), filepath.Join(td, "operator_child.yaml")
	for _, file := range append([]string{"liability_assumptions_ulsg.yaml"}, recordBases...) {
		flat, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, file), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		text, _ := flat.Canonical()
		opts := fixtureOptions(t, filepath.Join("../../testdata", file))
		for _, k := range assumptions.NumericKeys() {
			f, ok := fieldByKey(k.Key)
			if k.List || !ok || !f.Operator {
				continue
			}
			doc := map[string]any{}
			if err := yamlx.Decode(text, &doc); err != nil {
				t.Fatal(err)
			}
			if setup := recordSetup[k.Key]; setup != nil {
				setup(doc)
			}
			parts := strings.Split(k.Key, ".")
			parent := doc
			for _, p := range parts[:len(parts)-1] {
				parent, _ = parent[p].(map[string]any)
			}
			delete(parent, parts[len(parts)-1])
			raw, err := yaml.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			var over strings.Builder
			over.WriteString("format_version: 2\nextends: operator_base.yaml\n")
			for i, p := range parts {
				over.WriteString(strings.Repeat("  ", i) + p + ":")
				if i == len(parts)-1 {
					over.WriteString(" {times: 1}")
				}
				over.WriteString("\n")
			}
			writeTestFile(t, base, "format_version: 2\n"+strings.TrimPrefix(string(raw), "format_version: 2\n"))
			writeTestFile(t, child, over.String())
			switch _, err := assumptions.LoadBasisWith(child, opts); {
			case err == nil:
				taken[k.Key] = file
			case strings.Contains(err.Error(), k.Key+": {times: 1} has nothing to apply to"):
				refused[k.Key] = file
			}
		}
	}
	for _, k := range assumptions.NumericKeys() {
		f, ok := fieldByKey(k.Key)
		if k.List || !ok || !f.Operator {
			continue
		}
		switch {
		case taken[k.Key] == "" && refused[k.Key] == "":
			t.Errorf("%s: no fixture says whether the loader has a default for it", k.Key)
		case k.NeedsBase != (taken[k.Key] == ""):
			t.Errorf("%s: declared to need a base %v; the loader takes × over a blank in %q, refuses it in %q", k.Key, k.NeedsBase, taken[k.Key], refused[k.Key])
		}
	}
}
