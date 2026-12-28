//go:build e2e

package e2e

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The Reinsurance section shows what the engine decides (SPEC_R3): its
// ladders, its messages word for word, the line's NAR basis picker.

// engineMessages are the engine's messages on a line whose one treaty file
// is text, as a run checks the line (the file loaded beside the YRT table
// in td, joined, the treaty-set rules and the bands).
func engineMessages(t *testing.T, td, line, product, text string) []string {
	t.Helper()
	msgs, _ := engineVerdict(t, td, line, product, text)
	return msgs
}

// engineVerdict is engineMessages and the line's ladders, the engine's
// (Treaties.Ladders on the joined set).
func engineVerdict(t *testing.T, td, line, product, text string) ([]string, []reinsurance.TreatyLadder) {
	t.Helper()
	p := filepath.Join(td, "engine_check_"+line+".yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	ts, err := reinsurance.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := runner.JoinLineTreaties(line, product, []reinsurance.Link{{Treaties: ts}})
	if joined == nil {
		t.Fatalf("the files do not join: %v", err)
	}
	var out []string
	var walk func(error)
	walk = func(err error) {
		if err == nil {
			return
		}
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				walk(e)
			}
			return
		}
		out = append(out, err.Error())
	}
	walk(err)
	return out, joined.Ladders()
}

