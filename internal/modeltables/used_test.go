package modeltables

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/tables"
)

// starterCopy is a copy of the starter model as the package ships it
// (examples/starter/model/, the repository's tables in its own tables/
// folder, its links into them rewritten as tools/package_beta.sh rewrites
// them): its projection file.
func starterCopy(t *testing.T) string {
	t.Helper()
	model := filepath.Join(t.TempDir(), "model")
	for src, dst := range map[string]string{"../../examples/starter/model": model, "../../tables": filepath.Join(model, "tables")} {
		if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	deep := regexp.MustCompile(`((?:\.\./){4,})tables/`)
	filepath.WalkDir(filepath.Join(model, "config"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return err
		}
		raw, _ := os.ReadFile(p)
		out := deep.ReplaceAllStringFunc(string(raw), func(m string) string { return m[9:] })
		if out != string(raw) {
			os.WriteFile(p, []byte(out), 0o644)
		}
		return nil
	})
	return filepath.Join(model, "config", "projection.yaml")
}

// froms are the tables' From, in order.
func froms(l *UsedList) []string {
	var out []string
	for _, x := range l.Tables {
		out = append(out, x.From)
	}
	return out
}

// XL2a item 1 on the starter model: every table its documents name, once
// (its lines', treaty's, classes', strategies', reserve bases' and
// valuations'), and the prescribed tables its settings read (Table K: its
// US valuation's asset rules leave pbr_rating_table blank under method
// vm20), not VM-20's grading or margin tables (no line weighs its
// mortality toward an industry table); grouped by kind as the Tables view,
// Other last. The 2017 CSO loaded ANB its US stat valuation reads is the
// shipped file its reserve bases name: listed once, as that file.
func TestUsedTablesStarter(t *testing.T) {
	l, err := UsedTables(DiskReader, starterCopy(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tables/USA_Mortality/2012_iam_period_anb.csv",
		"tables/USA_Mortality/1980_cso_ultimate_alb.csv",
		"tables/USA_Mortality/1980_cso_anb.csv",
		"tables/USA_Mortality/2015_vbt_anb.csv",
		"tables/USA_Mortality/2017_cso_loaded_anb.csv",
		"tables/USA_Mortality/2015_preneed_basic_alb.csv",
		"tables/USA_Improvements/scale_g2_anb.csv",
		"prescribed",
		"config/us/naic/current_spreads.csv",
		"config/us/naic/default_costs.csv",
		"config/us/naic/long_term_spreads.csv",
		"config/us/npr_reference_rates.csv",
		"config/reserves/payout_valuation_rates.csv",
		"config/assets/spreads.csv",
		"config/reserves/table_a_nonforfeiture_rates.csv",
		"config/reserves/table_a_valuation_rates.csv",
		"config/assumptions/universal_life_coi.csv",
		"config/assumptions/universal_life_maximum_coi.csv",
		"config/assumptions/universal_life_surrender_charges.csv",
		"config/reinsurance/yrt_rates.csv",
	}
	if got := froms(l); !slices.Equal(got, want) {
		t.Errorf("used tables:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var prescribed []string
	for _, x := range l.Tables {
		if x.Path == "" {
			prescribed = append(prescribed, x.Prescribed)
			if !x.Table.Metadata.Prescribed {
				t.Errorf("%s: its header says it is not prescribed", x.Prescribed)
			}
		}
	}
	if !slices.Equal(prescribed, []string{tables.TableK}) {
		t.Errorf("prescribed tables %v", prescribed)
	}
	if len(l.Notes) != 0 {
		t.Errorf("notes %q", l.Notes)
	}
}

// A model's own edited copy of a prescribed table, under its name, is not
// the table a run reads with no file named: both are listed, the model's
// file first.
func TestUsedTablesEditedCopyKeepsPrescribed(t *testing.T) {
	proj := starterCopy(t)
	cso := filepath.Join(ModelFolder(proj), "tables", "USA_Mortality", "2017_cso_loaded_anb.csv")
	raw := mustRead(t, cso)
	i := strings.LastIndex(raw, ",")
	write(t, cso, raw[:i+1]+"0.5\n")
	l, err := UsedTables(DiskReader, proj)
	if err != nil {
		t.Fatal(err)
	}
	got := froms(l)
	at := slices.Index(got, "tables/USA_Mortality/2017_cso_loaded_anb.csv")
	if at < 0 || at+1 >= len(got) || got[at+1] != "prescribed" || l.Tables[at+1].Prescribed != tables.CSO2017LoadedANB {
		t.Errorf("an edited copy and the prescribed table: %v", got)
	}
}

// A sensitivity's own copy of a table is used (the run file's
// sensitivities); a named file not on the disk is left out with a note; a
// line weighing its mortality toward the VBT at 50% credibility reads
// VM-20's grading and margin tables.
func TestUsedTablesSensitivityMissingToward(t *testing.T) {
	proj := starterCopy(t)
	cfg := filepath.Dir(proj)
	write(t, filepath.Join(cfg, "sens", "lapse_copy.csv"), "policy_year,rate\n1,0.05\n2,0.04\n")
	write(t, filepath.Join(cfg, "sens", "term_lapse.yaml"), "format_version: 2\nextends: ../assumptions/term.yaml\nlapse:\n  rates_table: {file: lapse_copy.csv}\nmortality:\n  toward:\n    table: ../../tables/USA_Mortality/2015_vbt_anb.csv\n    credibility: 0.5\n")
	write(t, filepath.Join(cfg, "sens", "sensitivities.yaml"), "format_version: 2\nsensitivities:\n  - name: lapse_copy\n    lines:\n      us_term: term_lapse.yaml\n")
	run := filepath.Join(cfg, "projections", "all_blocks.yaml")
	raw, err := os.ReadFile(run)
	if err != nil {
		t.Fatal(err)
	}
	write(t, run, string(raw)+"sensitivities: ../sens/sensitivities.yaml\n")
	// The UL line's surrender charges file is gone.
	if err := os.Remove(filepath.Join(cfg, "assumptions", "universal_life_surrender_charges.csv")); err != nil {
		t.Fatal(err)
	}
	l, err := UsedTables(DiskReader, proj)
	if err != nil {
		t.Fatal(err)
	}
	got := froms(l)
	if !slices.Contains(got, "config/sens/lapse_copy.csv") {
		t.Errorf("the sensitivity's own copy is not listed: %v", got)
	}
	if slices.Contains(got, "config/assumptions/universal_life_surrender_charges.csv") {
		t.Error("a missing file is listed")
	}
	if len(l.Notes) != 1 || !strings.Contains(l.Notes[0], "config/assumptions/universal_life_surrender_charges.csv is named by the model but is not on the disk") {
		t.Errorf("notes %q", l.Notes)
	}
	var prescribed []string
	for _, x := range l.Tables {
		if x.Path == "" {
			prescribed = append(prescribed, x.Prescribed)
		}
	}
	want := []string{"USA_Mortality/vm20_grading.csv", "USA_Mortality/vm20_margins/company_buhlmann.csv",
		"USA_Mortality/vm20_margins/company_limited_fluctuation.csv", "USA_Mortality/vm20_margins/industry.csv", tables.TableK}
	slices.Sort(prescribed)
	slices.Sort(want)
	if !slices.Equal(prescribed, want) {
		t.Errorf("prescribed %v, want %v", prescribed, want)
	}
}

// A model with no VM-20 or US stat settings reads no prescribed table.
func TestUsedTablesNoPrescribed(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "tables", "lapse.csv"), "# actuarigo table: 1\n# name: Lapse\n# kind: lapse\npolicy_year,rate\n1,0.05\n")
	write(t, filepath.Join(root, "term.yaml"), "format_version: 2\nbasis_name: t\nmortality:\n  table: ../tables/USA_Mortality/2015_vbt_anb.csv\nlapse:\n  rates_table: {file: tables/lapse.csv}\n")
	proj := write(t, filepath.Join(root, "projection.yaml"), "format_version: 2\nvaluation_date: 2025-12-31\nlines_of_business:\n  - {name: t, product: term, inforce: i.csv, assumptions: term.yaml}\n")
	l, err := UsedTables(DiskReader, proj)
	if err != nil {
		t.Fatal(err)
	}
	if got := froms(l); !slices.Equal(got, []string{"tables/lapse.csv"}) {
		t.Errorf("used %v", got)
	}
	if len(l.Notes) != 1 || !strings.Contains(l.Notes[0], "../tables/USA_Mortality/2015_vbt_anb.csv is named by the model but is not on the disk") {
		t.Errorf("notes %q", l.Notes)
	}
}

// XL2a item 3: the export writes one tab per used table, its folder's tags
// in Kind and For, and two hidden names (its file, the fingerprint of its
// rows); nothing in the model changes; it never overwrites a workbook
// unless told to; and every tab reads back to the same values (the round
// trip, through internal/tablebook's reader).
func TestExportStarter(t *testing.T) {
	proj := starterCopy(t)
	root := ModelFolder(proj)
	// A table tagged by its folder only.
	write(t, filepath.Join(root, "tables", "lapse", "vm20", "plain.csv"), "policy_year,rate\n1,0.05\n")
	write(t, filepath.Join(filepath.Dir(proj), "assumptions", "term.yaml"), mustRead(t, filepath.Join(filepath.Dir(proj), "assumptions", "term.yaml"))+"lapse:\n  rates_table: {file: ../../tables/lapse/vm20/plain.csv}\n")
	before := snapshot(t, root)
	out := filepath.Join(t.TempDir(), "model tables.xlsx")
	res, err := Export(DiskReader, Disk, proj, out, false)
	if err != nil {
		t.Fatal(err)
	}
	l, _ := UsedTables(DiskReader, proj)
	if len(res.Tabs) != len(l.Tables) || len(res.Tabs) != 21 {
		t.Fatalf("%d tabs for %d tables", len(res.Tabs), len(l.Tables))
	}
	if res.Words != "21 tables written to model tables.xlsx in "+filepath.Dir(out)+"." {
		t.Errorf("words %q", res.Words)
	}
	if after := snapshot(t, root); !mapsEqual(before, after) {
		t.Error("the export changed a file of the model")
	}
	wb, err := tablebook.ReadWorkbook(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Tabs) != len(l.Tables) {
		t.Fatalf("%d tabs read back", len(wb.Tabs))
	}
	for i, tab := range wb.Tabs {
		u := l.Tables[i]
		if tab.Err != nil {
			t.Errorf("%s: %v", tab.Sheet, tab.Err)
			continue
		}
		if tab.Sheet != res.Tabs[i].Sheet {
			t.Errorf("tab %d is %q, the report says %q", i, tab.Sheet, res.Tabs[i].Sheet)
		}
		names := map[string]string{}
		for _, n := range tab.Names {
			text, _ := n.Text()
			names[n.Name] = text
			if !n.Hidden {
				t.Errorf("%s: name %s is not hidden", tab.Sheet, n.Name)
			}
		}
		wantFile := u.From
		if u.Path == "" {
			wantFile = PrescribedFile + u.Prescribed
		}
		if names[NameFile] != wantFile {
			t.Errorf("%s: %s %q, want %q", tab.Sheet, NameFile, names[NameFile], wantFile)
		}
		if names[NameRows] != tablebook.RowsSHA256(u.Table) || names[NameRows] != tablebook.RowsSHA256(tab.Table) {
			t.Errorf("%s: the rows' fingerprint %q is not the model table's or the tab's", tab.Sheet, names[NameRows])
		}
		if names[NameSettings] != exportSettingsFingerprint(u.Table, u.Tags) {
			t.Errorf("%s: the settings fingerprint %q is not the model table's", tab.Sheet, names[NameSettings])
		}
		if tab.Table.Metadata.Kind != pick(u.Tags.KindFromFolder, u.Tags.Kind, u.Table.Metadata.Kind) || tab.Table.Metadata.For != pick(u.Tags.ForFromFolder, u.Tags.For, u.Table.Metadata.For) {
			t.Errorf("%s: kind %q for %q", tab.Sheet, tab.Table.Metadata.Kind, tab.Table.Metadata.For)
		}
		if !slices.Equal(tab.Table.Header, roundTripped(t, u.Table).Header) || !slices.EqualFunc(tab.Table.Rows, roundTripped(t, u.Table).Rows, slices.Equal) {
			t.Errorf("%s: the values do not read back", tab.Sheet)
		}
	}
	// The folder's tags are on the plain table's tab.
	i := slices.Index(froms(l), "tables/lapse/vm20/plain.csv")
	if i < 0 || wb.Tabs[i].Table.Metadata.Kind != "lapse" || wb.Tabs[i].Table.Metadata.For != "vm20" {
		t.Errorf("the folder-tagged table: %d", i)
	}
	// An existing workbook is not overwritten unless asked.
	if _, err := Export(DiskReader, Disk, proj, out, false); !errors.Is(err, ErrExists) {
		t.Errorf("a second export over the first: %v", err)
	}
	if _, err := Export(DiskReader, Disk, proj, out, true); err != nil {
		t.Errorf("overwrite: %v", err)
	}
	if got := ExportName(Disk, filepath.Dir(out), root); got != "model tables (2).xlsx" {
		t.Errorf("the free name %q", got)
	}
	if got := ExportName(Disk, t.TempDir(), root); got != "model tables.xlsx" {
		t.Errorf("the name %q", got)
	}
}

func pick(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

// roundTripped is the table as a tab gives it back: header and rows in
// ReadTab's form.
func roundTripped(t *testing.T, tb *tablebook.Table) *tablebook.Table {
	t.Helper()
	var b bytes.Buffer
	if err := tablebook.WriteWorkbook(&b, []tablebook.Entry{{Table: tb}}); err != nil {
		t.Fatal(err)
	}
	wb, err := tablebook.ReadWorkbookFrom(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil || wb.Tabs[0].Table == nil {
		t.Fatal(err, wb.Tabs[0].Err)
	}
	return wb.Tabs[0].Table
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// snapshot is every file under dir and its bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range treeOf(t, dir) {
		out[f] = mustRead(t, filepath.Join(dir, f))
	}
	return out
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A file record too long for a defined name is said, not dropped
// silently; the rows' and settings' fingerprints are still written.
func TestExportEntriesLongPath(t *testing.T) {
	tb := &tablebook.Table{Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "0.05"}}}
	long := strings.Repeat("deep/", 60) + "lapse.csv"
	entries, notes, err := ExportEntries(&UsedList{Tables: []UsedTable{{Path: "/m/" + long, From: long, Table: tb}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries[0].Names) != 2 || entries[0].Names[0].Name != NameRows || entries[0].Names[1].Name != NameSettings {
		t.Errorf("names %+v", entries[0].Names)
	}
	if len(notes) != 1 || !strings.HasPrefix(notes[0], long+": its path is too long to record on its tab") {
		t.Errorf("notes %q", notes)
	}
}

// The tables a model names are the same when each of its YAML files starts
// with a byte-order mark (Windows Notepad's "UTF-8 with BOM").
func TestUsedTablesByteOrderMark(t *testing.T) {
	model := starterCopy(t)
	want, err := UsedTables(DiskReader, model)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = filepath.WalkDir(filepath.Dir(model), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return err
		}
		n++
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, append([]byte("\ufeff"), raw...), 0o644)
	})
	if err != nil || n < 10 {
		t.Fatalf("marked %d files: %v", n, err)
	}
	got, err := UsedTables(DiskReader, model)
	if err != nil {
		t.Fatal(err)
	}
	if len(want.Tables) == 0 || !slices.Equal(froms(got), froms(want)) || !slices.Equal(got.Notes, want.Notes) {
		t.Errorf("tables %v, want %v; notes %v", froms(got), froms(want), got.Notes)
	}
}
