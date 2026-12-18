package runner

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	blockLineStart = regexp.MustCompile(`^(\s*)- name:`)
	flowLine       = regexp.MustCompile(`^\s*- \{name:.*\}\s*$`)
)

// withPVReserves gives each line of a projection file a test wrote that
// names no reserve method reserve_method: pv_cash_flows, as the run-wide
// reserve file of testdata/reserves/reserves.yaml gave it before the
// reserve method became a key of the product (PJ1b); the file is
// rewritten in place and its path returned. A file outside the test's own
// temporary folders (testdata/, say) is returned as it is: its lines name
// their own.
func withPVReserves(t testing.TB, proj string) string {
	t.Helper()
	return withReserveKeys(t, proj, "reserve_method: pv_cash_flows")
}

// ownTemp reports whether path is inside the test's own temporary folders
// (the parent of its t.TempDir()s), so that withReserveKeys never rewrites a
// repository file, wherever the checkout is.
func ownTemp(t testing.TB, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	root := filepath.Dir(t.TempDir())
	rel, err := filepath.Rel(root, abs)
	return err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

// withReserveKeys is withPVReserves with the reserve keys given ("key:
// value"), the first of them reserve_method.
func withReserveKeys(t testing.TB, proj string, keys ...string) string {
	t.Helper()
	if !ownTemp(t, proj) {
		return proj
	}
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	var out []string
	inLines, entry, has, indent := false, false, false, ""
	end := func() {
		if entry && !has {
			for _, k := range keys {
				out = append(out, indent+"  "+k)
			}
		}
		entry = false
	}
	for _, l := range lines {
		top := l != "" && l[0] != ' ' && l[0] != '-' && l[0] != '#'
		if top {
			end()
			inLines = strings.HasPrefix(l, "lines_of_business:")
			out = append(out, l)
			continue
		}
		if !inLines {
			out = append(out, l)
			continue
		}
		if flowLine.MatchString(l) {
			end()
			if !strings.Contains(l, "reserve_method:") {
				i := strings.LastIndex(l, "}")
				l = l[:i] + ", " + strings.Join(keys, ", ") + l[i:]
			}
			out = append(out, l)
			continue
		}
		if m := blockLineStart.FindStringSubmatch(l); m != nil {
			end()
			entry, has, indent = true, false, m[1]
		} else if entry && strings.Contains(l, "reserve_method:") {
			has = true
		}
		if entry && strings.TrimSpace(l) == "" {
			end()
		}
		out = append(out, l)
	}
	end()
	if joined := strings.Join(out, "\n"); joined == string(raw) {
		return proj // already keyed: leave the file and its modified time alone
	} else if err := os.WriteFile(proj, []byte(joined), 0o644); err != nil {
		t.Fatal(err)
	}
	return proj
}

// withAnchoredReserves is withPVReserves with each line's opening reserve
// scaled to its ledger, as testdata/reserves/pv_anchored.yaml gave it.
func withAnchoredReserves(t testing.TB, proj string) string {
	t.Helper()
	return withReserveKeys(t, proj, "reserve_method: pv_cash_flows", "reserve_anchor: ledger")
}
