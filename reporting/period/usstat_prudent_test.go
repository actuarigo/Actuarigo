package period

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// UP2b §2.2: a US statutory valuation's prudent estimate names one of the
// model's sensitivities by its name and the model's sensitivities file
// ({sensitivity: <name>, file: <path>}), a file of several. The engine
// reads that sensitivity alone: the reserves are those of a close given
// the same sensitivity the old way (a file holding it alone), a sensitivity
// of the file that names a file that is not there does not stop the close
// (its files are not snapshotted), and a name the file no longer holds is
// none: the close finishes, its information the setting's blank meaning.
// On entity a's valuation at the 3-year horizon (shortened).
func TestUSStatPrudentEstimateByName(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	// The model's sensitivities: the fixture's prudent estimate, another
	// (the term line's margins alone, picked here) and one naming a file
	// that is not there.
	const model = `format_version: 2
sensitivities:
  - name: prudent_estimate
    lines:
      a_term: ../vm20/pe_term.yaml
      a_wl: ../../sens/whole_life_lapse_down_20.yaml
  - name: term_margins
    lines:
      a_term: ../vm20/pe_term.yaml
  - name: not_there
    lines:
      a_ulsg: sens/no_such_file.yaml
`
	// The old way: a file holding the picked sensitivity alone, beside the
	// valuation file.
	const alone = `format_version: 2
sensitivities:
  - name: term_margins
    lines:
      a_term: ../../vm20/pe_term.yaml
`
	run := func(prudent string, extra func(dir string)) ([]map[string]string, []string) {
		t.Helper()
		m, dir := twoEntities(t)
		shortened(t, dir)
		write(t, filepath.Join(dir, "sensitivities.yaml"), model)
		if extra != nil {
			extra(dir)
		}
		val := filepath.Join(dir, "a", "valuation.yaml")
		raw := readText(t, val)
		if !strings.Contains(raw, "prudent_estimate: pe.yaml\n") {
			t.Fatal("the fixture's valuation no longer names pe.yaml")
		}
		write(t, val, strings.Replace(raw, "prudent_estimate: pe.yaml\n", "prudent_estimate: "+prudent+"\n", 1))
		_, p, res := firstClose(t, m, "a_stat")
		if len(res.Open) > 0 {
			t.Fatalf("%s: open: %v", prudent, res.Open)
		}
		return vm20Rows(t, p), informationLines(t, p)
	}
	byName, info := run("{sensitivity: term_margins, file: ../sensitivities.yaml}", nil)
	oldWay, _ := run("term_alone.yaml", func(dir string) { write(t, filepath.Join(dir, "a", "term_alone.yaml"), alone) })
	if len(byName) == 0 || len(byName) != len(oldWay) {
		t.Fatalf("vm20_reserves.csv: %d rows by name, %d the old way", len(byName), len(oldWay))
	}
	for i := range byName {
		for k, v := range oldWay[i] {
			if byName[i][k] != v {
				t.Errorf("row %d, %s: %q by name, %q the old way", i, k, byName[i][k], v)
			}
		}
	}
	// The sensitivity read is the one named, said by its name: the term
	// margins give nothing for the universal life and whole life lines.
	leaves := "Prudent-estimate assumptions: term_margins (sensitivities.yaml) gives nothing for a_ulsg, a_wl, so those projections use the product's own assumptions."
	if !slices.Contains(info, leaves) {
		t.Errorf("the close's information does not say what the picked sensitivity leaves out: %q", info)
	}
	// A name the file no longer holds: none, said as the setting's blank.
	none, info := run("{sensitivity: removed_since, file: ../sensitivities.yaml}", nil)
	if len(none) == 0 {
		t.Fatal("no VM-20 reserves with the picked sensitivity removed")
	}
	if !slices.Contains(info, `The sensitivity "removed_since" is no longer in the model.`) {
		t.Errorf("the close's information does not name the removed sensitivity: %q", info)
	}
	blank := "The VM-20 projections use each product's own assumptions with no prudent-estimate margins"
	if !slices.ContainsFunc(info, func(s string) bool { return strings.Contains(s, blank) }) {
		t.Errorf("the close's information does not say the blank's meaning: %q", info)
	}
}