// jsNumber is a number as JavaScript's String writes it (in the range a
// ladder holds).
func jsNumber(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// drawnBand is a band of the page's ladder as the engine gave it.
type drawnBand struct{ Ladder, Amount, Lower, Upper, Total, Shares string }

// checkLadders compares the ladders the line's treaty pages draw (each
// the bands of the ladders it is in), band by band (edges, total share,
// each treaty with its share), with the engine's; and reports whether a
// band is drawn over-full with the engine's message in it.
func checkLadders(t *testing.T, e *env, name string, ladders []reinsurance.TreatyLadder) (overWithMessage bool) {
	t.Helper()
	var treaties []string
	e.js(`[...document.querySelectorAll("#reinsurance [data-list='treaties'] a.row")].map((r) => r.dataset.item)`, &treaties)
	seen := map[string]drawnBand{}
	for _, tr := range treaties {
		e.openTreaty(tr)
		e.wait(`!!document.querySelector("#ladder .kband") || /Not in a band/.test(document.getElementById("ladder").textContent)`)
		var drawn []drawnBand
		e.js(`[...document.querySelectorAll("#ladder .kband:not([data-filler])")].map((b) => ({ Ladder: b.dataset.ladder, Amount: b.dataset.amount, Lower: b.dataset.lower,
			Upper: b.dataset.upper, Total: b.dataset.total, Shares: b.dataset.shares }))`, &drawn)
		for _, d := range drawn {
			seen[d.Ladder+"|"+d.Lower] = d
		}
		var over bool
		e.js(`!!document.querySelector("#ladder .kband.over [data-band-error]")`, &over)
		overWithMessage = overWithMessage || over
	}
	amount := map[reinsurance.LadderAmount]string{reinsurance.AmountFace: "face", reinsurance.AmountNAR: "nar", reinsurance.AmountRetainedNAR: "retained"}
	var want, got []drawnBand
	for i, l := range ladders {
		for _, b := range l.Bands {
			upper := ""
			if !math.IsInf(b.Upper, 1) {
				upper = jsNumber(b.Upper)
			}
			var shares []string
			for _, tr := range b.Treaties {
				shares = append(shares, tr.Name+" "+jsNumber(tr.Share))
			}
			w := drawnBand{strconv.Itoa(i), amount[l.Amount], jsNumber(b.Lower), upper, jsNumber(b.Total), strings.Join(shares, ", ")}
			want = append(want, w)
			got = append(got, seen[w.Ladder+"|"+w.Lower])
		}
	}
	if !slices.Equal(got, want) || len(seen) != len(want) {
		t.Errorf("%s: the treaty pages' ladders\n%+v\nthe engine's\n%+v", name, seen, want)
	}
	return overWithMessage
}

// poolYAML is the Excess pool preset's treaties above 1,000,000 with
// Reinsurer A, B, … at shares, as it writes and names them.
func poolYAML(shares ...string) string {
	text := "treaties:\n"
	for i, s := range shares {
		r := string(rune('a' + i))
		text += "  - {name: pool_reinsurer_" + r + "_1, form: yrt, reinsurer: Reinsurer " + strings.ToUpper(r) +
			", excess_of_retention: 1000000, quota_share: " + s + ", rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"
	}
	return text
}

const yrtRates = "rates: {table: yrt_rates_made_up.csv, scalar: 1}"

// The audit's A3, A5b and A7 treaty sets on preneed_re: the treaty pages'
// ladders are the engine's (Treaties.Ladders), band by band: edges, total
// share, each treaty with its share; each engine message is on the
// section's page, word for word, and an over-full band's in its band on a
// treaty's page; the product's readiness says so, and the line is not run
// until it is fixed.
func TestReinsuranceEngineMessages(t *testing.T) {
	sets := []struct{ name, text string }{
		{"A3", "treaties:\n  - {name: coins, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [0.1]}\n" +
			"  - {name: pool_a, form: yrt, excess_of_retention: 2000000, quota_share: 0.6, " + yrtRates + "}\n" +
			"  - {name: pool_b, form: yrt, excess_of_retention: 2000000, quota_share: 0.4, " + yrtRates + "}\n"},
		{"A5b", "treaties:\n  - {name: pool_a, form: yrt, excess_of_retention: 1000000, quota_share: 0.5, " + yrtRates + "}\n" +
			"  - {name: pool_b, form: yrt, excess_of_retention: 1000000, quota_share: 0.3, " + yrtRates + "}\n" +
			"  - {name: pool_c, form: yrt, excess_of_retention: 1000000, quota_share: 0.25, " + yrtRates + "}\n"},
		{"A7", "treaties:\n  - {name: low, form: yrt, excess_of_retention: 5000000, quota_share: 0.6, " + yrtRates + "}\n" +
			"  - {name: high, form: yrt, excess_of_retention: 6000000, quota_share: 0.5, " + yrtRates + "}\n"},
	}
	e := newEnv(t)
	for _, set := range sets {
		want := engineMessages(t, e.td, "preneed_re", "preneed", set.text)
		if len(want) == 0 {
			t.Fatalf("%s: the engine accepts it", set.name)
		}
		os.WriteFile(filepath.Join(e.td, "reinsurance_preneed.yaml"), []byte(set.text), 0o644)
		e.open("/liabilities/products")
		e.open("/product/preneed_re/reinsurance")
		e.reinsOn()
		e.wait(`document.querySelectorAll("#reinsurance [data-engine-error]").length > 0`)
		var texts []string
		e.js(`[...document.querySelectorAll("#reinsurance [data-engine-error]")].map((m) => m.textContent)`, &texts)
		slices.Sort(texts)
		slices.Sort(want)
		if !slices.Equal(texts, want) {
			t.Errorf("%s: the page says\n%s\nthe engine\n%s", set.name, strings.Join(texts, "\n"), strings.Join(want, "\n"))
		}
		e.shotReins("reins_engine_" + set.name)
		_, ladders := engineVerdict(t, e.td, "preneed_re", "preneed", set.text)
		over := checkLadders(t, e, set.name, ladders)
		if strings.Contains(strings.Join(want, " "), "cede more than all of") && !over {
			t.Errorf("%s: no band drawn over-full with the engine's message", set.name)
		}
	}
	// The last set (A7): the product page lists nothing of it, and the
	// projection page does not run the line, with the engine's message as
	// the box's title (no chip, no list).
	e.open("/product/preneed_re/reinsurance")
	e.wait(`!!document.getElementById("readiness")`)
	e.reinsOn()
	var ready string
	e.js(`document.getElementById("main").textContent`, &ready)
	if strings.Contains(ready, "Fix the reinsurance treaties") || strings.Contains(ready, "Before this product can run") {
		t.Errorf("the product page still lists the treaties' problem")
	}
	e.open("/projection?s=liabilities")
	// Under Everything the row is read only, the reason its title (ST3b).
	e.wait(`document.querySelector("[data-scope-line='preneed_re']")?.title > ""`)
	var banner string
	e.js(`document.querySelector("[data-scope-line='preneed_re']").textContent + " | " + document.querySelector("[data-scope-line='preneed_re']").title`, &banner)
	if strings.Contains(banner, "Not run until finished") || !strings.Contains(banner, "from 6,000,000 up") {
		t.Errorf("the projection page's preneed_re row: %q", banner)
	}
	e.noErrors("engine messages")
}

// selectNAR picks the net amount at risk on the treaty's page and saves.
func (e *env) selectNAR(v string) {
	e.t.Helper()
	e.js(`(() => { const s = document.querySelector("#nar-basis select"); s.value = "`+v+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.save()
}

// narPicker is the treaty page's NAR basis: its options, its value and its
// tooltip.
func (e *env) narPicker() (opts []string, value, title string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("#nar-basis select")`)
	e.js(`[...document.querySelectorAll("#nar-basis select option:not([disabled])")].map((o) => o.textContent)`, &opts)
	e.js(`document.querySelector("#nar-basis select").value`, &value)
	e.js(`document.getElementById("nar-basis").title`, &title)
	return
}

// The NAR basis, one per line, on a YRT treaty's page: on UL "Death
// benefit less account value" (preselected) and "Death benefit", always
// written; on term "Death benefit" (written as no key), less cash value and
// less reserve, set on every YRT treaty of the file; beside coinsurance
// every YRT treaty is written with applies_to_retained, its page saying it
// works on what the company keeps.
func TestReinsuranceNARPicker(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.pickPreset("yrt_excess")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	e.typeIn(`dialog.presets input[aria-label='YRT rates table']`, "yrt_rates_made_up.csv")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	e.openTreaty("yrt_excess_1")
	opts, value, title := e.narPicker()
	if strings.Join(opts, "|") != "Death benefit less account value|Death benefit" || value != "death_benefit_less_account_value" ||
		title != "The amount the reinsurer is at risk for. On UL this is normally the death benefit less the account value." {
		t.Errorf("UL's picker: %v %q %q", opts, value, title)
	}
	if b := treatyBlock(e.readFile("reinsurance_ul.yaml"), "yrt_excess_1"); !strings.Contains(b, "nar_basis: death_benefit_less_account_value\n") {
		t.Errorf("UL's treaty:\n%s", b)
	}
	e.shotReins("reins_ul_picker")
	e.selectNAR("death_benefit")
	if b := treatyBlock(e.readFile("reinsurance_ul.yaml"), "yrt_excess_1"); !strings.Contains(b, "nar_basis: death_benefit\n") {
		t.Errorf("UL's treaty on the death benefit:\n%s", b)
	}

	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("pool")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	e.addReinsurer(3)
	for i, s := range []string{"0.5", "0.3", "0.2"} {
		n := string(rune('1' + i))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` name']`, "Reinsurer "+string(rune('A'+i)))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` share']`, s)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` rates table']`, "yrt_rates_made_up.csv")
	}
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	e.openTreaty("pool_reinsurer_a_1")
	opts, value, title = e.narPicker()
	if strings.Join(opts, "|") != "Death benefit|Death benefit less cash value|Death benefit less reserve" || value != "death_benefit" || !strings.HasPrefix(title, "The amount the reinsurer is at risk for.") {
		t.Errorf("term's picker: %v %q %q", opts, value, title)
	}
	if text := e.readFile("reinsurance_term.yaml"); strings.Contains(text, "nar_basis") {
		t.Errorf("nar_basis written on term:\n%s", text)
	}
	e.selectNAR("death_benefit_less_reserve")
	text := e.readFile("reinsurance_term.yaml")
	if n := strings.Count(text, "nar_basis: death_benefit_less_reserve\n"); n != 3 {
		t.Errorf("%d treaties on the death benefit less the reserve, want 3:\n%s", n, text)
	}
	var errs int
	e.js(`document.querySelectorAll("#reinsurance [data-engine-error]").length`, &errs)
	if errs != 0 {
		t.Errorf("%d engine messages on the death benefit less the reserve", errs)
	}
	e.wait(`!!document.querySelector("#nar-basis select")`)
	e.selectNAR("death_benefit")
	if text := e.readFile("reinsurance_term.yaml"); strings.Contains(text, "nar_basis") {
		t.Errorf("nar_basis left on term at the default:\n%s", text)
	}

	// Coinsurance beside the pool: every YRT treaty on what is kept.
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("coins_qs")
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.5")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("coinsurance not added: %s", msg)
	}
	e.wait(`document.querySelectorAll("#reinsurance [data-list='treaties'] a.row").length === 4`)
	text = e.readFile("reinsurance_term.yaml")
	for _, n := range []string{"pool_reinsurer_a_1", "pool_reinsurer_b_1", "pool_reinsurer_c_1"} {
		if b := treatyBlock(text, n); !strings.Contains(b, "applies_to_retained: true") {
			t.Errorf("%s beside coinsurance:\n%s", n, b)
		}
	}
	e.openTreaty("pool_reinsurer_a_1")
	var page struct {
		Note    string
		WorksOn bool
	}
	e.js(`({ Note: (document.getElementById("retained-note") || {}).textContent || "", WorksOn: !!document.querySelector('#treaty-page [data-row="applies_to_retained"] .seg') })`, &page)
	if page.Note != "Ceded from what the company keeps after coinsurance." || page.WorksOn {
		t.Errorf("the treaty page beside coinsurance: %+v", page)
	}
	e.noErrors("NAR picker")
}

