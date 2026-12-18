package modeltables

// A table's effective tags (D15): what its header says, and where the
// header is blank, what its folder under the model's tables/ says. The
// first folder under tables/ gives the kind when its name is a kind on the
// list (case-blind, _ as a space; "other" is not one), else it gives what
// the table is for; a second folder gives what it is for when the first gave
// the kind. A tag written in the header always wins, the kind and "for"
// each on its own. Nothing is written to the file.

import (
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Tags are a table's kind (TableKindOther for none) and what it is for,
// each with whether it came from the table's folder rather than its header.
type Tags struct {
	Kind           string `json:"kind"`
	For            string `json:"for,omitempty"`
	KindFromFolder bool   `json:"kind_from_folder,omitempty"`
	ForFromFolder  bool   `json:"for_from_folder,omitempty"`
}

// FolderTags are the tags the folders of file under the tables/ folder of
// the model whose folder is root give it (D15): a kind, what it is for, or
// both; none for a file directly in tables/ or outside it.
func FolderTags(root, file string) (kind, forWords string) {
	if root == "" || file == "" {
		return "", ""
	}
	rel, err := filepath.Rel(TablesFolder(root), filepath.Clean(file))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", ""
	}
	dirs := strings.Split(filepath.ToSlash(filepath.Dir(rel)), "/")
	if len(dirs) == 0 || dirs[0] == "." || dirs[0] == "" {
		return "", ""
	}
	if k := yamlx.TableKindOf(dirs[0]); k != yamlx.TableKindOther {
		kind = k
		if len(dirs) > 1 {
			forWords = dirs[1]
		}
		return kind, forWords
	}
	return "", dirs[0]
}

// EffectiveTags are the tags of file, whose header lines are m, in the model
// whose folder is root: the header's kind and "for", each blank one filled
// from the file's folders (FolderTags).
func EffectiveTags(root, file string, m yamlx.TableMetadata) Tags {
	t := Tags{Kind: m.Kind, For: m.For}
	kind, forWords := FolderTags(root, file)
	if t.Kind == "" && kind != "" {
		t.Kind, t.KindFromFolder = kind, true
	}
	if t.For == "" && forWords != "" {
		t.For, t.ForFromFolder = forWords, true
	}
	if t.Kind == "" {
		t.Kind = yamlx.TableKindOther
	}
	return t
}
