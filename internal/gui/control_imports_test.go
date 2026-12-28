package gui

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// Follow relative module specifiers, including side effects, re-exports,
// multiline declarations and literal dynamic imports. Resolve each edge
// from its importer so a helper in a subdirectory cannot hide a back edge.
var controlImport = regexp.MustCompile(`\b(?:from\s*|import\s*(?:\(\s*)?)["'](\.[^"']+)["']`)

func controlBackEdge(t *testing.T, files fs.FS, start string, forbidden ...string) string {
	t.Helper()
	seen := map[string]bool{}
	var visit func(string, string) string
	visit = func(file, chain string) string {
		if seen[file] {
			return ""
		}
		seen[file] = true
		src, err := fs.ReadFile(files, file)
		if err != nil {
			t.Fatalf("%s: %v", chain, err)
		}
		for _, m := range controlImport.FindAllSubmatch(src, -1) {
			next := path.Join(path.Dir(file), string(m[1]))
			trace := chain + " -> " + next
			for _, target := range forbidden {
				if next == target {
					return trace
				}
			}
			if bad := visit(next, trace); bad != "" {
				return bad
			}
		}
		return ""
	}
	return visit(start, start)
}

func TestControlImportBoundaries(t *testing.T) {
	for _, leaf := range []string{"web/dom.js", "web/numbers.js", "web/mistyped.js"} {
		src, err := fs.ReadFile(webFS, leaf)
		if err != nil {
			t.Fatal(err)
		}
		if dep := controlImport.Find(src); dep != nil {
			t.Errorf("%s must stay independent: %s", leaf, dep)
		}
	}
	// No lower layer may reach any of its consumers, even through a helper.
	layers := []string{"web/form.js", "web/editors.js", "web/ui.js", "web/kit.js", "web/picker.js"}
	for i := 1; i < len(layers); i++ {
		if bad := controlBackEdge(t, webFS, layers[i], layers[:i]...); bad != "" {
			t.Errorf("control imports its consumer: %s", bad)
		}
	}
}

func TestControlImportDetectsCycle(t *testing.T) {
	for _, src := range []string{`import { h } from "./ui.js";`, `import './helpers/button.js';`} {
		files := fstest.MapFS{
			"ui.js":  {Data: []byte(`import "./kit.js";`)},
			"kit.js": {Data: []byte(src)},
			"helpers/button.js": {Data: []byte(`export {
				button
			} from '../ui.js';`)},
		}
		if bad := controlBackEdge(t, files, "kit.js", "ui.js"); !strings.HasSuffix(bad, " -> ui.js") {
			t.Errorf("missed back edge for %s", src)
		}
	}
}
