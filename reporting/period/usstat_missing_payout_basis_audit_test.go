package period

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A closed block of legacy payout annuities has no calculated reserve if the
// product's basis is blank. Leave the close runnable, but do not report its
// seven omitted policies as valued or turn their absent reserve into zero.
func TestAuditUSStatMissingPayoutBasisIsNotValued(t *testing.T) {
	for _, tc := range []struct {
		name  string
		basis bool
	}{{"control", true}, {"blank_basis", false}} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, dir := usStatFixture(t)
			raw := readText(t, m.Projection)
			start := strings.Index(raw, "  - name: us_spia\n")
			end := strings.Index(raw, "  - name: us_fda\n")
			list := strings.Index(raw, "lines_of_business:\n")
			if list < 0 || start < list || end < start {
				t.Fatal("the payout line is no longer in the expected fixture position")
			}
			line := raw[start:end]
			const basisRow = "    reserve_method: us_stat\n    statutory_basis: ../../us_stat/fixture_basis.yaml\n"
			if !strings.Contains(line, basisRow) {
				t.Fatal("the payout fixture no longer has its legacy basis")
			}
			if !tc.basis {
				line = strings.Replace(line, basisRow, "", 1)
			}
			write(t, m.Projection, raw[:list]+"lines_of_business:\n"+line)
			write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: annuity, entity: us_legacy, fungibility: pooled, lines: [us_spia]}\n")
			val := filepath.Join(dir, "valuations/us_stat.yaml")
			settings := strings.Replace(readText(t, val), "horizon_years: 15", "horizon_years: 1", 1)
			write(t, val, settings+"entities: [us_legacy]\n")
			p, res := closeOf(t, folderOf(t, m, "us_stat"), m, "2026-01-31", "none", false)
			if len(res.Open) != 0 || len(res.Failed) != 0 {
				t.Fatalf("the close must complete without open requirements or failures: open %v, failed %v", res.Open, res.Failed)
			}
			report, err := p.CloseResults()
			if err != nil {
				t.Fatal(err)
			}
			var notValued int
			for _, record := range report.EntityNotValued {
				if record.Entity == "us_legacy" {
					notValued += record.Count
				}
			}
			requirements := information(t, p)
			blockPath := filepath.Join(p.Dir, "results", "us_stat__legacy_reserve__block-annuity.scalars.yaml")
			rawReserve, err := os.ReadFile(blockPath)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if tc.basis {
				if notValued != 0 || !strings.Contains(requirements, "\n  valued: 7\n") || !strings.Contains(string(rawReserve), "\n  value: ") || strings.Contains(string(rawReserve), "\n  value: 0.0\n") {
					t.Errorf("control should value all seven payouts at a nonzero reserve. Not valued %d; requirements %s; reserve %s", notValued, requirements, rawReserve)
				}
				return
			}
			if notValued != 7 || strings.Contains(requirements, "\n  valued: 7\n") {
				t.Errorf("blank basis should report seven omitted policies, not zero omissions. Not valued %d; requirements %s", notValued, requirements)
			}
			for _, name := range []string{"legacy_reserve__block-annuity", "reserve__block-annuity", "reserve_entity__entity-us_legacy"} {
				raw, err := os.ReadFile(filepath.Join(p.Dir, "results", "us_stat__"+name+".scalars.yaml"))
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if strings.Contains(string(raw), "\n  value: ") {
					t.Errorf("blank basis should not publish a calculated reserve for %s: %s", name, raw)
				}
			}
		})
	}
}
