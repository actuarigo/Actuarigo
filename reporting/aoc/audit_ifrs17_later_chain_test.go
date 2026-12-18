//go:build audit

package aoc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

const auditS4D4 = "2026-10-31"

func auditS4Chain(t *testing.T, payout bool, name string, edit func(*testing.T, string)) *csmChain {
	t.Helper()
	root := t.TempDir()
	if ext := os.Getenv("IFRS17_S4_RUNS"); ext != "" {
		root = filepath.Join(ext, name)
		if err := os.Mkdir(root, 0755); err != nil {
			t.Fatal(err)
		}
		t.Logf("close material: %s", root)
	}
	return newCSMChainAt(t, root, payout, 2, edit)
}

func auditS4Roll(t *testing.T, dir string, months int, date string) {
	t.Helper()
	rolledInforce(months)(t, dir)
	if dirBase := filepath.Base(dir); dirBase == "payout" && date == auditS4D4 {
		v := filepath.Join(dir, "valuations", "ifrs17.yaml")
		write(t, v, auditS4Read(t, v)+"  2026-10-31: {market: ../../market/2026-10-31.yaml}\n")
	}
}

func TestAuditIFRS17PayoutLaterChain(t *testing.T) {
	c := auditS4Chain(t, true, "payout", nil)
	c.closes(t, csmClose{date: csmD1},
		csmClose{date: csmD2, edit: rolledInforce(3)},
		csmClose{date: csmD3, edit: rolledInforce(3)},
		csmClose{date: auditS4D4, edit: func(t *testing.T, dir string) { auditS4Roll(t, dir, 3, auditS4D4) }})
	for i := range c.ps {
		c.handCSM(t, i)
	}
	for _, u := range sortedUnits(units(t, c.ps[3])) {
		for _, name := range []string{"new", "experience", "non_economic", "premium_experience"} {
			if got := csmItems(t, c.ps[3], u)[name]; !zeroItem(got) {
				t.Errorf("current curve only, %s %s %.9f", u, name, got)
			}
		}
	}
}

func TestAuditIFRS17LifeLaterChain(t *testing.T) {
	high, normal := "[0.9]", "[0.08, 0.06, 0.05, 0.04, 0.03]"
	c := auditS4Chain(t, false, "life", nil)
	c.close(t, csmClose{date: csmD1})
	c.close(t, csmClose{date: csmD2, edit: mixedClose2(high)})
	second := inforceFiles(t, c.dir)
	c.close(t, csmClose{date: csmD3, edit: func(t *testing.T, dir string) {
		rolledInforce(3)(t, dir)
		wlLapse(t, dir, high, normal)
		// Same curve level, with only its valuation date advanced.
		p := filepath.Join(dir, "market", csmD3+".yaml")
		write(t, p, strings.ReplaceAll(auditS4Read(t, filepath.Join(dir, "market", csmD2+".yaml")), csmD2, csmD3))
	}})
	third := inforceFiles(t, c.dir)
	c.close(t, csmClose{date: auditS4D4, edit: rolledInforce(3)})
	fourth := inforceFiles(t, c.dir)
	made := 0
	for _, u := range sortedUnits(units(t, c.ps[1])) {
		if !strings.Contains(u, "/whole_life/") {
			continue
		}
		a, b, d := csmItems(t, c.ps[0], u), csmItems(t, c.ps[1], u), csmItems(t, c.ps[2], u)
		if a["csm"] > 0 && b["loss_component"] > 0 && d["csm"] > 0 {
			made++
			t.Logf("%s first CSM %.2f second LC %.2f reversal %.2f third CSM %.2f fourth CSM %.2f", u, a["csm"], b["loss_component"], d["lc_reversal"], d["csm"], csmItems(t, c.ps[3], u)["csm"])
		}
	}
	if made == 0 {
		t.Error("no whole life group finished the loss-and-reversal cycle")
	}
	orig := map[string][2]float64{}
	for _, u := range sortedUnits(units(t, c.ps[3])) {
		orig[u] = [2]float64{csmItems(t, c.ps[2], u)["csm"], csmItems(t, c.ps[3], u)["csm"]}
	}
	for i := range c.ps {
		c.handCSM(t, i)
	}
	// Restate April premiums and record both downstream dates' state.
	dates := []string{csmD2, csmD3, auditS4D4}
	files := []map[string]string{second, third, fourth}
	for i, date := range dates {
		p, err := c.f.Reopen(date, "audit restatement of April premiums")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			idx, err := period.Scan(filepath.Dir(p.Dir))
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range dates[1:] {
				entry, ok := idx.Get(d)
				if !ok {
					t.Fatalf("later close %s not visible", d)
				}
				t.Logf("after reopening April: %s state %s, %s", d, entry.State, entry.Note)
				if entry.State != period.StateNeedsRerun {
					t.Errorf("%s should need re-run, got %s", d, entry.State)
				}
			}
		}
		restoreFiles(t, files[i])
		setValuationDate(t, c.dir, date)
		if i == 0 {
			replaceIn(t, filepath.Join(c.dir, "actuals", csmD2+".csv"), "wl,,premiums,15200.00", "wl,,premiums,25200.00")
			wlLapse(t, c.dir, normal, high)
		} else if i == 1 {
			wlLapse(t, c.dir, high, normal)
		}
		if err := p.Refresh(c.model.Files); err != nil {
			t.Fatal(err)
		}
		c.run(t, p)
		if err := p.Sign("Audit"); err != nil {
			t.Fatal(err)
		}
		if c.ps[i+1], err = c.f.Get(date); err != nil {
			t.Fatal(err)
		}
		if _, err = c.f.Verify(context.Background(), date); err != nil {
			t.Fatal(fmt.Errorf("verify %s: %w", date, err))
		}
	}
	for _, u := range sortedUnits(units(t, c.ps[3])) {
		if was := orig[u]; strings.Contains(u, "/whole_life/") {
			t.Logf("%s downstream CSM July %.2f -> %.2f, October %.2f -> %.2f", u, was[0], csmItems(t, c.ps[2], u)["csm"], was[1], csmItems(t, c.ps[3], u)["csm"])
		}
	}
}

func auditS4Read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
