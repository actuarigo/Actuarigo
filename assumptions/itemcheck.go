package assumptions

// The load check of a block's numbers read per policy (ACT-425). A number
// inside a list item or a block may be given by rules, from a table or from
// an in-force column with a fallback. The block's build checks it only when
// it is one value, and otherwise checks each policy's own block, in the run.
// Here the values the file itself gives (each rule's, each table cell's, a
// column's fallback) are checked by that same build when the file loads
// (checkLeaves), so a value the program cannot take stops the load, named with its rule,
// and never a run partway. Nothing of it is left for the policies: a cell of
// the in-force file is only known there, and is checked as its record is
// read (checkPolicy), the message naming the record.

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// leafValue is one value a file gives a leaf, and the rule of the leaf's
// list it is from (fallback: the column's own).
type leafValue struct {
	x    float64
	rule int
}

const fallback = -1

// fileValues are the values the file gives the leaf, smallest first: each of
// its rules' own, and each different one of a table once (its first line).
// None for a list by policy year, checked where it is read.
func (l *leafRead) fileValues() []leafValue {
	if l.vector {
		return nil
	}
	if l.table == nil {
		if l.from != "" && l.hasDefault {
			return []leafValue{{l.def, fallback}}
		}
		return nil
	}
	out := make([]leafValue, 0, len(l.table.rules))
	for i := range l.table.rules {
		r := &l.table.rules[i]
		if !r.hasValue() || r.blankValue || r.blankMeant || l.rules && l.table.closesTable(i) {
			continue
		}
		out = append(out, leafValue{r.value, i})
	}
	slices.SortFunc(out, func(a, b leafValue) int { return cmp.Or(cmp.Compare(a.x, b.x), a.rule-b.rule) })
	return slices.CompactFunc(out, func(a, b leafValue) bool {
		return a.x == b.x && (!l.rules || l.table.inTable(b.rule))
	})
}

// place names where the file gives v: "rule 2", "table to_age.csv, line 3",
// "the fallback".
func (l *leafRead) place(v leafValue) string {
	switch {
	case v.rule == fallback:
		return "the fallback"
	case l.rules:
		return l.table.rulePlace(v.rule)
	}
	return tableLine(l.table.table.file, l.table.table.ruleLines[v.rule])
}

// placedError is a check's error on a value, its place after it, and before
// it the item, where the check names the leaf alone (a treaty's).
type placedError struct {
	err         error
	item, place string
}

func (e *placedError) Error() string { return e.item + e.err.Error() + " (" + e.place + ")" }
func (e *placedError) Unwrap() error { return e.err }

// maxRefused is the most values of one leaf the load check names, from each
// end: a table wrong throughout is not said row by row.
const maxRefused = 10

