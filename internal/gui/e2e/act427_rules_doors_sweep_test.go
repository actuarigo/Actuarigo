//go:build e2e && sweep

package e2e

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Every part that has a table page, made to vary by two and by three rules,
// each on a table of its own: every rule's arrow opens that rule's table, and a
// cell typed and saved there changes that one file, the assumptions as they
// were (ACT-427). The parts are the inputs of the pages themselves, the first
// and the last item of each list; the rules are written in each form the loader
// takes: on the part, and on the block or the item's value it is in. On the
// products and on a sensitivity that sets the same. ACT427_LINES names lines,
// ACT427_KEY part of a key, ACT427_REPORT a file for what each did.
func TestRuleTableDoorsKeepTheRest(t *testing.T) {
	all := []string{"endowment", "rterm", "rwl", "rpre", "fia", "fiag", "fda", "fdag", "ul", "ulsg", "iul", "iswl", "spia", "endowment+", "rterm+", "fia+", "fda+", "ul+"}
	if s := os.Getenv("ACT427_LINES"); s != "" {
		all = strings.Split(s, ",")
	}
	var mu sync.Mutex
	var report []string
	arrows := 0
	var tried sync.Map
	t.Run("walk", func(t *testing.T) {
		for _, name := range all {
			t.Run(name, func(t *testing.T) {
				lines, n := walkRuleDoors(t, name, &tried, regexp.MustCompile(regexp.QuoteMeta(os.Getenv("ACT427_KEY"))))
				mu.Lock()
				defer mu.Unlock()
				report, arrows = append(report, lines...), arrows+n
			})
		}
	})
	slices.Sort(report)
	if p := os.Getenv("ACT427_REPORT"); p != "" {
		os.WriteFile(p, []byte(strings.Join(report, "\n")+"\n"), 0o644)
	}
	t.Logf("%d parts by rules, %d arrows", len(report), arrows)
	if os.Getenv("ACT427_LINES")+os.Getenv("ACT427_KEY") == "" && arrows < 2050 { // (2,145 on 2026-12-24)
		t.Errorf("the walk is too short: %d arrows", arrows)
	}
}
