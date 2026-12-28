//go:build e2e

package e2e

// A named item's table by policy year (walk finding 51; owner,
// 2026-12-15): a cell edited stays as typed, is saved, reopens as saved,
// on a product and on a sensitivity, the item the sensitivity's own or
// one it takes from its base; putting the values back leaves the file as
// it was, and a sensitivity never writes its base. Each kind of named
// item with a list by policy year: expense and commission items, an index
// strategy of each kind (FIA and IUL) and the fixed strategy's declared
// rate, a lifetime income rider's utilization, a secondary guarantee's
// loads and charges, a treaty's allowance; and one of each kind of named
// list again with its list read from a CSV table file (PR #554's
// review). The first, a middle and the last row are typed over, key by
// key. Every step is checked against the file the item names: the grid
// opens with its numbers, the edit lands in it (on the sensitivity over
// the base's CSV, its copy in the sensitivity's tables folder; on the
// sensitivity's own, made its own through the page first, in place), and
// put back, the YAML and the table come back to their bytes, nothing else
// appearing in the sensitivity's folder. BYYEAR_MUTATE=skip-middle leaves
// the middle row as typed: every row must then fail.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// byYearCase is one item's list by policy year.
type byYearCase struct {
	name string
	p    isPage // the item's page (its file: the line's base)
	row  string // the list's row on the page
	// seed puts the list on three rows in the base, when it is not
	// (old → new in the base file).
	seed [2]string
	// anchor is the item's line in its file (the key read after it).
	anchor string
	// noSens: why the item has no sensitivity page.
	noSens string
}

// byYearLines are the lines the cases' sensitivity covers, with their
// base files.
var byYearLines = map[string]string{"endowment": "liability_assumptions_endowment.yaml", "fia": "liability_assumptions_fia.yaml",
	"iul": "liability_assumptions_iul.yaml", "fiag": "fia_glwb.yaml", "ulsg": "liability_assumptions_ulsg.yaml",
	"fdag": "fda_glwb.yaml"}

