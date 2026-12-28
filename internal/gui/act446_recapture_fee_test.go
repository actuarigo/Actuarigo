package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two of a treaty's keys that do not go together, one read per policy, are
// listed at the treaty in the page's words (ACT-446): for a file as edited,
// one on disk, one whose keys are in the file it extends, and beside another
// of the line's files that does not load.
func TestAct446UnfinishedListed(t *testing.T) {
	const coins = "treaties:\n  - {name: c, form: coinsurance, quota_share: 0.1, allowance_pct_of_premium_by_policy_year: [], "
	const want = "treaty c: a ceding commission is paid when the treaty starts: set Takes effect to the valuation date or a date, or clear the commission"
	s, path := reinsModel(t, "ul", coins+"initial_ceding_commission: [{sex: M, value: 1}, {value: 2}]}\n")
	listed := func(where string, files []reinsCheckFile, others int) {
		t.Helper()
		got := postReinsCheck(t, s, reinsCheckReq{Line: "ul_pool", Files: files})
		n := 0
		for _, m := range got.Errors {
			if m.Treaty == "c" && m.Text == want {
				n++
			}
		}
		if got.OK || n != 1 || len(got.Errors) != 1+others {
			t.Errorf("%s: %+v, want once %q and %d others", where, got.Errors, want, others)
		}
	}
	listed("on disk", nil, 0)
	listed("as edited", []reinsCheckFile{{Path: path, Values: apiGetDoc(t, s, docReinsurance, path, "").Values}}, 0)
	dir := filepath.Dir(path)
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	listed("in the file extended", []reinsCheckFile{{Path: write("over.yaml", "extends: "+filepath.Base(path)+"\n")}}, 0)
	bad := write("bad.yaml", strings.Replace(coins, "name: c", "name: d", 1)+"recapture_fee: -1}\n")
	listed("before a file that does not load", []reinsCheckFile{{Path: path}, {Path: bad}}, 1)
	listed("after it", []reinsCheckFile{{Path: bad}, {Path: path}}, 1)
}
