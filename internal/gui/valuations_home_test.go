package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// starterServer is a server on a copy of testdata/examples_legacy/preneed, the
// repository's tables beside it: a model with no valuation and no legal
// entity declared.
func starterServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"testdata/examples_legacy/preneed", "tables"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/examples_legacy/preneed")
	run := filepath.Join(dir, "run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "out: ../../../output/starter_preneed", "out: "+filepath.Join(root, "out"), 1)), 0o644)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, dir
}

func homeOf(t *testing.T, s *Server) map[string]any {
	t.Helper()
	return reportingOK(t, s, "GET", "/api/home", nil)
}

func homeRows(home map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := home["valuations"].([]any)
	for _, r := range list {
		out = append(out, r.(map[string]any))
	}
	return out
}

func valuationNames(t *testing.T, model string) []string {
	t.Helper()
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range st.Reporting {
		out = append(out, v.Name)
	}
	return out
}

// A model with no valuation: Home has no section and offers New
// valuation; its count line is the projections' alone. Create with every
// box blank: the basis's label for a name, EBS, the implied entity (no
// entities written), the model's own date for its first close; Home then
// shows its row, not run, on that close.
func TestNewValuationOnStarter(t *testing.T) {
	s, dir := starterServer(t)
	home := homeOf(t, s)
	if _, ok := home["valuations"]; ok || home["new_valuation"] != true {
		t.Fatalf("a model with no valuation: %v %v", home["valuations"], home["new_valuation"])
	}
	if home["summary"] != "1 projection · 1 not run yet" {
		t.Fatalf("count line: %q", home["summary"])
	}
	offer := reportingOK(t, s, "GET", "/api/valuations/new", nil)
	bases := offer["bases"].([]any)
	if first := bases[0].(map[string]any); first["id"] != "ebs" || first["label"] != "Bermuda EBS" {
		t.Fatalf("EBS is not first: %v", bases)
	}
	// Each basis carries its unvetted note, IFRS 17's with its own
	// sentence after it (walk 18).
	for _, b := range bases {
		m := b.(map[string]any)
		want := yamlx.UnvettedNote
		if m["id"] == "ifrs17" {
			want += " These are not IFRS 17 financial statements."
		}
		if m["note"] != want {
			t.Errorf("%v's note %q, want %q", m["id"], m["note"], want)
		}
	}
	ents := offer["entities"].([]any)
	if offer["implied"] != true || len(ents) != 1 || ents[0].(map[string]any)["name"] != projection.DefaultEntity {
		t.Fatalf("the implied entity: %v %v", offer["implied"], ents)
	}
	if _, ok := offer["date"]; ok { // PJ1a: no date offered; a valuation's dates are its own
		t.Fatalf("date: %v", offer["date"])
	}
	got := reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "date": "2026-01-31"})
	if got["name"] != "Bermuda_EBS" || got["label"] != "Bermuda EBS" || got["href"] != "#/valuation/Bermuda_EBS/covered" || got["note"] != nil {
		t.Fatalf("create: %v", got)
	}
	model := filepath.Join(dir, "projection.yaml")
	if names := valuationNames(t, model); len(names) != 1 || names[0] != "Bermuda_EBS" {
		t.Fatalf("the model's list: %v", names)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "valuations/Bermuda_EBS.yaml"))
	// The run choices are the open projection's (its run file's financial
	// statements), relative to the valuation's folder.
	if err != nil || string(raw) != "format_version: 1\nbasis: ebs\nfinancials: ../financials.yaml\n" {
		t.Fatalf("the valuation's file: %q %v", raw, err)
	}
	st, _ := projection.LoadSettings(model)
	date := st.ValuationDate.Format("2006-01-02")
	if _, err := os.Stat(filepath.Join(dir, "valuations/Bermuda_EBS/closes", date+".tmp")); err != nil {
		t.Fatalf("the first close: %v", err)
	}
	rows := homeRows(homeOf(t, s))
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	r := rows[0]
	if r["label"] != "Bermuda EBS" || r["date"] != date || r["date_sub"] != "first close" || r["state"] != "not_run" || r["status"] != "Not run" || r["headline"] != nil {
		t.Fatalf("the row: %v", r)
	}
	if !strings.HasPrefix(r["sub"].(string), "Bermuda EBS · ") {
		t.Fatalf("the row's line: %q", r["sub"])
	}
	home = homeOf(t, s)
	if home["summary"] != "1 valuation · 1 projection · 1 projection not run · 1 valuation not run" {
		t.Fatalf("count line: %q", home["summary"])
	}
	if !strings.HasPrefix(home["valuation_note"].(string), "Bermuda EBS: ") {
		t.Fatalf("the note's line: %q", home["valuation_note"])
	}
	// A second, its name typed: taken in any case is refused.
	if r := s.call("POST", "/api/valuations", map[string]any{"action": "create", "name": "bermuda_ebs", "date": "2026-01-31"}); r.Code != 400 || !strings.Contains(r.Body.String(), "already used") {
		t.Fatalf("a taken name: %d %s", r.Code, r.Body)
	}
	if r := s.call("POST", "/api/valuations", map[string]any{"action": "create", "name": "x", "date": "2026-02-15"}); r.Code != 400 || !strings.Contains(r.Body.String(), "month end") {
		t.Fatalf("a date not a month end: %d %s", r.Code, r.Body)
	}
	// A date typed with slashes is quoted back as typed.
	if r := s.call("POST", "/api/valuations", map[string]any{"action": "create", "name": "x", "date": "2026/03/31"}); r.Code != 400 || !strings.Contains(r.Body.String(), "2026∕03∕31") {
		t.Fatalf("a date with slashes: %d %s", r.Code, r.Body)
	}
}

