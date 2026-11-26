package assumptions

// The class check (EM_2b): an in-force file's (sex, smoker, class)
// combinations compared with the blocks of every keyed table a basis
// reads for each policy, before any policy is projected. A keyed table
// gives a policy its own block, never another's (tables.go); a file
// holding a combination some table has no block for would stop the run
// on the first such policy. ClassGaps names every such combination at
// once, by the input that names the table, with its records. The GUI
// (the product page's note) and the run loader (its refusal) both call
// it, on the combinations they count.

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// classSkipped are the basis' fields whose tables only some policies
// read, the class check leaves out: a rider's tables are read for the
// policies holding the rider (on its own life, riders.go) and a GLWB's
// for the contracts electing it.
var classSkipped = map[string]bool{"Riders": true, "GLWB": true}

// ClassInput is an input naming keyed tables every policy reads: its key
// in the assumptions file ("" when the basis does not record one) and its
// tables (several when its value varies by policy).
type ClassInput struct {
	Key    string
	Tables []KeyedTable
}

// ClassInputsOf are the inputs of b naming keyed tables, in the order
// found, each table under the key the file names it at (Basis.InputFiles).
// An input whose value varies by policy between a keyed table and none (a
// flat rate, no table) is left out: some policies read no block of it.
func ClassInputsOf(b *Basis) []ClassInput {
	if b == nil {
		return nil
	}
	keyOf := map[string]string{}
	for _, f := range b.InputFiles {
		p := filepath.Clean(f.Path)
		if _, ok := keyOf[p]; !ok {
			keyOf[p] = f.Key
		}
	}
	var out []ClassInput
	partial := map[string]bool{}
	walkKeyed(b, classSkipped, func(k KeyedTable, part bool) {
		key := keyOf[filepath.Clean(k.Name)]
		if key == "" {
			key = "\x00" + k.Name // no key: the table is its own input
		}
		partial[key] = partial[key] || part
		i := slices.IndexFunc(out, func(in ClassInput) bool { return in.Key == key })
		if i < 0 {
			out = append(out, ClassInput{Key: key})
			i = len(out) - 1
		}
		if !slices.ContainsFunc(out[i].Tables, func(o KeyedTable) bool { return o.Name == k.Name && slices.Equal(o.Keys, k.Keys) }) {
			out[i].Tables = append(out[i].Tables, k)
		}
	})
	out = slices.DeleteFunc(out, func(in ClassInput) bool { return partial[in.Key] })
	for i := range out {
		out[i].Key = strings.TrimPrefix(out[i].Key, "\x00"+out[i].Tables[0].Name)
	}
	return out
}

// ClassesCovered reports whether every input's tables have a block for
// every combination a policy can hold (each sex; a smoker status or none;
// a class or none): no file can then have a gap, and the check need not
// read it. A table keyed by sex alone with both sexes is the common case.
func ClassesCovered(inputs []ClassInput) bool {
	smokers := []SmokerStatus{"", Smoker, Nonsmoker}
	classes := append([]UWClass{""}, UWClasses...)
	for _, in := range inputs {
		for _, sex := range []Sex{Male, Female} {
			for _, sm := range smokers {
				for _, c := range classes {
					k := TableKey{Sex: sex, Smoker: sm, UWClass: c}
					if !slices.ContainsFunc(in.Tables, func(t KeyedTable) bool { return t.has(k) }) {
						return false
					}
				}
			}
		}
	}
	return true
}

// ClassCount is a combination of key values and the records holding it.
type ClassCount struct {
	Key     TableKey
	Records int
}

// ClassGap is an input whose tables have no block for some of the file's
// combinations: its key ("" when unknown), its tables' files, the key
// columns the combinations are told by (sex, smoker, uw_class, those its
// tables are keyed by), the records without rates and each combination
// with its records, in sex, smoker, class order.
type ClassGap struct {
	Key     string
	Tables  []string
	Columns []string
	Records int
	Combos  []ClassCount
}

