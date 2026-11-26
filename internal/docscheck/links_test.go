// Package docscheck holds the checks that keep the user documentation
// (docs/actuarial/ and the root README.md) true: every link resolves
// (links_test.go), every product overview has the documentation skill's
// layout (layout_test.go), and every overview's worked example matches the
// engine (examples_test.go). It is test-only.
package docscheck

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// The documents in the repository.
const (
	repoDocs   = "../../docs/actuarial"
	repoReadme = "../../README.md"
)

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	// linkRe finds inline links and their targets: [text](target) or
	// [text](target "title"). Images match too (the ! is not checked).
	linkRe = regexp.MustCompile(`\[((?:[^\[\]]|\[[^\[\]]*\])*)\]\(([^()\s]+)(\s+"[^"]*")?\)`)
	idRe   = regexp.MustCompile(`<a\s+(?:id|name)="([^"]+)"\s*>`)
)

// CheckLinks checks every relative link in the documents under dir and in
// the extra files: each target file must exist, and an anchor in a Markdown
// target must be one of its headings or <a id> anchors. Web and mail links
// are not checked. A file under dir that skip reports (its path relative
// to dir, with slashes) is not checked itself; links to it still are.
func CheckLinks(dir string, skip func(rel string) bool, extra ...string) error {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".md") {
			rel, _ := filepath.Rel(dir, p)
			if skip == nil || !skip(filepath.ToSlash(rel)) {
				files = append(files, p)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	files = append(files, extra...)
	anchors := map[string]map[string]bool{} // by file, cached
	anchorsOf := func(p string) (map[string]bool, error) {
		if a, ok := anchors[p]; ok {
			return a, nil
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		a := Anchors(string(body))
		anchors[p] = a
		return a, nil
	}
	var errs []error
	for _, p := range files {
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines := splitLines(string(body))
		forEachProse(lines, func(i int) {
			for _, target := range links(lines[i]) {
				if err := checkLink(p, target, anchorsOf); err != nil {
					rel, err2 := filepath.Rel(dir, p)
					if err2 != nil || strings.HasPrefix(rel, "..") {
						rel = p
					}
					errs = append(errs, fmt.Errorf("%s line %d: %s: %w", filepath.ToSlash(rel), i+1, target, err))
				}
			}
		})
	}
	return errors.Join(errs...)
}

// checkLink checks one link target from the file at from.
func checkLink(from, target string, anchorsOf func(string) (map[string]bool, error)) error {
	if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
		return nil
	}
	path, anchor, _ := strings.Cut(target, "#")
	file := from
	if path != "" {
		p, err := url.PathUnescape(path)
		if err != nil {
			return err
		}
		file = filepath.Join(filepath.Dir(from), filepath.FromSlash(p))
		info, err := os.Stat(file)
		if err != nil {
			return errors.New("no such file")
		}
		if info.IsDir() {
			if anchor != "" {
				return errors.New("an anchor in a directory")
			}
			return nil
		}
	}
	if anchor == "" || !strings.HasSuffix(file, ".md") {
		return nil
	}
	a, err := anchorsOf(file)
	if err != nil {
		return err
	}
	if !a[anchor] {
		return errors.New("no such anchor")
	}
	return nil
}

// Anchors lists a Markdown document's anchors: its headings' (as GitHub
// makes them, repeats numbered) and its <a id> and <a name> anchors.
func Anchors(doc string) map[string]bool {
	out := map[string]bool{}
	seen := map[string]int{}
	lines := splitLines(doc)
	forEachProse(lines, func(i int) {
		if m := headingRe.FindStringSubmatch(lines[i]); m != nil {
			out[uniqueSlug(Slug(m[2]), seen)] = true
		}
		for _, m := range idRe.FindAllStringSubmatch(lines[i], -1) {
			out[m[1]] = true
		}
	})
	return out
}

// uniqueSlug is GitHub's anchor for a slug that may repeat: -1, -2 … on
// the later ones.
func uniqueSlug(s string, seen map[string]int) string {
	n := seen[s]
	seen[s] = n + 1
	if n == 0 {
		return s
	}
	return fmt.Sprintf("%s-%d", s, n)
}

// Slug is GitHub's anchor for a heading's text: lower case, inline markup
// dropped, every character but letters, digits, _ and - removed, spaces
// made hyphens.
func Slug(text string) string {
	text = linkRe.ReplaceAllString(text, "$1")
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fenceOf is the fence a line opens or closes (``` or ~~~), or "".
func fenceOf(trim string) string {
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(trim, f) {
			return f
		}
	}
	return ""
}

// forEachProse calls fn with the index of every line outside fenced code.
func forEachProse(lines []string, fn func(i int)) {
	fence := ""
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if f := fenceOf(trim); f != "" && (fence == "" || strings.HasPrefix(trim, fence)) {
			if fence == "" {
				fence = f
			} else {
				fence = ""
			}
			continue
		}
		if fence == "" {
			fn(i)
		}
	}
}

// links returns the targets of the inline links on a line, code spans
// left out.
func links(line string) []string {
	line = stripCodeSpans(line)
	var out []string
	for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
		out = append(out, m[2])
	}
	return out
}

// stripCodeSpans blanks `code` spans, whose brackets are not links.
func stripCodeSpans(line string) string {
	var b strings.Builder
	in := false
	for _, r := range line {
		if r == '`' {
			in = !in
			b.WriteRune(' ')
			continue
		}
		if in {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}