var byYearCases = []byYearCase{
	{"expense item", isPage{"expense item", "endowment", "expenses/3", ".kcostitem", "liability_assumptions_endowment.yaml"}, "rate_by_policy_year",
		[2]string{"      rate: 60.00\n      inflation: 0.02\n", "      rate_by_policy_year: [60, 62, 64]\n      inflation: 0.02\n"}, "name: Maintenance per policy\n", ""},
	{"commission item", isPage{"commission item", "fia", "commissions/1", ".kcostitem", "liability_assumptions_fia.yaml"}, "rate_by_policy_year",
		[2]string{"rate_by_policy_year: [0.0025]\n", "rate_by_policy_year: [0.0025, 0.002, 0.0015]\n"}, "name: Renewal commission on account value\n", ""},
	{"FIA cap strategy", isPage{"index strategy", "fia", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_fia.yaml"}, "cap_by_policy_year",
		[2]string{}, "name: SP500_CAP ", ""},
	{"FIA participation strategy", isPage{"index strategy", "fia", "strategies/1", "[data-strategy=SP500_PAR]", "liability_assumptions_fia.yaml"}, "participation_by_policy_year",
		[2]string{"participation_by_policy_year: [0.45, 0.40]\n", "participation_by_policy_year: [0.45, 0.4, 0.35]\n"}, "name: SP500_PAR ", ""},
	{"FIA spread strategy", isPage{"index strategy", "fia", "strategies/2", "[data-strategy=SP500_SPREAD]", "liability_assumptions_fia.yaml"}, "spread_by_policy_year",
		[2]string{"spread_by_policy_year: [0.02, 0.025]\n", "spread_by_policy_year: [0.02, 0.025, 0.03]\n"}, "name: SP500_SPREAD ", ""},
	{"FIA trigger strategy", isPage{"index strategy", "fia", "strategies/3", "[data-strategy=SP500_TRIGGER]", "liability_assumptions_fia.yaml"}, "trigger_rate_by_policy_year",
		[2]string{"trigger_rate_by_policy_year: [0.055, 0.05]\n", "trigger_rate_by_policy_year: [0.055, 0.05, 0.045]\n"}, "name: SP500_TRIGGER ", ""},
	{"FIA specified strategy", isPage{"index strategy", "fia", "strategies/7", "[data-strategy=SPEC_3Y]", "liability_assumptions_fia.yaml"}, "credit_by_policy_year",
		[2]string{"credit_by_policy_year: [0.12, 0.10]\n", "credit_by_policy_year: [0.12, 0.1, 0.08]\n"}, "name: SPEC_3Y ", ""},
	{"FIA monthly sum strategy", isPage{"index strategy", "fia", "strategies/9", "[data-strategy=SP500_SUM]", "liability_assumptions_fia.yaml"}, "monthly_cap_by_policy_year",
		[2]string{"monthly_cap_by_policy_year: [0.025, 0.02]\n", "monthly_cap_by_policy_year: [0.025, 0.02, 0.015]\n"}, "name: SP500_SUM ", ""},
	{"FIA fixed strategy", isPage{"fixed strategy", "fia", "fixed", "[data-fixed-account] [data-strategy]", "liability_assumptions_fia.yaml"}, "declared_rate_by_policy_year",
		[2]string{"declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n", "declared_rate_by_policy_year: [0.03, 0.0275, 0.025]\n"}, "name: FIXED ", ""},
	{"IUL cap strategy", isPage{"index strategy", "iul", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_iul.yaml"}, "cap_by_policy_year",
		[2]string{"cap_by_policy_year: [0.095, 0.09]\n", "cap_by_policy_year: [0.095, 0.09, 0.085]\n"}, "name: SP500_CAP ", ""},
	{"IUL participation strategy", isPage{"index strategy", "iul", "strategies/1", "[data-strategy=SP500_PAR]", "liability_assumptions_iul.yaml"}, "participation_by_policy_year",
		[2]string{"participation_by_policy_year: [0.55, 0.50]\n", "participation_by_policy_year: [0.55, 0.5, 0.45]\n"}, "name: SP500_PAR ", ""},
	{"IUL spread strategy", isPage{"index strategy", "iul", "strategies/2", "[data-strategy=SP500_SPREAD]", "liability_assumptions_iul.yaml"}, "spread_by_policy_year",
		[2]string{"spread_by_policy_year: [0.03]\n", "spread_by_policy_year: [0.03, 0.035, 0.04]\n"}, "name: SP500_SPREAD ", ""},
	{"IUL trigger strategy", isPage{"index strategy", "iul", "strategies/3", "[data-strategy=SP500_TRIGGER]", "liability_assumptions_iul.yaml"}, "trigger_rate_by_policy_year",
		[2]string{"trigger_rate_by_policy_year: [0.065, 0.06]\n", "trigger_rate_by_policy_year: [0.065, 0.06, 0.055]\n"}, "name: SP500_TRIGGER ", ""},
	{"IUL fixed strategy", isPage{"fixed strategy", "iul", "fixed", "[data-fixed-account] [data-strategy]", "liability_assumptions_iul.yaml"}, "declared_rate_by_policy_year",
		[2]string{"declared_rate_by_policy_year: [0.040, 0.0375, 0.035]\n", "declared_rate_by_policy_year: [0.04, 0.0375, 0.035]\n"}, "name: FIXED ", ""},
	{"lifetime income rider", isPage{"income rider", "fiag", "riders/0", ".kincome", "fia_glwb.yaml"}, "utilization_by_policy_year",
		[2]string{"      utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}, {age: 70, value: 0.80}, {age: 75, value: 0.95}]\n",
			"      utilization_by_policy_year: [0.1, 0.2, 0.3]\n"}, "glwb:\n", ""},
	{"FIA credit multiplier", isPage{"index strategy", "fia", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_fia.yaml"}, "credit_multiplier_by_policy_year",
		[2]string{"      participation: 1.0\n      option_budget_pct_by_policy_year: [0.035]\n", "      participation: 1.0\n      credit_multiplier_by_policy_year: [1, 1.1, 1.2]\n      option_budget_pct_by_policy_year: [0.035]\n"}, "name: SP500_CAP ", ""},
	{"FIA option budget", isPage{"index strategy", "fia", "strategies/7", "[data-strategy=SPEC_3Y]", "liability_assumptions_fia.yaml"}, "option_budget_pct_by_policy_year",
		[2]string{"      credit_by_policy_year: [0.12, 0.10]\n      option_budget_pct_by_policy_year: [0.050]\n", "      credit_by_policy_year: [0.12, 0.10]\n      option_budget_pct_by_policy_year: [0.05, 0.04, 0.03]\n"}, "name: SPEC_3Y ", ""},
	// The IUL fixture has no specified or monthly sum strategy: two added
	// before FIXED (strategies 6 and 7).
	{"IUL specified strategy", isPage{"index strategy", "iul", "strategies/6", "[data-strategy=SPEC_3Y]", "liability_assumptions_iul.yaml"}, "credit_by_policy_year",
		[2]string{"    - name: FIXED ", "    - name: SPEC_3Y\n      method: specified\n      term_months: 36\n      credit_by_policy_year: [0.12, 0.1, 0.08]\n      option_budget_pct_by_policy_year: [0.05]\n    - name: SP500_SUM\n      method: monthly_sum\n      term_months: 12\n      index: SP500\n      monthly_cap_by_policy_year: [0.025, 0.02, 0.015]\n      option_budget_pct_by_policy_year: [0.03]\n    - name: FIXED "}, "name: SPEC_3Y\n", ""},
	{"IUL monthly sum strategy", isPage{"index strategy", "iul", "strategies/7", "[data-strategy=SP500_SUM]", "liability_assumptions_iul.yaml"}, "monthly_cap_by_policy_year",
		[2]string{"    - name: FIXED ", "    - name: SPEC_3Y\n      method: specified\n      term_months: 36\n      credit_by_policy_year: [0.12, 0.1, 0.08]\n      option_budget_pct_by_policy_year: [0.05]\n    - name: SP500_SUM\n      method: monthly_sum\n      term_months: 12\n      index: SP500\n      monthly_cap_by_policy_year: [0.025, 0.02, 0.015]\n      option_budget_pct_by_policy_year: [0.03]\n    - name: FIXED "}, "name: SP500_SUM\n", ""},
	{"IUL option budget", isPage{"index strategy", "iul", "strategies/6", "[data-strategy=SPEC_3Y]", "liability_assumptions_iul.yaml"}, "option_budget_pct_by_policy_year",
		[2]string{"    - name: FIXED ", "    - name: SPEC_3Y\n      method: specified\n      term_months: 36\n      credit_by_policy_year: [0.12, 0.1, 0.08]\n      option_budget_pct_by_policy_year: [0.05, 0.04, 0.03]\n    - name: SP500_SUM\n      method: monthly_sum\n      term_months: 12\n      index: SP500\n      monthly_cap_by_policy_year: [0.025, 0.02, 0.015]\n      option_budget_pct_by_policy_year: [0.03]\n    - name: FIXED "}, "name: SPEC_3Y\n", ""},
	{"IUL credit multiplier", isPage{"index strategy", "iul", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_iul.yaml"}, "credit_multiplier_by_policy_year",
		[2]string{"      cap_by_policy_year: [0.095, 0.09]\n", "      cap_by_policy_year: [0.095, 0.09]\n      credit_multiplier_by_policy_year: [1, 1.1, 1.2]\n"}, "name: SP500_CAP ", ""},
	{"FDA lifetime income rider", isPage{"income rider", "fdag", "riders/0", ".kincome", "fda_glwb.yaml"}, "utilization_by_policy_year",
		[2]string{}, "glwb:\n", ""},
	// A secondary guarantee's lists by policy year (a shadow account's: the
	// other kinds have none), its row opened on Features › Secondary
	// guarantees (route sg:<name>).
	{"UL guarantee credited rate", isPage{"guarantee", "ulsg", "sg:nlg", "[data-sg-block='universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_ulsg.yaml"}, "credited_rate_by_policy_year",
		[2]string{"      credited_rate_by_policy_year:\n        - {plan: SGRS, value: {tenor: 5y, scalar: 1.0, spread: 0.01}}\n        - {value: [0.05]}\n", "      credited_rate_by_policy_year: [0.05, 0.045, 0.04]\n"},
		"name: nlg\n", ""},
	{"UL guarantee premium load", isPage{"guarantee", "ulsg", "sg:nlg", "[data-sg-block='universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_ulsg.yaml"}, "premium_load_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_by_policy_year: [0.1, 0.05, 0.03]\n      per_1000"},
		"name: nlg\n", ""},
	{"UL guarantee load up to target", isPage{"guarantee", "ulsg", "sg:nlg", "[data-sg-block='universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_ulsg.yaml"}, "premium_load_up_to_target_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_up_to_target_by_policy_year: [0.1, 0.05, 0.03]\n      premium_load_excess_by_policy_year: [0.04, 0.03, 0.02]\n      per_1000"},
		"name: nlg\n", ""},
	{"UL guarantee load in excess", isPage{"guarantee", "ulsg", "sg:nlg", "[data-sg-block='universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_ulsg.yaml"}, "premium_load_excess_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_up_to_target_by_policy_year: [0.1, 0.05, 0.03]\n      premium_load_excess_by_policy_year: [0.04, 0.03, 0.02]\n      per_1000"},
		"name: nlg\n", ""},
	{"UL guarantee charge per 1,000", isPage{"guarantee", "ulsg", "sg:nlg", "[data-sg-block='universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_ulsg.yaml"}, "per_1000_face_monthly_by_policy_year",
		[2]string{"      per_1000_face_monthly_by_policy_year: [0.05, 0.05, 0.05, 0.05, 0.05, 0.02]\n      policy_fee", "      per_1000_face_monthly_by_policy_year: [0.05, 0.04, 0.02]\n      policy_fee"},
		"name: nlg\n", ""},
	{"IUL guarantee credited rate", isPage{"guarantee", "iul", "sg:nlg", "[data-sg-block='indexed_universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_iul.yaml"}, "credited_rate_by_policy_year",
		[2]string{"      credited_rate_by_policy_year: [0.045]\n", "      credited_rate_by_policy_year: [0.045, 0.04, 0.035]\n"},
		"name: nlg\n", ""},
	{"IUL guarantee premium load", isPage{"guarantee", "iul", "sg:nlg", "[data-sg-block='indexed_universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_iul.yaml"}, "premium_load_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_by_policy_year: [0.1, 0.05, 0.03]\n      per_1000"},
		"name: nlg\n", ""},
	{"IUL guarantee load up to target", isPage{"guarantee", "iul", "sg:nlg", "[data-sg-block='indexed_universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_iul.yaml"}, "premium_load_up_to_target_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_up_to_target_by_policy_year: [0.1, 0.05, 0.03]\n      premium_load_excess_by_policy_year: [0.04, 0.03, 0.02]\n      per_1000"},
		"name: nlg\n", ""},
	{"IUL guarantee load in excess", isPage{"guarantee", "iul", "sg:nlg", "[data-sg-block='indexed_universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_iul.yaml"}, "premium_load_excess_by_policy_year",
		[2]string{"      premium_load_by_policy_year: [0.10, 0.05]\n      per_1000", "      premium_load_up_to_target_by_policy_year: [0.1, 0.05, 0.03]\n      premium_load_excess_by_policy_year: [0.04, 0.03, 0.02]\n      per_1000"},
		"name: nlg\n", ""},
	{"IUL guarantee charge per 1,000", isPage{"guarantee", "iul", "sg:nlg", "[data-sg-block='indexed_universal_life.secondary_guarantees_block'] .item[data-item='nlg']", "liability_assumptions_iul.yaml"}, "per_1000_face_monthly_by_policy_year",
		[2]string{"      per_1000_face_monthly_by_policy_year: [0.05, 0.05, 0.05, 0.05, 0.05, 0.02]\n      policy_fee", "      per_1000_face_monthly_by_policy_year: [0.05, 0.04, 0.02]\n      policy_fee"},
		"name: nlg\n", ""},
	{"coinsurance treaty", isPage{"treaty", "preneed_re", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"}, "allowance_pct_of_premium_by_policy_year",
		[2]string{"    allowance_pct_of_premium_by_policy_year: [0.60, 0.10]\n", "    allowance_pct_of_premium_by_policy_year: [0.6, 0.1, 0.05]\n"}, "", "a sensitivity has no treaties"},
}