// A basis written by hand: death_benefit_less_reserve on preneed opens with
// no message, the picker showing it; death_benefit_less_account_value is
// the engine's message at the treaty, the picker showing it as written.
func TestReinsuranceHandWrittenBasis(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "reinsurance_preneed.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(raw), "nar_basis: death_benefit_less_cash_value", "nar_basis: death_benefit_less_reserve", 1)), 0o644)
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance [data-list='treaties'] a.row")`)
	var errs int
	e.js(`document.querySelectorAll("#reinsurance [data-engine-error]").length`, &errs)
	e.openTreaty("yrt_xs_600")
	_, value, _ := e.narPicker()
	if value != "death_benefit_less_reserve" || errs != 0 {
		t.Errorf("less reserve: the picker %q, %d messages", value, errs)
	}
	text := strings.Replace(string(raw), "nar_basis: death_benefit_less_cash_value", "nar_basis: death_benefit_less_account_value", 1)
	want := engineMessages(t, e.td, "preneed_re", "preneed", text)
	os.WriteFile(p, []byte(text), 0o644)
	e.open("/liabilities/products")
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector('#reinsurance [data-treaty-error="yrt_xs_600"]')`)
	var got string
	e.js(`document.querySelector('#reinsurance [data-treaty-error="yrt_xs_600"]').textContent`, &got)
	if len(want) != 1 || got != want[0] {
		t.Errorf("the page says %q, the engine %q", got, want)
	}
	e.openTreaty("yrt_xs_600")
	opts, value, _ := e.narPicker()
	if value != "death_benefit_less_account_value" || !slices.Contains(opts, "The death benefit less the account value (as written)") {
		t.Errorf("less account value on preneed: the picker %v %q", opts, value)
	}
	e.noErrors("hand-written basis")
}

func TestReinsuranceMappedBandSave(t *testing.T) {
	t.Run("inforce", func(t *testing.T) { mappedBandSave(t, "") })
	t.Run("legacy", func(t *testing.T) { mappedBandSave(t, ", new_business: nb_term.yaml") })
}

func mappedBandSave(t *testing.T, sales string) {
	t.Helper()
	proj := strings.Replace(e2eProjection, "inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml", "inforce: modelpoints_term.csv, inforce_layout: shares.yaml, reinsurance: shares_yrt.yaml"+sales, 1)
	e := newEnvWith(t, proj)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("shares.yaml", strings.Replace(e.readFile("inforce/actuarigo_standard.yaml"), "attributes:\n", "attributes:\n  reins_share: {column: reins_share}\n", 1))
	rows := strings.Split(strings.TrimSpace(e.readFile("modelpoints_term.csv")), "\n")
	rows[0] += ",reins_share"
	for i := 1; i < len(rows); i++ {
		rows[i] += ",0.40"
	}
	write("modelpoints_term.csv", strings.Join(rows, "\n")+"\n")
	write("shares_yrt.yaml", `treaties:
  - {name: first, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: reins_share}, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: second, form: yrt, excess_of_retention: 200000, quota_share: 0.45, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.openTreaty("second")
	e.wait(`!!document.querySelector("#ladder .kband:not([data-filler])")`)
	e.typeIn("#treaty-page [data-row='quota_share'] input", "0.5")
	e.wait(`!!document.querySelector('#ladder .kband[data-total="0.9"]')`)
	if msg := e.treatySave(); msg != "" {
		t.Fatal(msg)
	}
	saved := e.readFile("shares_yrt.yaml")
	if !strings.Contains(saved, "from_inforce: reins_share") || !strings.Contains(saved, "quota_share: 0.5") {
		t.Fatalf("saved treaties: %s", saved)
	}
	e.noErrors("mapped treaty")
}