// The EBS fixture with one valuation: a second one on EBS shows reinsurer_a
// as in the first, unticked; Create with it ticked writes it (the earlier
// valuation keeps it, the engine's rule) and the list grows in order.
func TestNewValuationEntityTaken(t *testing.T) {
	s, dir := valuationServer(t, false)
	offer := reportingOK(t, s, "GET", "/api/valuations/new", nil)
	b := offer["bases"].([]any)[0].(map[string]any)
	if held := b["held"].(map[string]any); held["reinsurer_a"] != "In Bermuda EBS" || len(b["ticked"].([]any)) != 0 {
		t.Fatalf("held on EBS: %v ticked %v", held, b["ticked"])
	}
	if _, dated := offer["date"]; offer["implied"] != false || dated {
		t.Fatalf("offer: %v", offer)
	}
	// The blank's meaning on EBS: every entity not in another valuation,
	// here none.
	if w := b["none_ticked"]; w != "None ticked: every legal entity not in another valuation on Bermuda EBS, which here is none" {
		t.Fatalf("none ticked: %v", w)
	}
	rows := offer["rows"].(map[string]any)
	if e := rows["entities"].(map[string]any); e["label"] != "Legal entities" || e["small"] != "An entity can be in one valuation on each basis" || e["blank"] != "every legal entity" {
		t.Fatalf("the entities' words: %v", e)
	}
	if n := rows["name"].(map[string]any); n["label"] != "Name" || n["blank"] != "the basis's name" {
		t.Fatalf("the name's words: %v", n)
	}
	if d := rows["date"].(map[string]any); d["label"] != "First valuation date" || d["small"] != "A month end" || d["blank"] != "no valuation date: a valuation's dates are its own" {
		t.Fatalf("the date's words: %v", d)
	}
	// All entities already belong to the first valuation. The new
	// valuation creates an empty first close without reading the lines
	// that need financial statements or the assets that back them.
	const date = "2026-03-31"
	got := reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "nofin", "basis": "ebs", "date": date})
	if got["name"] != "nofin" || got["note"] != nil {
		t.Fatalf("create without financials: %v", got)
	}
	if r := homeRows(homeOf(t, s)); len(r) != 2 || r[1]["date"] != date || r[1]["date_sub"] != "first close" || r[1]["state"] != "not_run" || !strings.Contains(r[1]["sub"].(string), "0 blocks") {
		t.Fatalf("a valuation with an empty first close: %v", r)
	}
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "nofin")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(date)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Meta.Entities) != 0 {
		t.Fatalf("empty close records entities %v", p.Meta.Entities)
	}
	inputs, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		switch in.Role {
		case "inforce", "holdings", "portfolio", period.RoleInput + "holdings":
			t.Errorf("empty close captured %s: %s", in.Role, in.File)
		}
	}
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "nofin"})
	// When the open projection names financial statements, the new
	// valuation keeps that setting even though it also covers no entities.
	run := s.prefs.RunFile
	os.WriteFile(run, []byte("projection: testdata/reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: testdata/reporting/ebs/financials.yaml\nout: out\n"), 0o644)
	got = reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "second", "basis": "ebs", "entities": []string{"reinsurer_a"}, "date": "2026-03-31"})
	if got["name"] != "second" || got["note"] != nil {
		t.Fatalf("create: %v", got)
	}
	if names := valuationNames(t, model); strings.Join(names, ",") != "ebs,second" {
		t.Fatalf("the model's list: %v", names)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "valuations/second.yaml"))
	if string(raw) != "format_version: 1\nbasis: ebs\nentities: [reinsurer_a]\nfinancials: ../financials.yaml\n" {
		t.Fatalf("the file: %q", raw)
	}
	vrows := homeRows(homeOf(t, s))
	if len(vrows) != 2 || vrows[1]["date"] != "2026-03-31" || vrows[1]["date_sub"] != "first close" || !strings.Contains(vrows[1]["sub"].(string), "0 blocks") {
		t.Fatalf("rows: %v", vrows)
	}
	// Two valuations on one basis: the note's line names the basis once.
	if note := homeOf(t, s)["valuation_note"].(string); strings.Count(note, "Bermuda EBS:") != 1 {
		t.Fatalf("the note's line: %q", note)
	}
}

