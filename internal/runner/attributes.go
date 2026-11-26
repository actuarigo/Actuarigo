package runner

// In-force attributes (a layout's attributes:): the run-start check that a
// line's layout declares every attribute its basis and treaties use, the
// run log's list of values read from the in-force file, the warning for
// rules on a built-in characteristic the layout does not map, and the
// attr_<name> columns of policy_summary.csv.

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// lineAttributes is what a line's basis and treaties read from in-force
// attributes, by where they are read.
func lineAttributes(basis *assumptions.Basis, ts *reinsurance.Treaties) (fromBasis, fromTreaties assumptions.Attributes) {
	fromBasis = assumptions.AttributeUsesOf(basis)
	if ts != nil {
		fromTreaties = assumptions.AttributeUsesOf(ts)
	}
	return fromBasis, fromTreaties
}

// checkAttributes checks the line's layout declares every in-force
// attribute its basis and treaties use (rules on it, values read from it),
// and declares kind: number each one a rule matches on a range:
// the assumption files load without knowing the layout, so this is checked
// when the run starts.
func checkAttributes(basis *assumptions.Basis, ts *reinsurance.Treaties, layout *projection.InforceLayout) error {
	declared := layout.Attributes()
	fromBasis, fromTreaties := lineAttributes(basis, ts)
	var errs []error
	seen := map[string]bool{}
	numbers := layout.NumberAttributes()
	check := func(file string, a assumptions.Attributes) {
		for _, u := range a.Uses {
			if u.Column != "" { // a rate table's key column
				switch {
				case !slices.Contains(declared, u.Attribute):
					if !seen[u.Table+"\x00"+u.Column] {
						seen[u.Table+"\x00"+u.Column] = true
						errs = append(errs, fmt.Errorf("%s %s: column %s is not a field of this product's in-force file. Map it under columns, or declare the column in the file format", u.Key, u.Table, u.Column))
					}
				case u.Range && !slices.Contains(numbers, u.Attribute):
					errs = append(errs, fmt.Errorf("%s %s: column %s holds numbers, applied \"and up\", but layout %q (%s) does not declare attribute %s kind: number",
						u.Key, u.Table, u.Column, layout.Name, layout.SourceFile, u.Attribute))
				}
				continue
			}
			if u.Range && slices.Contains(declared, u.Attribute) && !slices.Contains(numbers, u.Attribute) {
				errs = append(errs, fmt.Errorf("%s: %s matches in-force attribute %s on a range (between, at_least, at_most), but layout %q (%s) does not declare it kind: number",
					file, u.Key, u.Attribute, layout.Name, layout.SourceFile))
				continue
			}
			if slices.Contains(declared, u.Attribute) || seen[file+u.Key+"\x00"+u.Attribute] {
				continue
			}
			seen[file+u.Key+"\x00"+u.Attribute] = true
			how := "matches on"
			if u.FromInforce {
				how = "reads a value from"
			}
			errs = append(errs, fmt.Errorf("%s: %s %s in-force attribute %s, which layout %q (%s) does not declare%s",
				file, u.Key, how, u.Attribute, layout.Name, layout.SourceFile, attributeHint(u.Attribute, declared)))
		}
	}
	check(basis.SourceFile, fromBasis)
	if ts != nil {
		check(ts.SourceFile, fromTreaties)
	}
	return errors.Join(errs...)
}

// attributeHint lists the layout's attributes and suggests the nearest
// name, a declared attribute or a built-in rule key (a typo such as smokr
// reads as an attribute).
func attributeHint(name string, declared []string) string {
	var b strings.Builder
	if len(declared) == 0 {
		b.WriteString(" (it declares no attributes: add it under attributes:, with its column")
	} else {
		fmt.Fprintf(&b, " (its attributes are %s", strings.Join(declared, ", "))
	}
	best, dist := "", max(2, len(name)/3)+1 // near enough to be a typo
	for _, c := range append(slices.Clone(declared), assumptions.ReservedRuleKeys()...) {
		if d := editDistance(name, c); d < dist {
			best, dist = c, d
		}
	}
	if best != "" {
		fmt.Fprintf(&b, "; did you mean %s?", best)
	}
	b.WriteString(")")
	return b.String()
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// characteristicNames are the built-in characteristics' names in the
// warning, by in-force field.
var characteristicNames = map[string]string{"sex": "sex", "issue_age": "issue age", "plan_code": "plan", "uw_class": "underwriting class", "smoker": "smoker status", "cohort": "cohort"}

// unmappedWarnings warn, once per characteristic, of rules in the line's
// basis and treaties on a built-in characteristic its layout does not map:
// every record's is blank, so it takes the rules that do not name it. A
// warning, not an error: a catch-all basis shared by files with and
// without the field is legal.
func unmappedWarnings(line string, basis *assumptions.Basis, ts *reinsurance.Treaties, layout *projection.InforceLayout) []string {
	fromBasis, fromTreaties := lineAttributes(basis, ts)
	all := fromBasis.Join(fromTreaties)
	var out []string
	for _, f := range all.BuiltinNames() {
		if layout.Maps(f) {
			continue
		}
		out = append(out, fmt.Sprintf("line %s: the assumptions vary by %s (%s), but layout %s does not map %s: every record takes the rules that do not name it",
			line, characteristicNames[f], strings.Join(all.BuiltinKeys(f), ", "), filepath.Base(layout.SourceFile), f))
	}
	return out
}

// printAttributeReads lists, for the run log, every assumption key the
// line reads from an in-force attribute, and the attribute's column.
func printAttributeReads(w io.Writer, basis *assumptions.Basis, ts *reinsurance.Treaties, layout *projection.InforceLayout) {
	fromBasis, fromTreaties := lineAttributes(basis, ts)
	for _, u := range fromBasis.Join(fromTreaties).FromInforce() {
		fmt.Fprintf(w, "from file   %s reads in-force attribute %s (%s)\n", u.Key, u.Attribute, layout.AttributeSource(u.Attribute))
	}
}

// attributePolicyCols are policy_summary.csv's attr_<name> columns, one
// per attribute the layout declares, with the record's raw value (a
// grouped model point's first record's); nil when it declares none.
func attributePolicyCols(names []string, cur **projection.Summary) func(int) []string {
	if len(names) == 0 {
		return nil
	}
	return func(n int) []string {
		out := make([]string, len(names))
		for i, a := range names {
			if n == 0 {
				out[i] = "attr_" + a
			} else {
				out[i] = (*cur).ModelPoint.Attrs[a]
			}
		}
		return out
	}
}
