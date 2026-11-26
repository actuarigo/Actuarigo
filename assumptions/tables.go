package assumptions

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// tableKeyColumns are the key columns a table may start with.
var tableKeyColumns = []string{"sex", "smoker", "uw_class"}

// headerCell is a header cell as it is matched: trimmed, lower case.
func headerCell(c string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "\ufeff")))
}

// keyColumnsOf says which key columns keys names.
func keyColumnsOf(keys []string) keyColumns {
	var c keyColumns
	for _, k := range keys {
		switch k {
		case "sex":
			c.sex = true
		case "smoker":
			c.smoker = true
		case "uw_class":
			c.class = true
		}
	}
	return c
}

// parseTableKey reads a row's key cells, as the in-force fields are read.
// A blank smoker or class is the composite; a blank sex is an error, as
// every policy has a sex.
func parseTableKey(keys, cells []string) (TableKey, error) {
	var k TableKey
	for i, c := range keys {
		v := strings.TrimSpace(cells[i])
		var err error
		switch c {
		case "sex":
			if v == "" {
				return k, errors.New("blank sex: every policy has a sex, so a blank sex block would never be read")
			}
			k.Sex, err = ParseSex(v)
		case "smoker":
			if v != "" {
				k.Smoker, err = ParseSmokerStatus(v)
			}
		case "uw_class":
			if v != "" {
				k.UWClass, err = ParseUWClass(v)
			}
		}
		if err != nil {
			return k, fmt.Errorf("%s: %w", c, err)
		}
	}
	return k, nil
}

// tableBlocks are a keyed table's blocks, one per combination of its key
// columns' values, each a table of type T with no key columns.
type tableBlocks[T any] struct {
	file   string   // the table's file, as loaded: names it in errors
	keys   []string // the key columns, in header order
	keyed  keyColumns
	blocks map[TableKey]T
	order  []TableKey // the blocks in file order
}

func newTableBlocks[T any](file string, keys []string) *tableBlocks[T] {
	return &tableBlocks[T]{file: file, keys: keys, keyed: keyColumnsOf(keys), blocks: map[TableKey]T{}}
}

// add adds the block for key k, after those already added.
func (b *tableBlocks[T]) add(k TableKey, v T) {
	b.blocks[k] = v
	b.order = append(b.order, k)
}

// of is the block a policy with key k reads: its combination's, an error
// when the table has none, never another block's (no composite fallback).
// input is the key of the input naming the table (mortality.table,
// universal_life.coi.table, ...): the error (a *NoBlockError) names it,
// as one file may serve several inputs.
func (b *tableBlocks[T]) of(input string, k TableKey) (T, error) {
	k = b.keyed.mask(k)
	if v, ok := b.blocks[k]; ok {
		return v, nil
	}
	var none T
	return none, &NoBlockError{Input: input, File: b.file, Key: k, Blocks: slices.Clone(b.order), keyed: b.keyed}
}

// NoBlockError is a keyed table with no block for a policy's combination
// of key values: the input naming the table, its file, the policy's
// combination (only the key columns the table has) and the table's blocks.
// Its message lists only the blocks that matter to the policy (Near).
type NoBlockError struct {
	Input  string     // the key of the input naming the table
	File   string     // the table's file, as loaded
	Key    TableKey   // the policy's combination, masked to the table's key columns
	Blocks []TableKey // the table's blocks, in file order
	keyed  keyColumns
}

// SameCombination reports whether a policy with key k reads the same
// missing block: its combination, masked to the table's key columns, is
// the error's.
func (e *NoBlockError) SameCombination(k TableKey) bool { return e.keyed.mask(k) == e.Key }

// Near is the blocks listed for the policy: those with its sex and smoker
// status, else those with its sex, else all; shared is what they share
// with it in words ("male nonsmoker", "male"; "" for all), and each
// item a block in words without what it shares.
func (e *NoBlockError) Near() (shared string, items []string) {
	c := e.keyed
	pick := func(smoker bool) []TableKey {
		var out []TableKey
		for _, b := range e.Blocks {
			if (!c.sex || b.Sex == e.Key.Sex) && (!smoker || !c.smoker || b.Smoker == e.Key.Smoker) {
				out = append(out, b)
			}
		}
		return out
	}
	list := func(bs []TableKey, sex, smoker bool) []string {
		out := make([]string, len(bs))
		for i, b := range bs {
			out[i] = c.phrase(b, sex, smoker, true)
		}
		return out
	}
	if c.class && (c.sex || c.smoker) {
		if bs := pick(true); len(bs) > 0 {
			return c.phrase(e.Key, true, true, false), list(bs, false, false)
		}
	}
	if c.sex && c.smoker {
		if bs := pick(false); len(bs) > 0 {
			return c.phrase(e.Key, true, false, false), list(bs, false, true)
		}
	}
	return "", list(e.Blocks, true, true)
}

// Error says which input's table has no rates for the policy's
// combination, in words, and the blocks the policy could have meant
// (Near). The composite is explained only to a policy with a blank value.
func (e *NoBlockError) Error() string {
	var sb strings.Builder
	if e.Input != "" {
		fmt.Fprintf(&sb, "%s (%s)", e.Input, e.File)
	} else { // a table looked up in Go with no input to name
		sb.WriteString(e.File)
	}
	fmt.Fprintf(&sb, " has no rates for %s.", e.keyed.phrase(e.Key, true, true, true))
	shared, items := e.Near()
	sep := ", "
	for _, it := range items {
		if strings.Contains(it, ", ") {
			sep = "; "
		}
	}
	if shared != "" {
		shared += " "
	}
	fmt.Fprintf(&sb, " Its %srates are: %s.", shared, strings.Join(items, sep))
	switch {
	case e.keyed.class && e.Key.UWClass == "":
		sb.WriteString(" The policy has no class, so it reads only a block whose class cell is blank (the composite).")
	case e.keyed.smoker && e.Key.Smoker == "":
		sb.WriteString(" The policy has no smoker status, so it reads only a block whose smoker cell is blank (the composite).")
	}
	return sb.String()
}

// all is the blocks in file order.
func (b *tableBlocks[T]) all() []T {
	out := make([]T, len(b.order))
	for i, k := range b.order {
		out[i] = b.blocks[k]
	}
	return out
}