// newByYearEnv is a fresh model with the cases' lines and a sensitivity
// over them (is_sens, each line's own file extending its base, nothing
// set).
func newByYearEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvSetUpFor(t, walkProjection, nil, nil, 10*time.Minute)
	os.MkdirAll(filepath.Join(e.td, "sens"), 0o755)
	var lines strings.Builder
	for _, line := range []string{"endowment", "fia", "iul", "fiag", "ulsg", "fdag"} {
		rel := "sens/is_" + line + ".yaml"
		if err := os.WriteFile(filepath.Join(e.td, rel), []byte("format_version: 2\nextends: ../"+byYearLines[line]+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&lines, "      %s: %s\n", line, rel)
	}
	sens := e.readFile("sensitivities.yaml")
	if err := os.WriteFile(filepath.Join(e.td, "sensitivities.yaml"), []byte(sens+"  - name: "+itemSrcSens+"\n    lines:\n"+lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

// byYearPage is one of a case's three pages: the product, the
// sensitivity over the base's item, the sensitivity's own item.
type byYearPage struct {
	name string
	sens bool
	own  bool
}

var byYearPages = []byYearPage{{"product", false, false}, {"sensitivity, from its base", true, false}, {"sensitivity, its own", true, true}}

// byYearForm is how the item gives its list: in its own file (inline) or
// as a CSV table file ({from_table}).
type byYearForm struct {
	csv  string // the base's table file, "" inline
	sens string // the sensitivity's file
}

// tripOut is one trip's result: fail, what did not hold; normalized, on
// the product, the hand-written file's text and its put-back text when
// they differ but hold the same values (to be judged by the caller).
type tripOut struct {
	fail               string
	file, was, putBack string
}

// byYearMutate, when set (BYYEAR_MUTATE=skip-middle), leaves the middle
// row as typed when putting the values back: every trip must then fail
// (the proof the restore check bites).
var byYearMutate = os.Getenv("BYYEAR_MUTATE") == "skip-middle"

// keyNames is what the file text (a YAML file, the dir it is in) gives
// the case's key, at its item: the table file it names (its path from
// the model folder) or its list's numbers; neither when the key is not
// there.
func (c byYearCase) keyNames(text, dir string) (csv string, list []float64, ok bool) {
	i := 0
	if a := strings.TrimRight(c.anchor, " \n"); a != "" {
		i = -1
		for at := 0; ; {
			k := strings.Index(text[at:], a)
			if k < 0 {
				break
			}
			end := at + k + len(a)
			if end == len(text) || !regexp.MustCompile(`[A-Za-z0-9_]`).MatchString(text[end:end+1]) {
				i = at + k
				break
			}
			at = end
		}
		if i < 0 {
			return "", nil, false
		}
	}
	m := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(c.row) + `: (\{from_table: ([^}\s]+)\}|\[([^\]]*)\])`).FindStringSubmatchIndex(text[i:])
	if m == nil {
		return "", nil, false
	}
	if m[4] >= 0 {
		return filepath.Join(dir, text[i+m[4]:i+m[5]]), nil, true
	}
	for _, x := range strings.Split(text[i+m[6]:i+m[7]], ",") {
		var f float64
		fmt.Sscan(strings.TrimSpace(x), &f)
		list = append(list, f)
	}
	return "", list, true
}

// csvNums are a CSV table's values (its second column), the program's
// header lines and the column names aside.
func csvNums(text string) []float64 {
	var out []float64
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		cells := strings.Split(strings.TrimSpace(l), ",")
		var y, v float64
		if strings.HasPrefix(l, "#") || len(cells) < 2 {
			continue
		}
		if _, err := fmt.Sscan(cells[0], &y); err != nil {
			continue
		}
		fmt.Sscan(cells[1], &v)
		out = append(out, v)
	}
	return out
}

// nums are grid cells as numbers.
func nums(cells []string) []float64 {
	out := make([]float64, len(cells))
	for i, c := range cells {
		fmt.Sscan(c, &out[i])
	}
	return out
}

// sameNums reports whether two lists of numbers are equal (to 1e-12).
func sameNums(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if d := a[i] - b[i]; d > 1e-12 || d < -1e-12 {
			return false
		}
	}
	return true
}

