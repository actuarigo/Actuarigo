package gui

// The lines of the model that read a liability file through extends: a
// product page's "Based on" link (the line whose file is the base) and the
// banner on a file other lines extend ("Changes here also apply to ...").

import (
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// extendsChain is the files a liability file reads through extends, the
// file first, as clean absolute paths. It stops at a file it cannot read,
// at a cycle and at the chain's limit (the loader says why). c is the
// cache each file's step is read through (nil: none).
func extendsChain(c *parseCache, path string) []string {
	var chain []string
	for len(chain) < yamlx.MaxExtendsDepth {
		abs, err := filepath.Abs(path)
		if err != nil {
			break
		}
		for _, c := range chain {
			if c == abs {
				return chain
			}
		}
		chain = append(chain, abs)
		step := c.extendsOf(abs)
		if step.stop {
			break
		}
		path = yamlx.Rel(abs, step.base)
	}
	return chain
}

// extendsUsers reads the model's lines: those whose assumptions extend
// file, directly or through another base, in the model's order, and the
// first line whose assumptions are base ("" for none, or when base is "").
// Then its asset classes (AC2a): those whose assumptions file is file
// (two classes may share one) or extends it, by name. c is the cache the
// files are read through (nil: none).
func extendsUsers(c *parseCache, model, file, base string) (extending []string, baseLine string) {
	lines, err := c.projectionLines(model)
	if err != nil {
		return nil, ""
	}
	file, _ = filepath.Abs(file)
	if base != "" {
		base, _ = filepath.Abs(base)
	}
	dir := filepath.Dir(model)
	seen := map[string]bool{}
	for _, l := range lines {
		if l.Assumptions == "" {
			continue
		}
		own := resolve(dir, l.Assumptions)
		if a, err := filepath.Abs(own); err == nil && base != "" && a == base && baseLine == "" {
			baseLine = l.Name
		}
		chain := extendsChain(c, own)
		for _, c := range chain[min(1, len(chain)):] {
			if c == file && !seen[l.Name] {
				seen[l.Name] = true
				extending = append(extending, l.Name)
			}
		}
	}
	ps, _, _ := modelAssets(disk, model)
	for _, p := range ps {
		for _, k := range p.Classes {
			if k.Assumptions == "" {
				continue
			}
			chain := extendsChain(c, resolve(dir, k.Assumptions))
			if slices.Contains(chain, file) && !seen["class:"+k.Name] {
				seen["class:"+k.Name] = true
				extending = append(extending, k.Name)
			}
		}
	}
	return extending, baseLine
}