// Shares read from the policies, saved from the page, reopened from disk
// and loaded as a run loads them (ACT-174): largest shares on different
// policies, a share not every record gives, and a line of new sales alone.
// One policy ceding more than all of a band still shows so, and the run
// refuses it.
func TestReinsuranceSharesOnPolicies(t *testing.T) {
	const inforce = "  - {name: shared, product: term, inforce: shares.csv, inforce_layout: shares.yaml, assumptions: liability_assumptions_term.yaml, reinsurance: shares_yrt.yaml}\n"
	const sales = "  - {name: shared, product: term, new_business: shares_plan.yaml, inforce_layout: shares.yaml, assumptions: liability_assumptions_term.yaml, reinsurance: shares_yrt.yaml}\n"
	const varies = "Each band is drawn for the policy that cedes the most of it: first and second have shares that vary by policy."
	for _, tc := range []struct {
		name, line, one, two string // the shares of the first two policies (or cells)
		before, total, note  string // the band's total as opened, and with third at 10%
		over                 string // the run's words, "" when it loads
		dated                string // second's applies_to and effective date
	}{
		{"disjoint peaks", inforce, "0.60,0.25", "0.25,0.60", "0.9", "0.95", varies, "", ""},
		{"some not read", inforce, "0.60,0.25", ",0.60", "0.9", "0.95", varies, "", ""},
		{"none read", inforce, ",0.25", ",0.60", "0.65", "0.7", "Drawn without first: no policy it covers gives its share.", "", ""},
		{"new sales only", sales, "0.60,0.25", "0.25,0.60", "0.9", "0.95", varies, "", ""},
		{"one policy over", inforce, "0.60,0.25", "0.60,0.35", "1", "1.05", varies, "105% in total (first 60%, second 35%, third 10%)", ""},
		{"dated, issued after", inforce, "0.60,0.50", "0.25,0.35", "0.65", "0.7", "Drawn without second: no policy it covers gives its share.", "", ", applies_to: inforce_only, effective: 2010-01-15"},
		{"dated, issued before", inforce, "0.60,0.35", "0.25,0.35", "1", "1.05", varies, "(on policies issued before 2020-01-15) — 105% in total (first 60%, second 35%, third 10%) on policy T10_M30_A, issued 2018-03-01", ", applies_to: inforce_only, effective: 2020-01-15"},
		{"dated, sold before", sales, "0.60,0.50", "0.25,0.35", "0.65", "0.7", "Drawn without second: no policy it covers gives its share.", "", ", applies_to: new_business_only, effective: 2027-06-15"},
		{"dated, sold before, in force then", sales, "0.60,0.35", "0.25,0.35", "1", "1.05", varies, "on sales plan cell 1, issued 2026-02-01", ", applies_to: inforce_only, effective: 2027-06-15"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, e2eProjection+tc.line)
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(e.td, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			withShares := func(from, to string) {
				rows := strings.Split(e.readFile(from), "\n")
				write(to, rows[0]+",first_share,second_share\n"+rows[1]+","+tc.one+"\n"+rows[2]+","+tc.two+"\n")
			}
			write("shares.yaml", strings.Replace(e.readFile("inforce/actuarigo_standard.yaml"), "attributes:\n", "attributes:\n  first_share: {column: first_share}\n  second_share: {column: second_share}\n", 1))
			withShares("modelpoints_term.csv", "shares.csv")
			withShares("nb_cells_term.csv", "shares_cells.csv")
			write("shares_plan.yaml", "cells: shares_cells.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 10}\n")
			const others = `treaties:
  - {name: first, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: first_share}, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
  - {name: second, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: second_share}, rates: {table: yrt_rates_made_up.csv, scalar: 1}SECOND}
`
			write("shares_yrt.yaml", strings.Replace(others, "SECOND", tc.dated, 1)+`  - {name: third, form: yrt, excess_of_retention: 200000, quota_share: 0.05, rates: {table: yrt_rates_made_up.csv, scalar: 1}}
`)
			load := func() error {
				return runner.Check(runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Lines: "shared", Nonforfeiture: "none", Financials: "none"})
			}
			if err := load(); err != nil {
				t.Fatalf("as opened: %v", err)
			}
			e.open("/product/shared/reinsurance")
			e.reinsOn()
			e.wait(`(document.querySelector("#reins-varies") || {}).textContent === ` + strconv.Quote(tc.note))
			e.openTreaty("third")
			e.wait(`!!document.querySelector('#ladder .kband[data-total="` + tc.before + `"]')`)
			e.typeIn("#treaty-page [data-row='quota_share'] input", "0.1")
			e.wait(`!!document.querySelector('#ladder .kband[data-total="` + tc.total + `"]')`)
			if msg := e.treatySave(); msg != "" {
				t.Fatal(msg)
			}
			saved, err := reinsurance.Load(filepath.Join(e.td, "shares_yrt.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			for i, column := range []string{"first_share", "second_share"} {
				if tr := saved.Treaties[i]; tr.QuotaShare.Source().Column != column || tr.Lower() != 200000 {
					t.Errorf("treaty %s changed: %+v", tr.Name, tr.QuotaShare.Source())
				}
			}
			if third := saved.Treaties[2]; third.MaxShare() != 0.1 || third.Lower() != 200000 {
				t.Errorf("saved %v of the layer from %v", third.MaxShare(), third.Lower())
			}
			e.reload()
			e.openTreaty("third")
			e.wait(`!!document.querySelector('#ladder .kband[data-total="` + tc.total + `"]') && document.querySelector("#treaty-page [data-row='quota_share'] input").value !== ""`)
			var over string
			e.js(`(document.querySelector("#ladder .kband.over [data-band-error]") || {}).textContent || ""`, &over)
			err = load()
			if tc.over == "" && (err != nil || over != "") || tc.over != "" && (err == nil || !strings.Contains(err.Error(), tc.over) || !strings.Contains(over, tc.over)) {
				t.Errorf("want %q; the page says %q, the run %v", tc.over, over, err)
			}
			e.screenshot("act174 " + tc.name)
			e.noErrors(tc.name)
		})
	}
}
