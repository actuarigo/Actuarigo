package assumptions

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The checks blocks and lists share: keys that belong to one value of a
// block's switch (a kind, method or type), and the names of a list's items.

// modeKey is a key of a block that applies to some values of its switch
// only.
type modeKey struct {
	key    string   // the key in the block
	set    bool     // the file gives it
	values []string // the switch's values it applies to
}

// otherModeKeys is an error for each key the file gives that does not apply
// to the block's switch field (kind, method, type) at the value given, in
// key order.
func otherModeKeys(b *block, field, value string, keys []modeKey) []error {
	keys = slices.Clone(keys)
	slices.SortFunc(keys, func(x, y modeKey) int { return strings.Compare(x.key, y.key) })
	var errs []error
	for _, k := range keys {
		if k.set && !slices.Contains(k.values, value) {
			errs = append(errs, &ModeKeyError{Key: b.at(k.key), Field: field, Values: k.values, Value: value})
		}
	}
	return errs
}

// ModeKeyError is a key a file gives that belongs to another value of its
// block's switch (a dividends key of the other method): the GUI tells it
// apart from other loader errors (internal/gui parrecords.go).
type ModeKeyError struct {
	Key    string   // the key, dotted from the file's top
	Field  string   // the block's switch: kind, method or type
	Values []string // the switch's values the key applies to
	Value  string   // the switch's value the block has
}

func (e *ModeKeyError) Error() string {
	return fmt.Sprintf("%s applies to %s: %s only; this one is %s: %s", e.Key, e.Field, yamlx.OrList(e.Values), e.Field, e.Value)
}

// wordName is a list item name of letters, digits and _ only (it names
// output columns): an FIA or IUL strategy, a secondary guarantee.
func wordName(r rune) bool {
	return r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
}

const wordNameRule = "must be letters, digits and _ only (it names output columns)"

// checkListName is an error when the name of the list item at where has a
// character allowed refuses, or none; why says what the name may be.
func checkListName(where, name string, allowed func(rune) bool, why string) error {
	if name != "" && !strings.ContainsFunc(name, func(r rune) bool { return !allowed(r) }) {
		return nil
	}
	return fmt.Errorf("%s: name %q %s", where, name, why)
}

// listNames are the names a list's items have used so far.
type listNames map[string]bool

// twice is an error when the item at where has the name of an earlier one;
// a blank name (an error of its own) is not counted.
func (n listNames) twice(where, name string) error {
	if name == "" {
		return nil
	}
	if n[name] {
		return fmt.Errorf("%s: name %s is used twice", where, name)
	}
	n[name] = true
	return nil
}
