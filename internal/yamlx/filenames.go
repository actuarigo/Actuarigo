package yamlx

import (
	"fmt"
	"strings"
)

// IDFileName is a run graph node's ID made filename-safe: "/" → "__",
// "=" → "-" ("ebs/base/block=deal7" → "ebs__base__block-deal7"). It is
// here, not in internal/rungraph (its FileName is this), so that a loader
// can tell what file name a name it reads becomes part of.
func IDFileName(id string) string {
	return strings.NewReplacer("/", "__", "=", "-").Replace(id)
}

// FileNames are the names of one list read so far that each name a file
// or folder a run writes: what each becomes there → the name.
type FileNames map[string]string

// Take adds name, of a list of kind ("group"), or is an error when an
// earlier name is the same or becomes the same file name (IDFileName): the
// two would share what share says. Names are case sensitive: "Life" and
// "life" are two.
func (n FileNames) Take(kind, name, share string) error {
	return n.take(IDFileName(name), kind, name, share)
}

// TakeAnyCase is Take for a list, the products, whose names may not differ
// only in letter case either: a Windows or Mac folder does not tell the
// two apart. A FileNames is filled by one of the two.
func (n FileNames) TakeAnyCase(kind, name, share string) error {
	return n.take(strings.ToLower(IDFileName(name)), kind, name, share)
}

func (n FileNames) take(key, kind, name, share string) error {
	first, ok := n[key]
	switch {
	case !ok:
		n[key] = name
		return nil
	case first == name:
		return fmt.Errorf("%s name %q is used twice", kind, name)
	case strings.EqualFold(first, name):
		return fmt.Errorf("%s names %q and %q differ only in letter case and would share %s", kind, first, name, share)
	}
	return fmt.Errorf("%s names %q and %q would share %s", kind, first, name, share)
}
