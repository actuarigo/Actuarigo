package modeltables

import (
	"io/fs"
	"path/filepath"
	"strings"
)

// MaxFolderDepth is how deep the model's folders are looked through for
// tables.
const MaxFolderDepth = 6

// TableFiles are the CSV files under the tables/ folder of the model whose
// folder is root (This model's files beside those its documents name),
// depth first in readDir's order, at most MaxFolderDepth folders deep; a
// file or folder whose name starts with a dot is left out.
func TableFiles(readDir func(string) ([]fs.DirEntry, error), root string) []string {
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		des, err := readDir(dir)
		if err != nil || depth > MaxFolderDepth {
			return
		}
		for _, de := range des {
			p := filepath.Join(dir, de.Name())
			switch {
			case strings.HasPrefix(de.Name(), "."):
			case de.IsDir():
				walk(p, depth+1)
			case strings.EqualFold(filepath.Ext(p), ".csv"):
				out = append(out, p)
			}
		}
	}
	walk(TablesFolder(root), 0)
	return out
}
