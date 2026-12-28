package invariants

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// Two adjacent funds straddle exhaustion at duration 95. Reconstructing the
// fund from a weighted total reverses their outcomes at these policy counts.
// M2 and L convert the free fund to additions, leaving debt above collateral.
func TestISWLSnapshotRestart(t *testing.T) {
	tp := templateNamed(t, "iswl_loans")
	m := newModel(t)
	interest, index := shiftScenarios(t, m)
	var src record
	for _, r := range tp.records {
		if r["id"] == "ISWL_SINGLE_F60" {
			src = r
			break
		}
	}
	if src == nil {
		t.Fatal("missing ISWL single premium fixture")
	}
	var records []record
	for _, c := range []struct{ id, count, fund, guarantee, debt string }{
		{"U-1C29", "29", "45964.512698658276", "4550000", "0"},
		{"U0C27", "27", "45964.51269865828", "4550000", "0"},
		{"M2", "20", "15000000", "4550000", "13500000"},
		{"L", "1", "4600000", "4000000", "4140000"},
	} {
		r := src.clone()
		r["id"], r["issue_date"], r["policy_count"] = c.id, "2021-03-15", c.count
		r["account_value"], r["guaranteed_fund"], r["loan_balance"] = c.fund, c.guarantee, c.debt
		records = append(records, r)
	}
	p := projectionSpec{file: "boundary.yaml", valuation: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), horizon: 2,
		lines: []genLine{{tp: tp, records: records, basis: rollBasis(t, m, tp), reinsurance: "none", reserveMethod: "account_value"}}}
	m.writeProjection(t, p)
	first := m.run(t, p.file, runOpts{detail: true})
	opts := runner.Options{Projection: m.path(p.file), Nonforfeiture: m.path("nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Batch: batch, Log: io.Discard}
	if err := runner.RollSnapshot(opts, 1, m.dir); err != nil {
		t.Fatal(err)
	}

	base := m.path("rolled/" + tp.name + "/inforce_t1")
	_, snapshot, err := readRecords(base+".csv", base+"_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot) != len(records) {
		t.Fatalf("wrote %d of %d survivors", len(snapshot), len(records))
	}
	for _, r := range snapshot {
		checkSnapshotBalances(t, first, tp, r)
		if r["id"] != "M2" && r["id"] != "L" {
			continue
		}
		fund, debt, collateral := num(r["account_value"]), num(r["loan_balance"]), num(r["loan_collateral"])
		if debt <= fund || collateral > fund || collateral <= 0 {
			t.Errorf("%s: expected debt above fund with valid collateral, got debt %g, fund %g, collateral %g", r["id"], debt, fund, collateral)
		}
	}
	p.file, p.valuation, p.interest, p.index = "restart.yaml", time.Date(2028, 3, 31, 0, 0, 0, 0, time.UTC), interest, index
	m.writeProjection(t, p)
	body := strings.ReplaceAll(m.read(t, p.file), "gen/restart_"+tp.name, "rolled/"+tp.name+"/inforce_t1")
	m.write(t, p.file, body)
	second := m.run(t, p.file, runOpts{detail: true})
	if got := rejected(t, second); got[tp.name] != 0 {
		t.Fatal(rejectReasons(t, filepath.Join(second, tp.name, "rejected_records.csv")))
	}
	for _, r := range records {
		t.Run(r["id"], func(t *testing.T) {
			file := filepath.Join(tp.name, r["id"]+"_cashflows.csv")
			a, b := filepath.Join(first, file), filepath.Join(second, file)
			if d := shiftedDiff(a, b, ""); d != "" {
				t.Error(d)
			}
			// The general relation excludes reserves. This reserve is account
			// value, so it too must reproduce on restart.
			x, err := readCSVFile(a)
			if err != nil {
				t.Fatal(err)
			}
			y, err := readCSVFile(b)
			if err != nil {
				t.Fatal(err)
			}
			i, j := slices.Index(x[0], "reserve_eom"), slices.Index(y[0], "reserve_eom")
			if i < 0 || j < 0 || len(x) < 14 || len(y) < 13 {
				t.Fatal("missing reserve or incomplete detail")
			}
			for k := 1; k < len(x)-1; k++ {
				if k >= len(y) || !cellEqual(x[k+1][i], y[k][j], relTol, absTol) {
					t.Fatalf("reserve mismatch at restarted month %d", k)
				}
			}
			lives := slices.Index(x[0], "inforce_bom")
			if lives < 0 {
				t.Fatal("missing opening count")
			}
			if r["loan_balance"] == "0" {
				if (num(x[13][lives]) > 0) != (r["id"] == "U0C27") {
					t.Error("fixture no longer straddles exhaustion")
				}
			} else if num(x[2][lives]) <= 0 || num(x[3][lives]) != 0 {
				t.Error("expected survival to month two and exit then")
			}
		})
	}
}
