// Package backslash rewrites a model's files as one saved on Windows by
// 0.3.0 can hold them, for the tests that run such a model against its twin
// written with / (ACT-386). Only tests import it.
package backslash

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// inFolder is a relative path with a folder in a YAML line, bare a file's
// name alone.
var (
	inFolder = regexp.MustCompile(`(^|[\s{\[,])((?:[\w.-]+/)+[\w.-]+(?:\.(?:csv|txt|yaml))?)([\s,}\]]|$)`)
	bare     = regexp.MustCompile(`(^|[\s{\[,])([\w.-]+\.(?:csv|txt|yaml))([\s,}\]]|$)`)
)

// Options say which paths Rewrite writes with \.
type Options struct {
	Keep func(file string) bool // the YAML files to rewrite; nil is every one
	Bare bool                   // a file's name alone too, as .\name
}

// Rewrite writes each relative path in the YAML files under dir with \ in
// place of /, comments left as they are; it answers how many it changed.
func Rewrite(dir string, o Options) (int, error) {
	n := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		ext := strings.ToLower(filepath.Ext(p))
		if err != nil || d.IsDir() || ext != ".yaml" && ext != ".yml" || o.Keep != nil && !o.Keep(p) {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines := strings.Split(string(raw), "\n")
		for i, l := range lines {
			text, note, noted := strings.Cut(l, "#")
			text = inFolder.ReplaceAllStringFunc(text, func(m string) string { n++; return strings.ReplaceAll(m, "/", `\`) })
			if o.Bare {
				text = bare.ReplaceAllStringFunc(text, func(m string) string {
					n++
					return bare.ReplaceAllString(m, `$1.\$2$3`)
				})
			}
			if noted {
				text += "#" + note
			}
			lines[i] = text
		}
		return os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
	})
	return n, err
}
