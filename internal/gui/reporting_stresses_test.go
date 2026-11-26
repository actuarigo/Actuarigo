package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

func reportingStressServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "testdata/reporting/ebs", "tables"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := New(run, Options{ConfigDir: t.TempDir(), HomeDir: root})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, root
}

// EBS's lapse stresses are declared by their change (EB1a): nothing to fill
// or compare; the read-back says the multiplier each block runs under, the
// fixture's 0.25 for deal_7 and the program's 0.40 for the block given none.
func TestReportingRequiredStresses(t *testing.T) {
	s, _ := reportingStressServer(t)
	response := reportingOK(t, s, "GET", "/api/reporting/stresses", nil)
	bases := response["bases"].([]any)
	if len(bases) != 1 {
		t.Fatal(response)
	}
	rows := bases[0].(map[string]any)["stresses"].([]any)
	if len(rows) != 2 {
		t.Fatal(response)
	}
	texts := map[string]string{}
	for _, value := range rows {
		row := value.(map[string]any)
		if row["filled"] != true || row["href"] != "" || len(row["edits"].([]any)) != 0 {
			t.Fatal(row)
		}
		for _, item := range row["pairs"].([]any) {
			pair := item.(map[string]any)
			if pair["mismatch"] != nil {
				t.Fatal(pair)
			}
			texts[row["name"].(string)+" "+pair["member"].(string)] = pair["text"].(string)
		}
	}
	for key, want := range map[string]string{
		"lapse_up deal_7":    "lapse rates × 1.25",
		"lapse_down deal_7":  "lapse rates × 0.80",
		"lapse_up general":   "lapse rates × 1.40",
		"lapse_down general": "lapse rates × 0.60",
	} {
		if texts[key] != want {
			t.Errorf("%s: %q, want %q (%v)", key, texts[key], want, texts)
		}
	}
	seed, home := searchServer(t)
	off, err := New(seed.prefs.RunFile, Options{ConfigDir: t.TempDir(), HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	off.OpenRunFile(seed.prefs.RunFile)
	if got := off.call("GET", "/api/reporting/stresses", nil); got.Code != 404 {
		t.Fatalf("reporting-off stresses: %d", got.Code)
	}
}

// Invalid membership stays a loader requirement; the readback must not invent
// membership or try to select products from a partial structure.
func TestReportingRequiredStressesInvalidStructure(t *testing.T) {
	s, root := reportingStressServer(t)
	blocks := filepath.Join(root, "testdata/reporting/ebs/blocks.yaml")
	if err := os.WriteFile(blocks, []byte("blocks:\n  - {name: first, entity: reinsurer_a, lines: [term]}\n  - {name: second, entity: reinsurer_a, lines: [term]}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	response := s.call("GET", "/api/reporting/stresses", nil)
	if response.Code == 200 || !strings.Contains(response.Body.String(), "exactly one block") {
		t.Fatalf("invalid structure lost loader requirement: %d %s", response.Code, response.Body)
	}
}

// With two valuations Sensitivities names none (no valuation=), so the
// route's own words are none: each valuation's stresses are put in its
// own basis's words before they are merged (stressesOf), and the engine's
// quiet note is the page's (VP3c: nothing on a page is called Reporting).
func TestStressesInEachValuationsWords(t *testing.T) {
	s, _ := valuationServer(t, true)
	if s.reportingWordsOf("") != nil {
		t.Fatal("two valuations and no name: the route has words of its own")
	}
	part := func(member, consequence, quiet string) *period.StressGroupsReadback {
		return &period.StressGroupsReadback{QuietNote: quiet, Bases: []period.StressBasisReadback{{Regime: "ebs", Label: "Bermuda EBS",
			Stresses: []period.StressReadback{{Name: "lapse_up", Lines: []string{}, Notes: []string{consequence}, Pairs: []period.StressPairReadback{{Member: member, Setting: "lapse_shock_up", Text: "no shock is set", Consequence: consequence}}}}}}}
	}
	out := stressesOf([]stressPart{
		{part("general", "lapse_shock_up is not set for block=general", stressesQuietNote), s.reportingWordsOf("life")},
		{part("deal_7", "setting lapse_shock_up of ebs is not set: ebs/lapse_up for block=deal_7 not computed", ""), s.reportingWordsOf("re")},
	})
	if out.QuietNote != stressesNote {
		t.Errorf("quiet note %q", out.QuietNote)
	}
	if len(out.Bases) != 1 || len(out.Bases[0].Stresses) != 1 || len(out.Bases[0].Stresses[0].Pairs) != 2 {
		t.Fatalf("one stress with both blocks: %+v", out)
	}
	row := out.Bases[0].Stresses[0]
	for _, p := range row.Pairs {
		if strings.Contains(p.Consequence, "lapse_shock_up") || !strings.Contains(p.Consequence, "lapse increase shock") {
			t.Errorf("%s: %q", p.Member, p.Consequence)
		}
	}
	for _, n := range row.Notes {
		if strings.Contains(n, "lapse_shock_up") {
			t.Errorf("note %q", n)
		}
	}
}
