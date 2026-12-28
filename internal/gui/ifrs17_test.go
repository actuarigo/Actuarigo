package gui

import (
	"github.com/actuarigo/actuarigo/projection"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A blank current discount curve on the IFRS 17 basis reads, on the
// valuation's pages, by the setting's label, never its key (IF1a test 2).
func TestIFRS17NoCurveWords(t *testing.T) {
	p, err := plan.Load("../../regimes/ifrs17/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	got := w.plain("ifrs17: curve setting current_curve is not set to a market snapshot curve name: affected value not computed (market)")
	if !strings.Contains(got, "Current discount curve") || strings.Contains(got, "current_curve") {
		t.Errorf("the requirement in words: %q", got)
	}
}

// Every key of a line's entry under the valuation file's ifrs17: lines has
// its row, with a label and a blank (the map's entries are one YAML row in
// the schema, so the schema test cannot see them).
func TestIFRS17LineRows(t *testing.T) {
	shape := reflect.TypeOf(reporting.IFRS17LineShape())
	for i := range shape.NumField() {
		key := "ifrs17.lines[]." + strings.Split(shape.Field(i).Tag.Get("yaml"), ",")[0]
		m, ok := valuationMeta[key]
		if !ok || m.Name == "" || m.Blank == "" {
			t.Errorf("%s: row %+v", key, m)
		}
	}
	treaty := reflect.TypeOf(reporting.IFRS17TreatyShape())
	for i := range treaty.NumField() {
		key := "ifrs17.treaties[]." + strings.Split(treaty.Field(i).Tag.Get("yaml"), ",")[0]
		m, ok := valuationMeta[key]
		if !ok || m.Name == "" || m.Blank == "" {
			t.Errorf("%s: row %+v", key, m)
		}
	}
	for _, key := range []string{"ifrs17", "ifrs17.lines", "ifrs17.groups", "ifrs17.groups.no_significant_risk_margin", "ifrs17.opening", "ifrs17.treaties"} {
		if valuationMeta[key].Name == "" {
			t.Errorf("%s: no row", key)
		}
	}
}

// The IFRS 17 sums' notes and members read in words on the valuation's
// pages: a product, a block, a legal entity, a cohort, never "unit" or an
// engine member key.
func TestIFRS17MemberWords(t *testing.T) {
	p, err := plan.Load("../../regimes/ifrs17/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	for in, want := range map[string]string{
		compile.NoUnitNote("line=short"):                          "No cohort is in the product short.",
		compile.NoUnitNote("block=general"):                       "No cohort is in the block general.",
		compile.NoUnitNote("entity=ifrs_co"):                      "No cohort is in the legal entity ifrs_co.",
		"not computed for line=term_coins":                        "not computed for product term_coins",
		"not computed for unit=general/term/2025/onerous/ifrs_co": "not computed for cohort Term life 2025 · Onerous, General",
		compile.SpanningNote:                                      compile.SpanningNote,
	} {
		got := w.plain(in)
		if got != want {
			t.Errorf("%q reads %q, want %q", in, got, want)
		}
		for _, bad := range []string{"unit", "line=", "portfolio=", "@"} {
			if strings.Contains(got, bad) {
				t.Errorf("%q reads %q: it shows %q", in, got, bad)
			}
		}
	}
	if got := w.nodeTitle("ifrs17/lrc_block/block=general"); strings.Contains(got, "block=") || strings.Contains(got, "@") {
		t.Errorf("the block sum's title: %q", got)
	}
}

// A close's line led by a product and its product type keeps the
// product's name as written ("wl (whole life): …", never "Wl"); a line
// led by a word starts with a capital (IP3 §2.1).
func TestIFRS17LineStartKeepsProductNames(t *testing.T) {
	for in, want := range map[string]string{
		"wl (whole life): not covered by IFRS 17 in this version beyond the list for every product: Nothing more.": "wl (whole life): not covered by IFRS 17 in this version beyond the list for every product: Nothing more.",
		"term_coins (term): not covered":  "term_coins (term): not covered",
		"spia: no actual premiums":        "spia: no actual premiums",
		"no actual premiums are given.":   "No actual premiums are given.",
		"contracts (as given) are taken.": "Contracts (as given) are taken.",
	} {
		if got := lineStart(in); got != want {
			t.Errorf("%q starts %q, want %q", in, got, want)
		}
	}
}

// ifrs17InformationDir holds the IFRS 17 closes' frozen information lines
// (the payout case's three closes and the mixed fixture's four, frozen by
// TestIFRS17Information in reporting/aoc).
const ifrs17InformationDir = "../../testdata/reporting/ifrs17/expected"

// ifrs17FixtureNames are the IFRS 17 fixtures' own names (lines, entities,
// portfolios): the user's words, not engine keys.
var ifrs17FixtureNames = regexp.MustCompile(`\b(?:term_coins|whole_life|coins_term_50|ifrs_co|payout_co|other_co|index_three|index_one|\d+\.\d+)\b`)

// keyPath is a valuation file's key path in a message ("ifrs17: lines:");
// productWords the words the Terms do not use for a product.
var (
	keyPath      = regexp.MustCompile(`\b[a-z0-9_]+:\s+[a-z0-9_]+:`)
	productWords = regexp.MustCompile(`(?i)\b(?:lines?|groups?|portfolios?)\b`)
)

// Every information line of the IFRS 17 closes, the statements' defect
// requirement, a group's opening balances note and a group's node in a
// message read in words: no engine key, no member key, no "unit" (IF4
// test 8). The US statutory groups keep their words
// (TestReportingNodeGroupWords).
func TestIFRS17MessagesHaveNoKeys(t *testing.T) {
	p, err := plan.Load("../../regimes/ifrs17/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	infos, _ := filepath.Glob(filepath.Join(ifrs17InformationDir, "information_*.txt"))
	if len(infos) != 7 {
		t.Fatalf("%d frozen closes in %s, want the payout case's 3 and the mixed fixture's 4", len(infos), ifrs17InformationDir)
	}
	var msgs []string
	for _, file := range infos {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")...)
	}
	const group = "general/whole_life/2026/onerous/ifrs_co"
	const heldGroup = "held/coins_term_50/2026/ifrs_co"
	msgs = append(msgs,
		compile.IFRS17ReconcileDefectText(compile.GroupLabelWords(group), "101", 0.25),
		compile.IFRS17ReconcileDefectText("the block general of the legal entity ifrs_co", "100", 1),
		compile.IFRS17UnallocatedRepaymentText("wl", 2000, 2),
		compile.IFRS17NegativeClaimsText(compile.GroupLabelWords(group), 1800, 2000, false),
		compile.IFRS17NegativeClaimsText(compile.GroupLabelWords(group), 1800, 2000, true),
		compile.IFRS17ComponentsAboveClaimsText("wl", 1000, 2000),
		compile.IFRS17ComponentsAboveClaimsText(compile.GroupLabelWords(group), 1000, 2000),
		compile.IFRS17BlankComponentsText(compile.GroupLabelWords(group)),
		compile.IFRS17ZeroClaimsText("wl", compile.GroupLabelWords(group)),
		compile.IFRS17SharedByWeightText(true, "wl"),
		compile.IFRS17SharedByWeightText(false, "wl", "term"),
		"the opening balances of the "+compile.GroupLabelWords(group)+" cannot be read",
		compile.IFRS17AccountValueOCIText("fda"),
		compile.IFRS17ExpectedAmountsText("term", "claims"),
		compile.IFRS17OpeningOmittedText(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
		// An actuals file giving one cohort's item twice, by its two names.
		compile.ActualsRepeatedCohortText("actuals file a.csv", 2, 5, "outstanding_claims", "spia", compile.IFRS17CohortWords("payout/spia/2026/other/payout_co")),
		"not computed for ifrs17/csm/unit="+group,
		"not computed for aoc/ifrs17/opening/ifrs17/lrc_block/block=general",
		// A group of reinsurance contracts held (IF6a).
		compile.IFRS17HeldInformation(heldGroup),
		compile.IFRS17ReconcileDefectText(compile.GroupLabelWords(heldGroup), "100", 0.5),
		"the opening balances of the "+compile.GroupLabelWords(heldGroup)+" cannot be read",
		"not computed for ifrs17/held_csm/unit="+heldGroup,
		"not computed for ifrs17/held_csm/unit="+heldGroup+"/loss_recovery",
		"not computed: the records of term_coins are in more than one cohort of reinsurance held under coins_term_50",
		// A close that formed no cohorts.
		"run: not computed: "+compile.IFRS17NoCohortsText+" (ifrs17/close)",
		compile.IFRS17NoCohortsText)
	// The run's stop for a product, treaty or block the valuation file
	// names and the model does not have (a product removed after it was
	// given IFRS 17 facts): plain words, no key path, never line, group
	// or portfolio for a product.
	stops := []string{
		"walk.yaml: " + compile.IFRS17UnknownProductText("ghost"),
		"walk.yaml: " + compile.IFRS17UnknownTreatyText("ghosttreaty"),
		"walk.yaml: " + compile.IFRS17UnknownBlockText("ghostblock"),
		// An index scenario set whose paths are not the close's; one
		// without an index a strategy credits from.
		compile.IndexPathsText("index_three", 3, 1),
		compile.IndexMissingText("index_one", []string{"NDX"}),
	}
	for _, m := range stops {
		got := w.plain(m)
		if keyPath.MatchString(got) {
			t.Errorf("%q reads %q: it shows a key path", m, got)
		}
		if k := productWords.FindString(got); k != "" {
			t.Errorf("%q reads %q: it says %q", m, got, k)
		}
	}
	msgs = append(msgs, stops...)
	for _, m := range msgs {
		got := w.plain(m)
		rest := ifrs17FixtureNames.ReplaceAllString(guardFileName.ReplaceAllString(got, ""), "")
		if k := engineKey.FindString(rest); k != "" {
			t.Errorf("%q reads %q: it names the engine key %s", m, got, k)
		}
		for _, bad := range []string{"unit", "=", "@", "ifrs17/"} {
			// "coverage units" are plain words, not a unit member.
			if strings.Contains(noSlashWords(got), bad) {
				t.Errorf("%q reads %q: it shows %q", m, got, bad)
			}
		}
	}
	// Every part node of a group (the fulfillment cash flows' components
	// and coverage unit bands, the risk adjustment's pieces, the CSM
	// step's balances and items) and every read of a step's part, in
	// words: the part's words, the step's label, the group.
	partNodes := map[string][]string{"fcf_locked": append(slices.Clone(compile.IFRS17Components), compile.IFRS17CUBands...),
		"ra": compile.IFRS17RAParts(), "csm": compile.IFRS17CSMParts[1:],
		"held_fcf_locked": append(slices.Clone(compile.IFRS17Components), compile.IFRS17CUBands...),
		"held_csm":        append(slices.Clone(compile.IFRS17CSMParts[1:]), compile.IFRS17HeldParts...)}
	checked := 0
	for step, parts := range partNodes {
		g := group
		if strings.HasPrefix(step, "held_") {
			g = heldGroup
		}
		for _, part := range parts {
			for _, id := range []string{"ifrs17/" + step + "/unit=" + g + "/" + part, "ifrs17/" + step + "." + part + "@opening"} {
				got := w.nodeTitle(id)
				words := compile.IFRS17PartWords(part)
				if !strings.Contains(strings.ToLower(got), strings.ToLower(words)) || strings.Contains(got, part+")") || strings.Contains(got, "/") {
					t.Errorf("%s reads %q, want the part's words %q", id, got, words)
				}
				rest := ifrs17FixtureNames.ReplaceAllString(got, "")
				if k := engineKey.FindString(rest); k != "" {
					t.Errorf("%s reads %q: it names the engine key %s", id, got, k)
				}
				checked++
			}
		}
	}
	if checked < 80 {
		t.Errorf("%d part nodes checked", checked)
	}
	if got, want := w.plain("not computed for ifrs17/csm/unit="+group+"/outstanding_claims"), "not computed for Outstanding claims (CSM) for "+compile.GroupLabelWords(group); got != want {
		t.Errorf("a part node in a message reads %q, want %q", got, want)
	}
	// A cohort whose entity is named like a part (an entity "claims") is a
	// cohort, not a part of one: only a sixth piece of the label is a part.
	// The model's entities tell it apart; the pages always know them
	// (reporting_words_cache.go, valuation.go).
	we := newReportingWords([]*plan.Plan{p})
	we.entities = []string{"ifrs_co", "claims", "release"}
	for _, named := range []string{"general/term/2026/onerous/claims", "general/term/2026/onerous/release"} {
		if got, want := we.nodeTitle("ifrs17/csm/unit="+named), we.nodeTitle("ifrs17/csm/unit="+group); !strings.Contains(got, compile.GroupLabelWords(named)) || got == want {
			t.Errorf("the group %s reads %q, want its label %q", named, got, compile.GroupLabelWords(named))
		}
		if got, want := we.nodeTitle("ifrs17/csm/unit="+named+"/outstanding_claims"), "Outstanding claims (CSM) for "+compile.GroupLabelWords(named); !strings.Contains(got, want) {
			t.Errorf("a part of the group %s reads %q, want %q", named, got, want)
		}
	}
	// A group's node: its title and what Verify says differs.
	id := "ifrs17/csm/unit=" + group
	title := w.nodeTitle(id)
	if !strings.Contains(title, compile.GroupLabelWords(group)) || strings.Contains(title, "unit") || strings.Contains(title, "/") {
		t.Errorf("the group's node title: %q", title)
	}
	if got := differWords(w, "node "+id+": differs"); got != title {
		t.Errorf("Verify's words for the group's node: %q, want %q", got, title)
	}
}

// A part of a cohort imported with a four-piece label (no entity) reads
// as the part of that cohort, a cohort whose entity is named like a part
// as a cohort, and a formed five-piece cohort's part as its part: with
// the model's entities known (the pages' words) and from the plans alone.
func TestIFRS17ThreePieceGroupPartWords(t *testing.T) {
	p, err := plan.Load("../../regimes/ifrs17/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plansOnly := newReportingWords([]*plan.Plan{p})
	withEntities := newReportingWords([]*plan.Plan{p})
	withEntities.entities = []string{"ifrs_co", "claims", "release"}
	type want struct{ node, part, group string }
	cases := []want{
		// Imported four-piece labels and their parts.
		{"ifrs17/csm/unit=general/spia/2026/imported_a/outstanding_claims", "outstanding claims", "general/spia/2026/imported_a"},
		{"ifrs17/csm/unit=general/spia/2026/imported_a/acquisition_unrecovered", "insurance acquisition cash flows not yet recovered", "general/spia/2026/imported_a"},
		{"ifrs17/fcf_locked/unit=general/spia/2026/imported_a/cu_band_3", "future coverage units 2 to 3 years ahead", "general/spia/2026/imported_a"},
		{"ifrs17/csm/unit=general/spia/2026/imported_a", "", "general/spia/2026/imported_a"},
		// A formed five-piece cohort and its part.
		{"ifrs17/csm/unit=general/spia/2026/other/ifrs_co/outstanding_claims", "outstanding claims", "general/spia/2026/other/ifrs_co"},
		{"ifrs17/csm/unit=general/spia/2026/other/ifrs_co", "", "general/spia/2026/other/ifrs_co"},
		// An imported label whose fourth piece reads like a formed cohort's.
		{"ifrs17/csm/unit=general/spia/2026/onerous/outstanding_claims", "outstanding claims", "general/spia/2026/onerous"},
		// A cohort of reinsurance held and its part.
		{"ifrs17/held_csm/unit=held/coins_term_50/2026/ifrs_co/loss_recovery", "loss-recovery component", "held/coins_term_50/2026/ifrs_co"},
	}
	// An entity named like a part, told apart only by the model's
	// entities: a group, and a part of it.
	named := []want{
		{"ifrs17/csm/unit=general/term/2026/onerous/claims", "", "general/term/2026/onerous/claims"},
		{"ifrs17/csm/unit=general/term/2026/onerous/claims/release", "CSM released", "general/term/2026/onerous/claims"},
	}
	for _, w := range []*reportingWords{plansOnly, withEntities} {
		all := cases
		if len(w.entities) > 0 {
			all = append(slices.Clone(cases), named...)
		}
		for _, c := range all {
			got := w.nodeTitle(c.node)
			if !strings.HasSuffix(got, " for "+compile.GroupLabelWords(c.group)) {
				t.Errorf("entities %v: %s reads %q, want the group %s", w.entities, c.node, got, compile.GroupLabelWords(c.group))
			}
			if c.part != "" && !strings.HasPrefix(strings.ToLower(got), strings.ToLower(c.part)+" (") {
				t.Errorf("entities %v: %s reads %q, want the part's words %q first", w.entities, c.node, got, c.part)
			}
			for _, bad := range []string{"outstanding_claims", "acquisition_unrecovered", "cu_band", "unit", "/"} {
				if strings.Contains(noSlashWords(got), bad) {
					t.Errorf("entities %v: %s reads %q: it shows %q", w.entities, c.node, got, bad)
				}
			}
		}
	}
	// In a message, as the re-check's and the requirements' lines put it.
	if got, want := withEntities.plain("not computed for ifrs17/csm/unit=general/spia/2026/imported_a/outstanding_claims"), "not computed for Outstanding claims (CSM) for "+compile.GroupLabelWords("general/spia/2026/imported_a"); got != want {
		t.Errorf("a three-piece group's part in a message reads %q, want %q", got, want)
	}
}

// ifrs17TwoEntitiesDir holds the IF5 two-entity model's frozen close
// information (TestIFRS17TwoEntities).
const ifrs17TwoEntitiesDir = "../../testdata/reporting/ifrs17_two_entities/expected"

// ifrs17TwoEntitiesNames are the two-entity model's own names (its lines,
// entities, blocks and treaty) and decimals: the user's words, not keys.
var ifrs17TwoEntitiesNames = regexp.MustCompile(`\b(?:term_coins|coins_term_50|term_m|spia_m|wl_out|whole_life|dec_co|mar_co|dec_life|dec_deal|mar_life|\d[\d,]*\.\d+)\b`)

// Every information line of the two-entity model's six closes reads in
// words as the pages show it (IF5 §2 test 4): no engine key, no member
// key, no "unit"; the two entities' groups by their labels, each close's
// lines of what is not covered by product among them.
func TestIFRS17TwoEntitiesMessagesHaveNoKeys(t *testing.T) {
	p, err := plan.Load("../../regimes/ifrs17/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{p})
	infos, _ := filepath.Glob(filepath.Join(ifrs17TwoEntitiesDir, "information_*.txt"))
	if len(infos) != 6 {
		t.Fatalf("%d frozen closes in %s, want the December entity's 4 and the March entity's 2", len(infos), ifrs17TwoEntitiesDir)
	}
	notCovered := 0
	for _, file := range infos {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
			got := w.plain(m)
			if strings.Contains(got, "not covered by IFRS 17") || strings.Contains(got, "Not covered by IFRS 17") {
				notCovered++
			}
			rest := ifrs17TwoEntitiesNames.ReplaceAllString(guardFileName.ReplaceAllString(got, ""), "")
			if k := engineKey.FindString(rest); k != "" {
				t.Errorf("%s: %q reads %q: it names the engine key %s", filepath.Base(file), m, got, k)
			}
			for _, bad := range []string{"unit", "=", "@", "ifrs17/"} {
				if strings.Contains(noSlashWords(got), bad) {
					t.Errorf("%s: %q reads %q: it shows %q", filepath.Base(file), m, got, bad)
				}
			}
		}
	}
	// Each close: the common line and a line per line valued (the December
	// entity's three, the March entity's two).
	if want := 4*(1+3) + 2*(1+2); notCovered != want {
		t.Errorf("%d lines of what is not covered, want %d", notCovered, want)
	}
	// A cohort of each entity reads by its label.
	for _, g := range []string{"mar_life/whole_block/2027/onerous/mar_co", "dec_life/whole_life/2026/other/dec_co"} {
		title := w.nodeTitle("ifrs17/csm/unit=" + g)
		if !strings.Contains(title, compile.GroupLabelWords(g)) || strings.Contains(title, "unit") || strings.Contains(title, "/") {
			t.Errorf("the group %s reads %q", g, title)
		}
	}
}

// noSlashWords is a title with the words that hold a slash of their own
// taken out: "coverage unit", and the product page's name of the payout
// annuity ("Payout annuity (SPIA / DIA)").
func noSlashWords(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "coverage unit", ""), projection.ProductLabel(projection.ProductSPIA), "")
}
