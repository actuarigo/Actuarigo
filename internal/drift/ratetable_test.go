package drift

import (
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ---- Rate tables == the rates they replace (SPEC_E1c) -------------------

// For a golden line: its basis with a vector or rule list replaced by a rate
// table holding the same rates projects as the basis as it is, byte for
// byte under amd64. A table with no key columns is the vector; a table keyed
// by plan_code is the rule list on plan.
func TestRateTableEqualsRates(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, run, line, file string
		old, new              string
		table, csv            string
	}{
		{
			name: "ul lapse", run: "av", line: "ul", file: "liability_assumptions_ul.yaml",
			old:   "  rates_by_policy_year: [0.07, 0.06, 0.05, 0.045, 0.04, 0.035, 0.03, 0.03, 0.03, 0.03, 0.025]\n",
			new:   "  rates_table: lapse_ul.csv\n",
			table: "lapse_ul.csv",
			csv:   "policy_year,rate\n1,0.07\n2,0.06\n3,0.05\n4,0.045\n5,0.04\n6,0.035\n7,0.03\n8,0.03\n9,0.03\n10,0.03\n11,0.025\n",
		},
		{
			name: "fda partial withdrawals", run: "alm", line: "fda", file: "liability_assumptions_fda.yaml",
			old:   "    partial_withdrawal_by_policy_year: [0.00, 0.02]",
			new:   "    partial_withdrawal_table: pw_fda.csv",
			table: "pw_fda.csv",
			csv:   "rate,policy_year\n0,1\n0.02,2\n",
		},
		{
			name: "fda lapse by plan", run: "alm", line: "fda", file: "liability_assumptions_fda.yaml",
			old: "  rates_by_policy_year:\n    - {plan: SPDA5, value: [0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08]}\n" +
				"    - {value: [0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08]}\n",
			new:   "  rates_table: {file: lapse_fda.csv, columns: {PLAN: plan_code}}\n",
			table: "lapse_fda.csv",
			csv: "PLAN,policy_year,rate\n" + yearRows("SPDA5", 0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08) +
				yearRows("SPDA7", 0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var r goldenRun
			for _, g := range goldenRuns {
				if g.name == c.run {
					r = g
				}
			}
			base, table := newVariant(t), newVariant(t)
			body := table.read(t, c.file)
			if !strings.Contains(body, c.old) {
				t.Fatalf("%s: no %q", c.file, c.old)
			}
			table.write(t, c.file, strings.Replace(body, c.old, c.new, 1))
			table.write(t, c.table, c.csv)
			opts := func(o *runner.Options) { o.Lines, o.Financials, o.Sensitivities = c.line, "none", "" }
			want := base.run(t, r, opts)
			got := table.run(t, r, opts)
			d, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			check(t, "rate table/"+c.name, d)
		})
	}
}

// yearRows are a table's rows for one plan, by policy year.
func yearRows(plan string, rates ...float64) string {
	var b strings.Builder
	for i, x := range rates {
		b.WriteString(plan + "," + strconv.Itoa(i+1) + "," + strconv.FormatFloat(x, 'g', -1, 64) + "\n")
	}
	return b.String()
}
