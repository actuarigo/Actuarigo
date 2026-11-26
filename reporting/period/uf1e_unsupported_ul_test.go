package period

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestStatutoryCloseLeavesOutUnsupportedULOptionC(t *testing.T) {
	base := unvaluedClose(t, nil)
	c := unvaluedWant{
		unvaluedCase: unvaluedCase{
			name: "option C", block: "a_ulsg", line: "a_ulsg",
			add: func(t *testing.T, dir string) {
				fixture := readText(t, "../../testdata/us_stat/fixture_vm20_ulsg.csv")
				rows := strings.Split(strings.TrimSpace(fixture), "\n")
				header, fields := strings.Split(rows[0], ","), strings.Split(rows[1], ",")
				option := slices.Index(header, "db_option")
				age := slices.Index(header, "issue_age")
				fields[0], fields[option] = "UF4_OPTION_C", "C"
				records := filepath.Join(dir, "inforce/ul_with_option_c.csv")
				write(t, records, strings.TrimSpace(fixture)+"\n"+strings.Join(fields, ",")+"\n")
				proj := filepath.Join(dir, "projection.yaml")
				write(t, proj, strings.Replace(readText(t, proj), "../../us_stat/fixture_vm20_ulsg.csv", "inforce/ul_with_option_c.csv", 1))

				o := runner.Options{Projection: proj, Lines: "a_ulsg", Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1}
				if err := runner.Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "UF4_OPTION_C: death benefit option C is not yet supported for product ul") {
					t.Fatalf("ordinary projection accepted option C: %v", err)
				}
				model, err := runner.LoadModel(o)
				if err != nil {
					t.Fatal(err)
				}
				rejected, err := model.Records("a_ulsg", func(*projection.ModelPoint) error { return nil })
				if err != nil || len(rejected) != 1 || rejected["UF4_OPTION_C: death benefit option C is not yet supported for product ul"] != 1 {
					t.Fatalf("ordinary model records: rejected %v, %v", rejected, err)
				}

				// An invalid numeric age still rejects even on an option C
				// row during statutory record enumeration.
				fields[0], fields[age] = "UF4_BAD_AGE", "bad"
				valid := readText(t, records)
				write(t, records, valid+strings.Join(fields, ",")+"\n")
				o.StatutoryValuation = true
				model, err = runner.LoadModel(o)
				if err != nil {
					t.Fatal(err)
				}
				inspected := 0
				rejected, err = model.Records("a_ulsg", func(mp *projection.ModelPoint) error {
					if mp.UniversalLife.DBOption == projection.DBReturnOfPremium {
						inspected++
					}
					return nil
				})
				if err != nil || inspected != 1 || len(rejected) != 1 {
					t.Fatalf("statutory enumeration: inspected %d, rejected %v, %v", inspected, rejected, err)
				}
				for why, count := range rejected {
					if count != 1 || !strings.Contains(why, "UF4_BAD_AGE") {
						t.Fatalf("statutory enumeration rejected %v", rejected)
					}
				}
				write(t, records, valid)
			},
		},
		reason: "Actuarigo does not project death benefit option C",
		method: "VM-20", count: 1, valued: 4,
	}
	c.sentence = "1 universal life record issued 2021-03-01 is not valued: " + c.reason + "."
	got := unvaluedClose(t, &c.unvaluedCase)
	checkUnvalued(t, base, got, c, "us_stat", []string{"us_stat/reserve_entity/entity=a", "us_stat/reserve_pre_entity/entity=a"})
	results, err := got.p.CloseResults()
	if err != nil {
		t.Fatal(err)
	}
	want := []compile.EntityNotValued{{Basis: "us_stat", Entity: "a", Reason: c.reason, Count: 1, Text: c.sentence}}
	if !slices.Equal(results.EntityNotValued, want) {
		t.Errorf("entity's records not valued: %+v, want %+v", results.EntityNotValued, want)
	}
}
