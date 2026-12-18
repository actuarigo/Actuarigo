//go:build audit

package compile

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

func TestAuditOpenVM20IndexedGuaranteeNoModeledReserves(t *testing.T) {
	dir := t.TempDir()
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	data := filepath.Clean(filepath.Join(vm20Dir, "../../us_stat"))
	assumptions := write(t, dir, "indexed.yaml", "format_version: 2\nextends: "+filepath.Join(data, "fixture_iul_assumptions.yaml")+`
indexed_universal_life:
  secondary_guarantees:
    - {name: specified, kind: specified_premium, to_age: 84, specified_premium_annual: 2800, catch_up: not_allowed}
`)
	rows := strings.Split(read(filepath.Join(data, "fixture_iul_reserve.csv")), "\n")
	var record string
	for _, row := range rows {
		if strings.HasPrefix(row, "IUL_V_M40,") {
			// Fund the contractual premiums enough to pass the actual DET
			// when the secondary guarantee is elected nonmaterial.
			const premium = ",annual,55,3500,"
			if !strings.Contains(row, premium) {
				t.Fatal("indexed fixture premium moved")
			}
			record = strings.Replace(row, premium, ",annual,55,20000,", 1)
		}
	}
	if record == "" {
		t.Fatal("missing indexed fixture record")
	}
	inforce := write(t, dir, "indexed.csv", rows[0]+"\n"+record+"\n")
	proj := read(filepath.Join(vm20Dir, "projection.yaml"))
	paths := regexp.MustCompile(`(: )([^ ,{}\r\n]+\.(?:yaml|csv))`)
	proj = paths.ReplaceAllStringFunc(proj, func(match string) string {
		return ": " + filepath.Join(vm20Dir, strings.TrimPrefix(match, ": "))
	})
	oldLine := "  - name: vm20_ulsg\n    product: ul\n    inforce: " + filepath.Join(data, "fixture_vm20_ulsg.csv") + "\n    inforce_layout: " + filepath.Join(data, "../inforce/actuarigo_ul.yaml") + "\n    assumptions: " + filepath.Join(vm20Dir, "ulsg.yaml")
	newLine := "  - name: vm20_ulsg\n    product: iul\n    inforce: " + inforce + "\n    inforce_layout: " + filepath.Join(data, "../inforce/actuarigo_iul.yaml") + "\n    assumptions: " + assumptions
	if !strings.Contains(proj, oldLine) {
		t.Fatal("missing guarantee line in projection fixture")
	}
	file := write(t, dir, "projection.yaml", strings.Replace(proj, oldLine, newLine, 1))
	solveHook(t, func(solveCall) float64 { return 1000 })
	const group = "ub/ulsg"
	var npr [2]float64
	for j, excluded := range []bool{false, true} {
		model, err := runner.LoadModel(runner.Options{Projection: file, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
			c.SetCertified = []string{group}
			if excluded {
				c.NonMaterialSG = []string{group}
			}
		})
		_, _, rep := vm20Run(t, setup, model)
		_, parts := vm20GroupOf(t, rep, "minimum", group)
		if len(parts) != 1 || parts[0].NPR <= 0 {
			t.Fatalf("%s did not return the indexed minimum reserve: %+v", group, parts)
		}
		part := parts[0]
		if part.HasDR == excluded || part.HasSR {
			det := vm20Out(t, rep, "us_stat/vm20.det_ok/unit="+group)
			t.Fatalf("excluded=%t: wrong control gates DR=%t SR=%t DET=%+v", excluded, part.HasDR, part.HasSR, det)
		}
		npr[j] = part.NPR
		t.Logf("excluded=%t DR=%t SR=%t indexed NPR %.8f", excluded, part.HasDR, part.HasSR, npr[j])
	}
	// The fixed-terms policy deliberately has distinct §3.B.5 and basic
	// reserve bases. The 2026 VM-20 §3.B.5 excludes IUL when neither modeled
	// reserve is computed. This probes for the route switch, not its amount.
	if math.Abs(npr[0]-npr[1]) < 1e-7 {
		t.Error("excluding both modeled reserves did not switch the indexed policy off the §3.B.5 NPR")
	}
}

func TestAuditOpenVM20NonGuaranteedYRTBridge(t *testing.T) {
	// The synthetic term treaty, classified as non-guaranteed
	// (rates_not_guaranteed: true), with no known impairment or other
	// arrangements. The status file (2026-12-06, group 103) records that
	// the treaty input could not convey that distinction; the opt-in key
	// does (owner, 2026-12-09). Under 2026 VM-20 §8.C.18 the ceded DR/SR are
	// the unceded DR/SR minus the §8.B credit on this single treaty
	// without margins.
	dir := t.TempDir()
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	data := filepath.Clean(filepath.Join(vm20Dir, "../../us_stat"))
	treaty := read(filepath.Join(data, "fixture_vm20_reinsurance.yaml"))
	treaty = strings.Replace(treaty, "    nar_basis: death_benefit\n", "    nar_basis: death_benefit\n    rates_not_guaranteed: true\n", 1)
	treaty = strings.Replace(treaty, "table: ../yrt_rates_made_up.csv", "table: "+filepath.Join(data, "../yrt_rates_made_up.csv"), 1)
	if !strings.Contains(treaty, "rates_not_guaranteed: true") {
		t.Fatal("treaty fixture moved")
	}
	treatyFile := write(t, dir, "treaty.yaml", treaty)
	proj := read(filepath.Join(vm20Dir, "projection.yaml"))
	paths := regexp.MustCompile(`(: )([^ ,{}\r\n]+\.(?:yaml|csv))`)
	proj = paths.ReplaceAllStringFunc(proj, func(match string) string {
		return ": " + filepath.Join(vm20Dir, strings.TrimPrefix(match, ": "))
	})
	old := "reinsurance: " + filepath.Join(data, "fixture_vm20_reinsurance.yaml")
	if !strings.Contains(proj, old) {
		t.Fatal("missing treaty in projection fixture")
	}
	file := write(t, dir, "projection.yaml", strings.Replace(proj, old, "reinsurance: "+treatyFile, 1))
	m, err := runner.LoadModel(runner.Options{Projection: file, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_set": false}
	})
	_, _, rep := vm20Run(t, setup, m)
	const group = "tb/term"
	values := vm20Out(t, rep, "us_stat/vm20.npr/unit="+group)
	var credit float64
	for _, v := range values.Records {
		credit += v.Gross - v.Value
	}
	if credit <= 0 {
		t.Fatalf("term treaty NPR credit unavailable: %g, %s", credit, values.NotComputed)
	}
	_, before := vm20GroupOf(t, rep, "minimum_gross", group)
	_, after := vm20GroupOf(t, rep, "minimum", group)
	for _, parts := range [][]VM20Part{before, after} {
		if len(parts) != 1 || !parts[0].HasDR || !parts[0].HasSR {
			t.Fatalf("expected both modeled reserves for term: %+v", parts)
		}
	}
	for _, pair := range []struct {
		name       string
		gross, net float64
	}{
		{"DR", before[0].DR, after[0].DR},
		{"SR", before[0].SR, after[0].SR},
	} {
		if want := pair.gross - credit; math.Abs(pair.net-want) > .01 {
			t.Errorf("%s post-reinsurance = %.6f; pre = %.6f, NPR credit = %.6f, §8.C.18 post = %.6f", pair.name, pair.net, pair.gross, credit, want)
		}
	}
}