// The two-valuation fixture: each basis offers what is free, in words for
// what is held.
func TestNewValuationTwoHeld(t *testing.T) {
	s, _ := valuationServer(t, true)
	offer := reportingOK(t, s, "GET", "/api/valuations/new", nil)
	for _, x := range offer["bases"].([]any) {
		b := x.(map[string]any)
		held := b["held"].(map[string]any)
		switch b["id"] {
		case "ebs":
			if held["company_b"] != "In life" || held["reinsurer_a"] != "In re" {
				t.Fatalf("EBS held: %v", held)
			}
		default:
			if len(held) != 0 || len(b["ticked"].([]any)) != 2 {
				t.Fatalf("%v held %v ticked %v", b["id"], held, b["ticked"])
			}
		}
	}
}

// A run close: the row says up to date with the time it ran, the
// headline, and Open results; an input changed after puts it out of date
// naming the file.
func TestValuationRowRun(t *testing.T) {
	s, dir := valuationServer(t, false)
	model := filepath.Join(dir, "projection.yaml")
	st, _ := projection.LoadSettings(model)
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	market := filepath.Join(dir, "reporting/market.yaml")
	p, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {market}}}, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	r := homeRows(homeOf(t, s))[0]
	if r["state"] != "not_run" || r["date"] != "2026-01-31" || r["date_sub"] != "first close" {
		t.Fatalf("never run: %v", r)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	r = homeRows(homeOf(t, s))[0]
	if r["state"] != "up_to_date" || !strings.HasPrefix(r["status"].(string), "Up to date · ran 20") {
		t.Fatalf("run: %v", r)
	}
	if h, _ := r["headline"].(string); !strings.HasPrefix(h, "Technical provisions ") || r["results"] != "#/valuation/ebs/results" {
		t.Fatalf("headline: %v", r)
	}
	// Another valuation created (the model's list changes): this one is
	// still up to date.
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "other", "date": "2026-01-31"})
	if r = homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" {
		t.Fatalf("after another valuation's Create: %v", r)
	}
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	os.WriteFile(setupFile, []byte(strings.Replace(string(raw), "coc_rate: 0.06", "coc_rate: 0.05", 1)), 0o644)
	r = homeRows(homeOf(t, s))[0]
	if r["state"] != "out_of_date" || r["status"] != "Out of date · cost of capital rate changed" {
		t.Fatalf("changed: %v", r)
	}
	if sum := homeOf(t, s)["summary"]; !strings.Contains(sum.(string), "1 valuation out of date") {
		t.Fatalf("count line: %v", sum)
	}
}