// filesIn are the files under dir, by their paths from the model folder.
func (e *env) filesIn(dir string) []string {
	e.t.Helper()
	var out []string
	filepath.WalkDir(filepath.Join(e.td, dir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(e.td, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// named is the case's key as the page's file gives it: the YAML file
// (the base's on the product; the sensitivity's, else its base's), the
// table file it names, and the key's numbers (the table's or the list's).
func (e *env) named(c byYearCase, pg byYearPage, form byYearForm) (yaml, csv string, vals []float64, ok bool) {
	e.t.Helper()
	files := []string{c.p.file}
	if pg.sens {
		files = []string{form.sens, c.p.file}
	}
	for _, f := range files {
		csv, list, ok := c.keyNames(e.readFile(f), filepath.Dir(f))
		if !ok {
			continue
		}
		if csv != "" {
			return f, csv, csvNums(e.readFile(csv)), true
		}
		return f, "", list, true
	}
	return "", "", nil, false
}

// byYearTrip opens the case's table from its item's page (on the page
// pg), checks it shows the numbers of the file it reads, types over the
// first, a middle and the last row, saves, checks the edit landed in the
// file the item names, reopens and reads it back; then types the first
// values back and saves, and checks every file: the YAML and the table
// it names, and that nothing else appeared in the sensitivity's folder.
// Every trip ends by checking the snapshots keep (the base's file, and
// its CSV, on a sensitivity: bytes and modification time). A CSV table on
// the sensitivity over the base is the base's until Change it in this
// sensitivity copies it into the sensitivity's tables/ folder; on the
// sensitivity's own, the edit goes to its own copy in place.
func (e *env) byYearTrip(c byYearCase, pg byYearPage, form byYearForm, keep map[string]fileState) tripOut {
	e.t.Helper()
	out := e.byYearRun(c, pg, form)
	for name, st := range keep {
		now := e.stateOf(name)
		if !pg.sens {
			// The product's own file, saved with the page: its bytes kept
			// (the save writes the same bytes again).
			now.mod = st.mod
		}
		if now != st && out.fail == "" {
			out.fail = "the save wrote " + name
			if now.b != st.b {
				out.fail += ": " + strings.Join(lineDiff([]byte(st.b), []byte(now.b)), "\n")
			} else {
				out.fail += " (the same bytes, written again)"
			}
		}
	}
	return out
}

// openByYear opens the case's table on page pg (read afresh) and gives
// its key and cells.
func (e *env) openByYear(c byYearCase, pg byYearPage) (string, []string) {
	e.t.Helper()
	link := c.p.scope + ` [data-row="` + c.row + `"] a[data-table-open]`
	sg, guarantee := strings.CutPrefix(c.p.route, "sg:")
	if guarantee {
		// (Its loads and charges sit together under Charge: the link by
		// the table it opens.)
		link = c.p.scope + ` a[data-table-open][href$="].` + c.row + `"]`
		route := "/product/" + c.p.line + "/features/secondary_guarantees"
		if pg.sens {
			route = sensRoute(itemSrcSens, c.p.line, "features/secondary_guarantees")
		}
		e.open(route)
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(c.p.scope) + `)`)
		e.js(`(() => { const r = document.querySelector(`+jsString(c.p.scope)+`); if (!r.querySelector(".ibody")) r.querySelector(".ihead").click(); return true; })()`, nil)
		e.wait(`!!document.querySelector(` + jsString(c.p.scope+" .ibody [data-guarantee='"+sg+"']") + `)`)
	} else {
		e.isOpen(c.p, pg.sens)
	}
	e.wait(`!!document.querySelector(` + jsString(link) + `)`)
	e.clickSel(link)
	e.wait(`!!document.querySelector(".ktablepage [data-group=Values] tr[data-table-row] input.cell[data-col]")`)
	var key string
	e.js(`document.querySelector(".ktablepage").dataset.tablePageOf`, &key)
	return key, e.gridCells()
}

func (e *env) tableReadOnly() bool {
	e.t.Helper()
	var ro bool
	e.js(`(() => { const p = document.querySelector(".ktablepage"); return "sensBase" in p.dataset || p.querySelector("[data-group=Values]").inert; })()`, &ro)
	return ro
}

func (e *env) byYearRun(c byYearCase, pg byYearPage, form byYearForm) tripOut {
	e.t.Helper()
	copied := form.csv != "" && pg.sens && !pg.own
	yamlFile := c.p.file
	if pg.sens {
		yamlFile = form.sens
	}
	yaml0 := e.readFile(yamlFile)
	_, csv0, vals0, ok := e.named(c, pg, form)
	if !ok {
		return tripOut{fail: "no file gives " + c.row}
	}
	if (form.csv != "") != (csv0 != "") {
		return tripOut{fail: fmt.Sprintf("the item reads %q, not its %s form", csv0, map[bool]string{true: "table file", false: "inline"}[form.csv != ""])}
	}
	if pg.own && form.csv != "" && !strings.HasPrefix(csv0, filepath.Join("sens", "tables")+string(filepath.Separator)) {
		return tripOut{fail: "the sensitivity's own table is not in its tables folder: " + csv0}
	}
	csvText0 := ""
	if csv0 != "" {
		csvText0 = e.readFile(csv0)
	}
	sensFiles0 := e.filesIn("sens")

	key, was := e.openByYear(c, pg)
	if len(was) < 3 {
		var dbg string
		e.js(`location.hash + " " + (document.getElementById("main").innerText || "").slice(0, 700)`, &dbg)
		return tripOut{fail: fmt.Sprintf("opens with %d rows: %v; %s", len(was), was, dbg)}
	}
	// The grid opens with the numbers of the file it reads.
	if !sameNums(nums(was), vals0) {
		return tripOut{fail: fmt.Sprintf("opens with %v; %s gives %v", was, map[bool]string{true: csv0, false: yamlFile}[csv0 != ""], vals0)}
	}
	if copied {
		// The base's CSV: read only until Change it in this sensitivity.
		if !e.tableReadOnly() || !e.has(".ktablepage [data-sens-copy]") {
			return tripOut{fail: key + ": the base's table file opens editable, or with no Change it in this sensitivity"}
		}
		e.clickSel(".ktablepage [data-sens-copy]")
		e.wait(`!document.querySelector(".ktablepage [data-sens-copy]") && !!document.querySelector(".ktablepage [data-group=Values] tr[data-table-row] input.cell[data-col]")`)
	}
	if e.tableReadOnly() {
		return tripOut{fail: fmt.Sprintf("%s opens read only, as the base's", key)}
	}
	rows := []int{0, len(was) / 2, len(was) - 1}
	want := append([]string(nil), was...)
	for _, r := range rows {
		want[r] = bump(was[r])
		e.retype(gridCell(key, r), want[r])
	}
	if got := e.gridCells(); strings.Join(got, ",") != strings.Join(want, ",") {
		return tripOut{fail: fmt.Sprintf("typed %v, the table reads %v", want, got)}
	}
	save := func() string {
		// The treaty keeps its existing file reference. Only the CSV and
		// the enclosing preneed_re product go through their write APIs.
		if c.p.name == "treaty" && csv0 != "" {
			return e.saveWithTable(filepath.Join(e.td, "liability_assumptions.yaml"), filepath.Join(e.td, csv0))
		}
		return e.saveDocument(filepath.Join(e.td, yamlFile))
	}
	if msg := save(); msg != "" {
		return tripOut{fail: "not saved: " + msg}
	}
	// The edit is in the file the item names now: the same table file
	// (or its list), or on the sensitivity over the base's CSV, its copy
	// in the sensitivity's tables folder.
	yaml1, csv1, vals1, _ := e.named(c, pg, form)
	switch {
	case copied && (csv1 == csv0 || !strings.HasPrefix(csv1, filepath.Join("sens", "tables")+string(filepath.Separator))):
		return tripOut{fail: "Change it in this sensitivity: the item names " + csv1 + ", not a copy in the sensitivity's tables folder"}
	case !copied && csv1 != csv0:
		return tripOut{fail: fmt.Sprintf("the save repointed the item from %q to %q", csv0, csv1)}
	case pg.sens && yaml1 != form.sens:
		return tripOut{fail: "the sensitivity's file does not give " + c.row + " after the save"}
	}
	if !sameNums(vals1, nums(want)) {
		return tripOut{fail: fmt.Sprintf("saved %v; %s gives %v", want, map[bool]string{true: csv1, false: yaml1}[csv1 != ""], vals1)}
	}
	if why := e.checkStrategyList(c, yaml1, csv1, nums(want)); why != "" {
		return tripOut{fail: why}
	}
	yamlAfterEdit := e.readFile(yamlFile)
	if _, got := e.openByYear(c, pg); strings.Join(got, ",") != strings.Join(want, ",") {
		return tripOut{fail: fmt.Sprintf("saved %v, reopened as %v", want, got)}
	}
	for _, r := range rows {
		if byYearMutate && r == rows[1] {
			continue
		}
		e.retype(gridCell(key, r), was[r])
	}
	if msg := save(); msg != "" {
		return tripOut{fail: "put back: not saved: " + msg}
	}
	// Put back: the item names the same file, which holds the first
	// numbers; nothing new in the sensitivity's folder but its copy.
	yaml2, csv2, vals2, ok := e.named(c, pg, form)
	if !ok || csv2 != csv1 {
		return tripOut{fail: fmt.Sprintf("put back, the item names %q (after the edit %q)", csv2, csv1)}
	}
	if why := e.checkStrategyList(c, yaml2, csv2, vals0); why != "" {
		return tripOut{fail: "put back: " + why}
	}
	if !sameNums(vals2, vals0) {
		return tripOut{fail: fmt.Sprintf("put back, %s gives %v, not %v", map[bool]string{true: csv2, false: yamlFile}[csv2 != ""], vals2, vals0)}
	}
	for _, f := range e.filesIn("sens") {
		if !slices.Contains(sensFiles0, f) && !(copied && f == csv1) {
			return tripOut{fail: "a new file in the sensitivity's folder: " + f}
		}
	}
	// The YAML: its bytes (on the sensitivity over the base's CSV, as the
	// edit left it: naming the copy). On the product, a hand-written file
	// may come back in the app's form (the caller judges).
	yamlWant := yaml0
	if copied {
		yamlWant = yamlAfterEdit
	}
	if got := e.readFile(yamlFile); got != yamlWant {
		if pg.sens {
			return tripOut{fail: fmt.Sprintf("put back, %s is not its bytes: %s", yamlFile, strings.Join(lineDiff([]byte(yamlWant), []byte(got)), "\n"))}
		}
		return tripOut{file: yamlFile, was: yamlWant, putBack: got}
	}
	// The table file: its bytes (a copy just made, its values: above).
	if csv2 != "" && !copied {
		if got := e.readFile(csv2); got != csvText0 {
			if pg.sens {
				return tripOut{fail: fmt.Sprintf("put back, %s is not its bytes: %s", csv2, strings.Join(lineDiff([]byte(csvText0), []byte(got)), "\n"))}
			}
			return tripOut{file: csv2, was: csvText0, putBack: got}
		}
	}
	if copied {
		if base := csvNums(e.readFile(form.csv)); !sameNums(vals2, base) {
			return tripOut{fail: fmt.Sprintf("put back, the copy holds %v, the base's table %v", vals2, base)}
		}
	}
	return tripOut{}
}

// sameYAMLTree reports whether two YAML texts parse to the same tree
// (numbers as numbers: 1.0 and 1 alike); comments and layout aside.
func sameYAMLTree(t *testing.T, a, b string) bool {
	t.Helper()
	tree := func(s string) any {
		var v any
		if err := yaml.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		j, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var w any
		if err := json.Unmarshal(j, &w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	return reflect.DeepEqual(tree(a), tree(b))
}

// fileForm puts the case's list in the base as a CSV table file, its
// values as they are: name.csv beside the base, {from_table: name.csv}.
func (e *env) fileForm(c byYearCase, name string) {
	e.t.Helper()
	text := e.readFile(c.p.file)
	i := strings.Index(text, c.anchor)
	if i < 0 {
		e.t.Fatalf("no %q in %s", c.anchor, c.p.file)
	}
	j := strings.Index(text[i:], c.row+": [")
	if j < 0 {
		e.t.Fatalf("no %s list after %q", c.row, c.anchor)
	}
	j += i + len(c.row) + 2
	k := j + strings.Index(text[j:], "]") + 1
	var csv strings.Builder
	csv.WriteString("policy_year,rate\n")
	for n, v := range strings.Split(strings.Trim(text[j:k], "[]"), ",") {
		fmt.Fprintf(&csv, "%d,%s\n", n+1, strings.TrimSpace(v))
	}
	if err := os.WriteFile(filepath.Join(e.td, name), []byte(csv.String()), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.td, c.p.file), []byte(text[:j]+"{from_table: "+name+"}"+text[k:]), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// makeOwn makes the case's list the sensitivity's own through the page:
// opened on the sensitivity (a CSV the base's: Change it in this
// sensitivity, its copy in the sensitivity's tables folder), every row
// typed over, saved. The sensitivity's file then gives the list (or
// names its own copy) as the app writes it.
func (e *env) makeOwn(c byYearCase, form byYearForm) string {
	e.t.Helper()
	pg := byYearPage{"sensitivity, its own", true, true}
	key, was := e.openByYear(c, pg)
	if e.has(".ktablepage [data-sens-copy]") {
		e.clickSel(".ktablepage [data-sens-copy]")
		e.wait(`!document.querySelector(".ktablepage [data-sens-copy]") && !!document.querySelector(".ktablepage [data-group=Values] tr[data-table-row] input.cell[data-col]")`)
	}
	for r, v := range was {
		e.retype(gridCell(key, r), bump(v))
	}
	if msg := e.saveDocument(filepath.Join(e.td, form.sens)); msg != "" {
		return "making it the sensitivity's own: not saved: " + msg
	}
	if _, csv, _, _ := e.named(c, pg, form); form.csv != "" && !strings.HasPrefix(csv, filepath.Join("sens", "tables")+string(filepath.Separator)) {
		return "making it the sensitivity's own: the item names " + csv
	}
	return ""
}

// byYearFileCases are the kinds whose list a CSV table file gives too,
// one of each kind of named list (each of a secondary guarantee's lists
// on UL and IUL; two kinds of strategy list on each product): their
// file form.
var byYearFileCases = []string{"expense item", "commission item", "FIA cap strategy", "FIA participation strategy", "FIA credit multiplier",
	"IUL participation strategy", "IUL credit multiplier", "IUL cap strategy", "IUL spread strategy",
	"lifetime income rider", "FDA lifetime income rider", "coinsurance treaty",
	"UL guarantee credited rate", "UL guarantee premium load", "UL guarantee load up to target", "UL guarantee load in excess", "UL guarantee charge per 1,000",
	"IUL guarantee credited rate", "IUL guarantee premium load", "IUL guarantee load up to target", "IUL guarantee load in excess", "IUL guarantee charge per 1,000"}

func TestItemByYearTables(t *testing.T) {
	type run struct {
		c    byYearCase
		file bool
	}
	var runs []run
	for _, c := range byYearCases {
		runs = append(runs, run{c, false})
		if slices.Contains(byYearFileCases, c.name) {
			runs = append(runs, run{c, true})
		}
	}
	for _, r := range runs {
		c := r.c
		name := c.name
		if r.file {
			name += " (CSV table)"
		}
		t.Run(strings.ReplaceAll(name, " ", "_"), func(t *testing.T) {
			e := newByYearEnv(t)
			if c.seed[0] != "" {
				e.seed(c.p.file, c.seed[0], c.seed[1])
			}
			form := byYearForm{sens: "sens/is_" + c.p.line + ".yaml"}
			if r.file {
				form.csv = "by_year_" + regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(c.name), "_") + ".csv"
				e.fileForm(c, form.csv)
			}
			for _, pg := range byYearPages {
				if pg.sens && c.noSens != "" {
					t.Logf("GRID %s | %s | n/a: %s", name, pg.name, c.noSens)
					continue
				}
				if pg.own {
					if why := e.makeOwn(c, form); why != "" {
						t.Errorf("GRID %s | %s | FAIL: %s", name, pg.name, why)
						continue
					}
				}
				// The base's file (and its CSV), as the trip starts: kept,
				// bytes and modification time, through every attempt. (On
				// the product a CSV table's edit is the CSV's: the
				// product's file, which names it, keeps its bytes.)
				keep := map[string]fileState{}
				if pg.sens || r.file {
					keep[c.p.file] = e.stateOf(c.p.file)
				}
				if pg.sens && r.file {
					keep[form.csv] = e.stateOf(form.csv)
				}
				out := e.byYearTrip(c, pg, form, keep)
				if out.fail == "" && out.putBack != "" {
					// On the product only, put back, a hand-written file
					// may come back in the app's form (fieldTrip's rule): a
					// list written by hand (comments, 0.030), a CSV with no
					// header lines. Taken for formatting only when it holds
					// the same values (the same YAML tree, the same table);
					// then once more, from the app's form, its bytes must
					// come back exactly.
					diff := strings.Join(lineDiff([]byte(out.was), []byte(out.putBack)), "\n")
					same := strings.HasSuffix(out.file, ".csv") && sameNums(csvNums(out.was), csvNums(out.putBack)) && csvValues(out.was) == csvValues(out.putBack) ||
						strings.HasSuffix(out.file, ".yaml") && sameYAMLTree(t, out.was, out.putBack)
					if !same {
						out.fail = fmt.Sprintf("put back, %s holds other values: %s", out.file, diff)
					} else {
						t.Logf("NORMALIZED %s | %s | %s: the same values, in the app's form: %s", name, pg.name, out.file, diff)
						if out = e.byYearTrip(c, pg, form, keep); out.fail == "" && out.putBack != "" {
							out.fail = fmt.Sprintf("put back from the app's form, %s is not its bytes: %s", out.file, strings.Join(lineDiff([]byte(out.was), []byte(out.putBack)), "\n"))
						}
					}
				}
				if out.fail != "" {
					t.Errorf("GRID %s | %s | FAIL: %s", name, pg.name, out.fail)
				} else {
					t.Logf("GRID %s | %s | pass", name, pg.name)
				}
			}
			e.noErrors(name)
		})
	}
}

// csvValues is a CSV table's rows as values (each cell as a number where
// it is one): the same table whatever its number forms. The program's
// header lines (# name:, # units: …, a table's tags and reading notes)
// are not its values.
func csvValues(text string) string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if strings.HasPrefix(l, "#") {
			continue
		}
		cells := strings.Split(strings.TrimSpace(l), ",")
		for i, c := range cells {
			var x float64
			if _, err := fmt.Sscan(c, &x); err == nil {
				cells[i] = fmt.Sprint(x)
			}
		}
		out = append(out, strings.Join(cells, ","))
	}
	return strings.Join(out, ";")
}

// bump is a value typed over v: v with a 1 after its last decimal (0.08
// to 0.081, 60 to 601), a zero 0.001 (0 or 0.0: never 01).
func bump(v string) string {
	if strings.Trim(v, "0.") == "" {
		return "0.001"
	}
	return v + "1"
}

// Resolve the policy from the file that owns the edit. A table may reopen
// in the editor even though the projection rejects its declared units.
func (e *env) checkStrategyList(c byYearCase, file, csv string, want []float64) string {
	if c.row != "participation_by_policy_year" && c.row != "credit_multiplier_by_policy_year" {
		return ""
	}
	// The fixture's table has no header lines, and gets none (ACT-423).
	if csv != "" && strings.Contains(e.readFile(csv), "# units:") {
		return csv + " was given a units line"
	}
	b, err := loadBasis(filepath.Join(e.td, file))
	if err != nil {
		return err.Error()
	}
	f := b.FixedIndexedAnnuity
	if c.p.line == "iul" {
		f = b.IndexedUniversalLife.Indexed
	}
	p, err := f.For(assumptions.Policy{Sex: assumptions.Female, IssueAge: 50})
	if err != nil {
		return err.Error()
	}
	product, caps, parCap := projection.ProductFIA, []float64{0.08, 0.07, 0.06}, 0.15
	if c.p.line == "iul" {
		product, caps, parCap = projection.ProductIUL, []float64{0.095, 0.09, 0.09}, 0.16
	}
	name, resolved := "SP500_PAR", p.Strategies[1].Participation
	if c.row == "credit_multiplier_by_policy_year" {
		name, resolved = "SP500_CAP", p.Strategies[0].CreditMultiplier
	}
	if !sameNums(resolved, want) {
		return fmt.Sprintf("resolved %s %v, want %v", name, resolved, want)
	}

	// Use the shipped multi-strategy contract with both accounts. Start
	// each year on its anniversary so that each edited cell sees the same
	// positive first-year index return. Scenario 3 leaves participation
	// uncapped. Scenario 1 also exercises the cap. The multiplier applies
	// after the cap. Neither contract has a current-rate override.
	points, err := projection.ReadInforce(strings.NewReader(e.readFile("modelpoints_"+c.p.line+".csv")), projection.StandardLayout(), product)
	if err != nil {
		return err.Error()
	}
	idx := slices.IndexFunc(points, func(mp projection.ModelPoint) bool {
		return slices.Contains(mp.FIA.Strategies, "SP500_CAP") && slices.Contains(mp.FIA.Strategies, "SP500_PAR")
	})
	if idx < 0 {
		return "missing multi-strategy model point"
	}
	mp := points[idx]
	// The FIA basis uses calendar-year mortality improvement. Value on
	// the anniversary with the first premium already in the account.
	valuation := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	engine, err := projection.NewEngine(b, projection.Config{Product: product, HorizonMonths: 12, ValuationDate: valuation})
	if err != nil {
		return err.Error()
	}
	for _, scenario := range []int{3, 1} {
		if err := engine.SetScenario(scenario); err != nil {
			return err.Error()
		}
		for i, v := range want {
			mp.IssueDate = valuation.AddDate(-i, 0, 0)
			result, err := engine.Project(mp)
			if err != nil {
				return err.Error()
			}
			flows := result.Flows.FIA.Strategies
			idx := slices.IndexFunc(flows, func(s projection.FIAStrategyFlows) bool { return s.Name == name })
			if idx < 0 {
				return "missing projected strategy " + name
			}
			r := flows[idx].TermReturn[11]
			expected := min(parCap, max(0, r*v))
			if name == "SP500_CAP" {
				expected = min(caps[i], max(0, r)) * v
			}
			if got := flows[idx].CreditedRate[11]; expected <= 0 || got != expected {
				return fmt.Sprintf("%s scenario %d year %d return %v credit %v, want %v", name, scenario, i+1, r, got, expected)
			}
		}
	}
	return ""
}
