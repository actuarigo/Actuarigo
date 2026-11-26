package drift

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A keyed table is the one-file-per-cell rules: the term PLT golden line,
// its four sex × smoker rules replaced by one sex,smoker table built from
// the same four files, projects byte-identically (but for the
// mortality_table column, which prints the path).
func TestKeyedTableMatchesRules(t *testing.T) {
	t.Parallel()
	rules, keyed := newVariant(t), newVariant(t)
	var sb strings.Builder
	for i, c := range []struct{ key, file string }{
		{"M,NS", "male_nonsmoker"}, {"M,SM", "male_smoker"}, {"F,NS", "female_nonsmoker"}, {"F,SM", "female_smoker"},
	} {
		lines := strings.Split(strings.TrimSpace(keyed.read(t, "plt_tables/made_up_uw_"+c.file+"_anb.csv")), "\n")
		for len(lines) > 0 && strings.HasPrefix(lines[0], "#") {
			if i == 0 {
				sb.WriteString(lines[0] + "\n")
			}
			lines = lines[1:]
		}
		if i == 0 {
			sb.WriteString("sex,smoker," + lines[0] + "\n")
		}
		for _, l := range lines[1:] {
			sb.WriteString(c.key + "," + l + "\n")
		}
	}
	keyed.write(t, "plt_tables/made_up_uw_keyed_anb.csv", sb.String())
	const ruled = `  table:
    - {sex: male,   smoker: nonsmoker, value: plt_tables/made_up_uw_male_nonsmoker_anb.csv}
    - {sex: male,   smoker: smoker,    value: plt_tables/made_up_uw_male_smoker_anb.csv}
    - {sex: female, smoker: nonsmoker, value: plt_tables/made_up_uw_female_nonsmoker_anb.csv}
    - {sex: female, smoker: smoker,    value: plt_tables/made_up_uw_female_smoker_anb.csv}
`
	basis := keyed.read(t, "liability_assumptions_term_plt.yaml")
	if !strings.Contains(basis, ruled) {
		t.Fatal("test setup: the four sex × smoker rules are not in liability_assumptions_term_plt.yaml")
	}
	keyed.write(t, "liability_assumptions_term_plt.yaml", strings.Replace(basis, ruled, "  table: plt_tables/made_up_uw_keyed_anb.csv\n", 1))
	var r goldenRun
	for _, g := range goldenRuns {
		if g.name == "plt" {
			r = g
		}
	}
	opts := func(o *runner.Options) {
		o.Lines, o.Financials, o.Sensitivities = "term_plt,term_plt_every_jump", "none", ""
	}
	want, got := rules.run(t, r, opts), keyed.run(t, r, opts)
	ignore := func(file, column string) bool { return provenance(file, column) || column == "mortality_table" }
	diff, err := treeDiff(want, got, comparison{tol: 0, ignore: ignore, paths: true})
	if err != nil {
		t.Fatal(err)
	}
	if diff != "" {
		t.Errorf("the keyed table projects differently from the rules:\n%s", diff)
	}
}