// Rename: the model's list and the file named after the valuation follow,
// its closes kept where they were; Remove: off the list, its files stay.
// A signed close that needs to run again (its earlier close re-opened):
// Home's row says Results' state and offers no Run (the engine refuses a
// signed close) but the way on, matching what Results offers: while the
// earlier close is re-opened, "Run the <date> close again." on that
// close's Results, where Run is (and run from there, the earlier close
// runs, not the current one); once it has run, "Sign off the <date> close
// again."; once it is signed again, the current close's own sentence,
// linking to it, where Re-open… is.
func TestValuationRowSignedNeedsRerun(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	signVia(t, s, "ebs", "2026-01-31", "A")
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	signVia(t, s, "ebs", "2026-04-30", "B")
	if row := valuationHomeRow(t, s, "ebs"); row["state"] != valSignedOff || row["reopen"] != nil || row["new_close"] == nil {
		t.Fatalf("signed off: %v", row)
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/reopen?valuation=ebs", map[string]string{"reason": "fix"})
	row := valuationHomeRow(t, s, "ebs")
	if row["state"] != valOutOfDate || row["status"] != closeNeedsRerun+" · the 2026-01-31 close was re-opened after this one ran" ||
		row["reopen"] != "#/valuation/ebs/results?close=2026-01-31" || row["reopen_label"] != "Run the 2026-01-31 close again." || row["new_close"] != nil {
		t.Fatalf("signed and needing to run again: %v", row)
	}
	// The re-opened close's Results offers Run (and Sign off…, run before).
	if c := closesOf(t, s, "ebs", "2026-01-31"); footOf(c) != (closeFoot{Run: true, Sign: true}) {
		t.Fatalf("the re-opened close's foot: %+v", c.Foot)
	}
	f := ebsFolder(t, dir, "ebs")
	before, err := f.Get("2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	// Its Run runs it, not the current close.
	reportingOK(t, s, "POST", "/api/valuation/run?name=ebs&close=2026-01-31", map[string]any{})
	if end := waitJob(t, s); end.Error != "" {
		t.Fatalf("the re-opened close's run: %+v", end)
	}
	var st struct {
		ResultHref string `json:"result_href"`
	}
	if err := json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.ResultHref != "#/valuation/ebs/results?close=2026-01-31" {
		t.Fatalf("the run's result page: %q", st.ResultHref)
	}
	after, err := f.Get("2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	if after.Open() || after.Meta.Signed == nil || before.Meta.Signed == nil || after.Meta.Signed.At != before.Meta.Signed.At {
		t.Fatalf("the current close changed: %+v", after.Meta.Signed)
	}
	if row = valuationHomeRow(t, s, "ebs"); row["reopen"] != "#/valuation/ebs/results?close=2026-01-31" || row["reopen_label"] != "Sign off the 2026-01-31 close again." {
		t.Fatalf("after the re-opened close ran: %v", row)
	}
	// Signed again: the current close is re-opened to run it again, as
	// its Results says, from the same words.
	signVia(t, s, "ebs", "2026-01-31", "A")
	row = valuationHomeRow(t, s, "ebs")
	if row["state"] != valOutOfDate || row["reopen"] != "#/valuation/ebs/results?close=2026-04-30" || row["reopen_label"] != closeReopenToRun {
		t.Fatalf("after the earlier close was signed again: %v", row)
	}
	if c := closesOf(t, s, "ebs", ""); c.Cells[1].State != closeNeedsRerun || c.Foot.Sentence != closeReopenToRun {
		t.Fatalf("Results: %+v", c)
	}
	// A close the valuation does not have is not run.
	if r := s.call("POST", "/api/valuation/run?name=ebs&close=2027-01-31", map[string]any{}); r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "The valuation has no 2027-01-31 close.") {
		t.Fatalf("a close it does not have: %d %s", r.Code, r.Body)
	}
}

func TestValuationRenameRemove(t *testing.T) {
	s, dir := starterServer(t)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "old", "date": "2026-01-31"})
	model := filepath.Join(dir, "projection.yaml")
	if r := s.call("POST", "/api/valuations", map[string]any{"action": "rename", "name": "old", "to": "bad name"}); r.Code != 400 {
		t.Fatalf("a bad name: %d", r.Code)
	}
	got := reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "rename", "name": "old", "to": "fresh"})
	if got["name"] != "fresh" {
		t.Fatal(got)
	}
	if names := valuationNames(t, model); strings.Join(names, ",") != "fresh" {
		t.Fatalf("list: %v", names)
	}
	if _, err := os.Stat(filepath.Join(dir, "valuations/old.yaml")); !os.IsNotExist(err) {
		t.Fatalf("the old file stays: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "valuations/fresh.yaml"))
	if err != nil || !strings.Contains(string(raw), "closes: old/closes") {
		t.Fatalf("the renamed file: %q %v", raw, err)
	}
	if r := homeRows(homeOf(t, s)); len(r) != 1 || r[0]["name"] != "fresh" || r[0]["date_sub"] != "first close" || r[0]["state"] != "not_run" {
		t.Fatalf("row after rename: %v", r)
	}
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "fresh"})
	if names := valuationNames(t, model); len(names) != 0 {
		t.Fatalf("list after remove: %v", names)
	}
	if raw, _ := os.ReadFile(model); strings.Contains(string(raw), "valuations") {
		t.Fatalf("the key stays: %s", raw)
	}
	for _, f := range []string{"valuations/fresh.yaml", "valuations/old/closes"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s removed: %v", f, err)
		}
	}
	if _, ok := homeOf(t, s)["valuations"]; ok {
		t.Fatal("a section with no valuation")
	}
	// A new one of the old name takes a free file and folder.
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "fresh", "date": "2026-01-31"})
	raw, _ = os.ReadFile(filepath.Join(dir, "valuations/fresh_2.yaml"))
	if !strings.Contains(string(raw), "closes: fresh_2/closes") {
		t.Fatalf("a second fresh: %q", raw)
	}
	if r := s.call("POST", "/api/valuations", map[string]any{"action": "remove", "name": "nothing"}); r.Code != 404 {
		t.Fatalf("an unknown name: %d", r.Code)
	}
}