// checkLeaves puts the values the file gives each leaf through try, the
// block's build with that leaf the value (at: the key it names the item by),
// and returns what it refuses the value for on its own. How a value goes with another input (a to year
// before the from year, a layer limit below the retention, an amount whose
// date is still blank) is not refused here: the other may be the next thing
// typed, and a policy it stands for gets the build's error in the run.
//
// A build costs far more than a number, and a table may hold a hundred
// thousand. A leaf's range has no gaps (0 to 1, 1 or more), so the values
// are tried from the smallest up and from the largest down, each way to the
// first that is taken: what lies between is in the range. The one check with
// gaps is a term in whole years of months (a multiple of 12), so whole
// numbers are tried apart by what they leave over 12 (held by
// TestValueRefusedHoweverGiven, internal/drift, and for a treaty by
// TestTreatyValueRefusedHoweverGiven, reinsurance).
func checkLeaves(key, at string, leaves []leafRead, try func([]leafRead) error) []error {
	item, named := "", at+"."
	if at == "" {
		item, named = key+": ", ""
	}
	type refusal struct {
		at  leafValue
		err error
	}
	refused := make([][]refusal, len(leaves))
	values := make([][]leafValue, len(leaves))
	first := make([]float64, len(leaves)) // the value a leaf holds while another is tried: the file's first
	for i := range leaves {
		l := &leaves[i]
		at := math.MaxInt
		vs := l.fileValues()
		values[i] = vs[:0] // filtered in place
		for _, v := range vs {
			switch {
			case l.leaveOut && v.x == 0: // left out for its policies (ItemReads.LeaveOut)
			case l.integer && v.x != math.Trunc(v.x):
				if len(refused[i]) < 2*maxRefused {
					refused[i] = append(refused[i], refusal{v, yamlx.NotWhole(named+l.key, v.x, "")})
				}
			default:
				values[i] = append(values[i], v)
				if v.rule < at {
					at, first[i] = v.rule, v.x
				}
			}
		}
	}
	for i := range leaves {
		// refuses tries leaf i at v, and reports whether v is refused.
		refuses := func(v leafValue) bool {
			fixed := make([]leafRead, 0, len(leaves))
			for j := range leaves {
				switch {
				case j == i:
					fixed = append(fixed, leaves[j].holding(v.x))
				case len(values[j]) > 0: // left out, none
					fixed = append(fixed, leaves[j].holding(first[j]))
				}
			}
			n := len(refused[i])
			for _, err := range yamlx.Flatten(try(fixed)) {
				if refusesLeaf(err, at, leaves[i].key) {
					refused[i] = append(refused[i], refusal{v, err})
				}
			}
			return len(refused[i]) > n
		}
		for _, vs := range leaves[i].alike(values[i]) {
			lo, hi := 0, len(vs)-1
			for n := 0; lo <= hi && n < maxRefused && refuses(vs[lo]); n++ {
				lo++
			}
			for n := 0; hi > lo && n < maxRefused && refuses(vs[hi]); n++ {
				hi--
			}
		}
	}
	var errs []error
	for i := range leaves {
		slices.SortStableFunc(refused[i], func(a, b refusal) int { return a.at.rule - b.at.rule }) // as the file has them
		for _, r := range refused[i] {
			errs = append(errs, &placedError{r.err, item, leaves[i].place(r.at)})
		}
	}
	return errs
}

// alike parts a leaf's values into those one range without gaps covers:
// whole numbers by what they leave over 12, any other all together.
func (l *leafRead) alike(vs []leafValue) [][]leafValue {
	if !l.integer {
		return [][]leafValue{vs}
	}
	out := make([][]leafValue, 12)
	for _, v := range vs {
		k := (int(v.x)%12 + 12) % 12
		out[k] = append(out[k], v)
	}
	return out
}

// holding is the leaf with x in the place of its read, for every policy.
func (l *leafRead) holding(x float64) leafRead {
	return leafRead{key: l.key, path: l.path, integer: l.integer, def: x, hasDefault: true}
}

// refusesLeaf reports whether err refuses the own value of leaf: a check of
// the value (yamlx.ValueError) at exactly the leaf's key in the item its
// build names at. How two inputs go together is no ValueError (a save would
// be refused for it).
func refusesLeaf(err error, at, leaf string) bool {
	if at != "" {
		leaf = at + "." + leaf
	}
	return slices.ContainsFunc(yamlx.ValueErrors(err), func(ve *yamlx.ValueError) bool { return ve.Key == leaf })
}

// checkFile is the load check of the item's numbers read per policy.
func (x ItemPolicy[T]) checkFile() []error {
	return checkLeaves(x.key, x.at, x.reads.leaves, func(fixed []leafRead) error {
		_, err := x.build(ItemReads{fixed}, Policy{})
		return err
	})
}

// fileChecked is a value whose numbers read per policy are checked when its
// file loads (ItemPolicy).
type fileChecked interface{ checkFile() []error }

// CheckItems is the load check of every list item under x (a basis, a
// treaty file) whose file gives numbers per policy.
func CheckItems(x any) error {
	var errs []error
	walkAssumptions(x, func(stdHolder) {}, func(a attributed) {
		if c, ok := a.(fileChecked); ok {
			errs = append(errs, c.checkFile()...)
		}
	})
	return errors.Join(errs...)
}