// ClassGaps compares the file's combinations (counts: records by key,
// a blank smoker or class "") with each input's tables: a combination no
// table of the input has a block for (a table not keyed by a field
// ignores it, as the lookup does) is the input's gap. Nil when every
// combination finds its rates.
func ClassGaps(inputs []ClassInput, counts map[TableKey]int) []ClassGap {
	var out []ClassGap
	for _, in := range inputs {
		var cols keyColumns
		for _, t := range in.Tables {
			cols.sex, cols.smoker, cols.class = cols.sex || t.cols.sex, cols.smoker || t.cols.smoker, cols.class || t.cols.class
		}
		missing := map[TableKey]int{}
		for k, n := range counts {
			if n > 0 && !slices.ContainsFunc(in.Tables, func(t KeyedTable) bool { return t.has(k) }) {
				missing[cols.mask(k)] += n
			}
		}
		if len(missing) == 0 {
			continue
		}
		g := ClassGap{Key: in.Key, Columns: cols.names()}
		for _, t := range in.Tables {
			g.Tables = append(g.Tables, t.Name)
		}
		for k, n := range missing {
			g.Combos = append(g.Combos, ClassCount{Key: k, Records: n})
			g.Records += n
		}
		slices.SortFunc(g.Combos, func(a, b ClassCount) int { return compareKeys(a.Key, b.Key) })
		out = append(out, g)
	}
	return out
}

// compareKeys orders keys by sex, smoker and class (UWClasses' order, a
// blank first).
func compareKeys(a, b TableKey) int {
	return cmp.Or(cmp.Compare(a.Sex, b.Sex), strings.Compare(string(a.Smoker), string(b.Smoker)),
		cmp.Compare(slices.Index(UWClasses, a.UWClass), slices.Index(UWClasses, b.UWClass)))
}

// names are the key columns c has, in tableKeyColumns' order.
func (c keyColumns) names() []string {
	var out []string
	for _, n := range tableKeyColumns {
		if (n == "sex" && c.sex) || (n == "smoker" && c.smoker) || (n == "uw_class" && c.class) {
			out = append(out, n)
		}
	}
	return out
}

// ClassWords is a combination in words, told by the key columns cols:
// "male smoker super preferred", "female, no smoker status".
func ClassWords(k TableKey, cols []string) string {
	var words, none []string
	for _, c := range cols {
		switch c {
		case "sex":
			words = append(words, map[Sex]string{Male: "male", Female: "female"}[k.Sex])
		case "smoker":
			if k.Smoker == "" {
				none = append(none, "no smoker status")
			} else {
				words = append(words, string(k.Smoker))
			}
		case "uw_class":
			if k.UWClass == "" {
				none = append(none, "no class")
			} else {
				words = append(words, strings.ReplaceAll(string(k.UWClass), "_", " "))
			}
		}
	}
	return strings.Join(slices.DeleteFunc(append([]string{strings.Join(words, " ")}, none...), func(s string) bool { return s == "" }), ", ")
}

// ClassGapsErr is the run's refusal for the gaps: one message per input,
// naming it by its key and its tables' files, with every combination it
// has no rates for and its records; nil for none.
//
//	mortality.table vbt.csv has no rates for 37 records: male smoker super
//	preferred (12), female nonsmoker standard plus (25). Each policy reads
//	its own block of the table (a blank cell only a policy with no
//	value): map the class in the in-force format, or add the blocks to the
//	table
func ClassGapsErr(gaps []ClassGap) error {
	var errs []error
	for _, g := range gaps {
		parts := make([]string, len(g.Combos))
		for i, c := range g.Combos {
			parts[i] = fmt.Sprintf("%s (%d)", ClassWords(c.Key, g.Columns), c.Records)
		}
		what := strings.Join(g.Tables, ", ")
		if g.Key != "" {
			what = g.Key + " " + what
		}
		errs = append(errs, fmt.Errorf("%s has no rates for %d %s: %s. Each policy reads its own block of the table (a blank cell only a policy with no value): map the class in the in-force format, or add the blocks to the table",
			what, g.Records, plural(g.Records, "record", "records"), strings.Join(parts, ", ")))
	}
	return errors.Join(errs...)
}