// Home's headline read from a step (the close's compile, seconds on the
// starter model) is kept per close and given again while the close's
// files are as they were; a run writing its requirements again reads it
// afresh.
func TestValuationHeadlineCached(t *testing.T) {
	stampsSettleAtOnce(t)
	s, dir := valuationServer(t, false)
	model := filepath.Join(dir, "projection.yaml")
	st, _ := projection.LoadSettings(model)
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	market := filepath.Join(dir, "reporting/market.yaml")
	p, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {market}}}, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	headline := func() string {
		h, _ := homeRows(homeOf(t, s))[0]["headline"].(string)
		return h
	}
	want := headline()
	if !strings.HasPrefix(want, "Technical provisions ") {
		t.Fatalf("headline: %q", want)
	}
	key := headlineKey{p.Dir, valuationHeadlines["ebs"].step, valuationHeadlines["ebs"].sum}
	c, ok := headlineCache.get(key)
	if !ok || !c.ok {
		t.Fatalf("headline not kept: %v %v", c, ok)
	}
	// A kept figure is what Home shows while the close's files are unchanged.
	c.total = 1
	headlineCache.put(key, c)
	if got := headline(); got == want || !strings.HasPrefix(got, "Technical provisions ") {
		t.Fatalf("kept headline not used: %q", got)
	}
	// The requirements written again (as a run writes them last): read afresh.
	req := filepath.Join(p.Dir, period.RequirementsFile)
	raw, err := os.ReadFile(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(req, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := headline(); got != want {
		t.Fatalf("after requirements written again: %q, want %q", got, want)
	}
}
