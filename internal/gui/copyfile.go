package gui

import (
	"bytes"
	"fmt"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// rebaseCopy is the text of the YAML file src copied to dst: as it is, its
// comments kept, when both are in one folder; else every relative path at
// one of pathKeys (the file's loader's: assumptions.PathKeys for a
// liability file, assets.StrategyPathKeys for a strategy) and its extends
// rewritten from src's folder to dst's: as canonical YAML (without its
// comments) when a path moved, else its text with extends changed.
func rebaseCopy(files Files, src, dst string, pathKeys []string) (string, error) {
	raw, err := files.Read(src)
	if err != nil {
		return "", err
	}
	if filepath.Dir(src) == filepath.Dir(dst) {
		return string(raw), nil
	}
	doc, err := yamlx.ParseText(raw, src)
	if err != nil {
		return "", err
	}
	ext, err := yamlx.Extends(doc)
	if err != nil {
		return "", err
	}
	// A file that names no relative path keeps its text, and comments.
	text := string(raw)
	before, _ := doc.Canonical()
	if filepath.Dir(src) != filepath.Dir(dst) { // in one folder every path stays as written
		yamlx.RewritePaths(doc, pathKeys, filepath.Dir(src), filepath.Dir(dst))
	}
	if after, _ := doc.Canonical(); !bytes.Equal(before, after) {
		text = string(after)
	}
	if ext != "" && !filepath.IsAbs(ext) {
		text = replaceTopKey(text, yamlx.ExtendsKey, yamlString(relTo(filepath.Dir(dst), resolve(filepath.Dir(src), ext))))
	}
	return text, nil
}

// extendStub is the text of a file at dst that extends src (absolute) and
// sets nothing of its own: "<what> for <name>: every value is <src>'s but
// those below.", its format_version (version) and its extends.
func extendStub(src, dst, what, name string, version int) string {
	return fmt.Sprintf("# %s %s: every value is %s's but those below.\n\nformat_version: %d\n%s: %s\n",
		what, name, filepath.Base(src), version, yamlx.ExtendsKey, yamlString(relTo(filepath.Dir(dst), src)))
}
