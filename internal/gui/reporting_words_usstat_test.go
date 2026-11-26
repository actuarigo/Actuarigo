package gui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// US2b (kickback 1): the US stat basis's requirement and information texts,
// as a close writes them (a valuation of the us_stat fixture with VM-22
// elected early), read in the page's words: no engine key is left.
func TestUSStatMessagesHaveNoKeys(t *testing.T) {
	reg := plan.NewRegistry()
	if err := compile.Register(reg); err != nil {
		t.Fatal(err)
	}
	p, err := plan.LoadWith("../../regimes/us_stat/plan.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	key := regexp.MustCompile(`[a-z0-9]+_[a-z0-9_]+|[a-z0-9]+=[a-z0-9]|\bvm2[02]\b|\bfunction\b`)
	for in, want := range map[string]string{
		"us_stat: 3 records of us_spia issued 2026-01-01 to 2026-01-01 are not valued: VM-22 is not available in this version; these contracts are valued under the legacy method only if the entity elects the transition": "VM-22 is not available in this version",
		"Block annuity has no opening statutory reserve of legacy formula reserves, VM-22 from a prior close: its contracts' legacy reserve stands in for the starting asset split.":                                        "legacy reserve stands in",
		"1 records of us_term issued 2019-05-01 to 2019-05-01 are valued under legacy formula reserves: the entity has not elected VM-20 for 2017-2019 issues (left blank, the transition).":                                "not elected VM-20 for 2017-2019 issues",
		// US3b's exclusion test notes.
		"The valuation elects not to run the stochastic exclusion test (Run the stochastic exclusion test: off): the stochastic reserve is calculated.":                                                        "the stochastic reserve is calculated",
		"The valuation elects not to run the deterministic exclusion test (Run the deterministic exclusion test: off): the deterministic reserve is calculated.":                                               "the deterministic reserve is calculated",
		"not computed: line us_term is not valued on the VM-20 net premium reserve, whose valuation net premiums the deterministic exclusion test sums":                                                        "not valued on the VM-20 net premium reserve",
		"The deterministic exclusion test may not be used for term insurance (VM-20 6.B.1.b): the deterministic reserve is calculated.":                                                                        "may not be used for term insurance",
		"Group life holds universal life with a secondary guarantee not elected non-material (VM-20 6.B.1.a): it does not pass the deterministic exclusion test, and the deterministic reserve is calculated.": "does not pass the deterministic exclusion test",
		"group life: certified as passing the stochastic exclusion test (VM-20 6.A.1.a.iii); not tested":                                                                                                       "certified as passing",
		"stochastic exclusion ratio 0.030000 passes against 0.060000: a 5000.00 (scenario 9), b 5100.00 (scenario 16, cell base), c 4000.00":                                                                   "stochastic exclusion ratio",
		// US4's requirements, information and notes.
		"us_stat: VM-20's net premium reserve sets its valuation interest rate from the Moody's averages (VM-20 3.C.2): give the valuation's VM-20 net premium reserve interest rates (Moody's averages and seed year). Not computed. (vm20.npr)": "Moody's averages",
		"The VM-20 projections use each product's own assumptions with no prudent-estimate margins, except the prescribed mortality margins.":                                                                                                     "no prudent-estimate margins",
		"The VM-20 stochastic reserves have no additional amount for risks the models do not capture (VM-20 5.E): none is given, so it is 0.":                                                                                                     "no additional amount",
		"group us_life/term, Term: net premium reserve 9312.06 plus 0.00, the excess of the deterministic reserve over the net premium reserve less the due and deferred premium asset (VM-20 2.A.1.a, 2.A.2.b, 2.A.3.b)":                         "the excess of the deterministic reserve",
		"group us_life/ulsg: its categories' own deterministic reserves sum to 1500.00 and the group's is 3000.00: the group's is allocated to them in proportion (VM-20 4.C)":                                                                    "allocated to them in proportion",
		"group us_life/term, Term: its policies' minimum net premium reserves sum to zero or less, so its excess is allocated to them equally":                                                                                                    "allocated to them equally",
		"VM-20 7.E.1.g's alternative investment strategy: reinvestment in public non-callable corporate bonds, 50% A (PBR credit rating 6) and 50% AA (PBR credit rating 3), of 7.5 years, the company strategy's weighted average life":          "alternative investment strategy",
		"VM-20 reserves by policy (VM-20 2.C), after and before reinsurance ceded (8.D)":                                                                                                                                                          "reserves by policy",
		"Subgroup pool keeps the blocks of us_life: annuity is in us_legacy, so it is left out (a group lies within one entity).":                                                                                                                 "left out",
		// OT2b: the interim 6.B.5.d rule's information, and an NPR line the
		// chapter's basis has no method for.
		compile.DETMortalityText("Group us_life/ulsg", 1200, 1000): "prudent-estimate mortality is above the CSO",
		"run: not computed: " + compile.ReserveRefusedText("us_iul", errors.New("us_stat has no method for product iul: not in this series (USL01_overview, Deferred)")) + " (us_stat/close, us_stat/vm20.npr/unit=ub/ulsg)": "the US statutory reserve method is not available for Indexed universal life (IUL) in this version",
	} {
		got := w.plain(in)
		// Line, block and entity names are the user's own; take them out.
		bare := got
		for _, name := range []string{"us_spia", "us_term", "us_life", "us_legacy", "us_iul"} {
			bare = strings.ReplaceAll(bare, name, "")
		}
		if !strings.Contains(got, want) || key.MatchString(bare) {
			t.Errorf("plain(%q)\n got %q\nwant it to say %q with no engine key", in, got, want)
		}
	}
}

// US2b's words for a declared chapter step that is not built (the VM-20
// chapter before US4, testdata/reporting/vm20/unbuilt_vm20_plan.yaml, in a
// copy of the US stat plan): each in plain labels, no engine key. US4 built
// those steps, so the built-in plan no longer says them.
func TestUSStatUnbuiltMessagesHaveNoKeys(t *testing.T) {
	reg := plan.NewRegistry()
	if err := compile.Register(reg); err != nil {
		t.Fatal(err)
	}
	abs := func(p string) string {
		a, err := filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	raw, err := os.ReadFile("../../regimes/us_stat/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.NewReplacer("plan: vm20/plan.yaml", "plan: "+abs("../../testdata/reporting/vm20/unbuilt_vm20_plan.yaml"),
		"plan: legacy/plan.yaml", "plan: "+abs("../../regimes/us_stat/legacy/plan.yaml"), "table: methods.csv", "table: "+abs("../../regimes/us_stat/methods.csv")).Replace(string(raw))
	path := filepath.Join(t.TempDir(), "plan.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := plan.LoadWith(path, reg)
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	key := regexp.MustCompile(`[a-z0-9]+_[a-z0-9_]+|[a-z0-9]+=[a-z0-9]|\bvm2[02]\b|\bfunction\b`)
	for in, want := range map[string]string{
		"us_stat · vm20.npr: function vm20_npr is not available: not computed (us_stat/vm20.npr/block=life)":                                 "VM-20's net premium reserve is not available in this version",
		"us_stat · vm20.dr: function vm20_deterministic_reserve is not available: not computed (us_stat/vm20.dr/block=life)":                 "VM-20's deterministic reserve is not available in this version",
		"us_stat · vm20.sr: function vm20_stochastic_reserve is not available: not computed (us_stat/vm20.sr/block=life)":                    "VM-20's stochastic reserve is not available in this version",
		"not computed: function vm20_npr is not available":                                                                                   "VM-20's net premium reserve is not available in this version",
		"run: not computed: function vm20_npr is not available (us_stat/close, us_stat/reserve/block=life, us_stat/vm20_reserve/block=life)": "VM-20's net premium reserve is not available in this version",
	} {
		got := w.plain(in)
		if !strings.Contains(got, want) || key.MatchString(got) {
			t.Errorf("plain(%q)\n got %q\nwant it to say %q with no engine key", in, got, want)
		}
	}
}
