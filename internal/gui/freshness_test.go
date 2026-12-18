package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// freshModel is a model folder with an assumptions file, a table and an
// in-force file, and a finished run folder whose run_inputs.csv lists them
// as they are, by the program "actuarigo dev (rev unknown)" (the stamp of
// a build under go test, CL2a).
func freshModel(t *testing.T) (model string, last *runFolder) {
	t.Helper()
	root := t.TempDir()
	model = filepath.Join(root, "model")
	out := filepath.Join(root, "output")
	for rel, text := range map[string]string{
		"run.yaml":                        "projection: projection.yaml\n",
		"assumptions/fda.yaml":            "basis_name: fda\n",
		"tables/lapse.csv":                "year,rate\n1,0.05\n",
		"inforce/myga.csv":                "id\n1\n",
		"../output/aggregate_summary.csv": "x\n",
	} {
		p := filepath.Join(model, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeRunInputs(t, out, testStamp, map[string]string{"run": "run.yaml", "assumptions": "assumptions/fda.yaml", "table": "tables/lapse.csv", "inforce": "inforce/myga.csv"}, model,
		"run", "assumptions", "table", "inforce")
	rf, ok := readRunFolder(out)
	if !ok {
		t.Fatal("not a run folder")
	}
	return model, &rf
}

// writeRunInputs writes out/run_inputs.csv as a run does: the program,
// notes (a run reading the asset pool's earned rate records its passes; a
// line from the result store, lcf_reused, its key's hash),
// then each role's file (relative to model) as it is now, in order.
func writeRunInputs(t *testing.T, out, program string, files map[string]string, model string, order ...string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("role,file,size_bytes,modified,sha256\nprogram," + program + ",,,\n")
	b.WriteString("earned_rate,settled in 2 passes; largest move in the last 0.0000% a year (month 1),,,\n")
	b.WriteString("lcf_reused,fda,,," + strings.Repeat("ab", sha256.Size) + "\n")
	for _, role := range order {
		p := filepath.Join(model, files[role])
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(p)
		sum := sha256.Sum256(raw)
		fmt.Fprintf(&b, "%s,%s,%d,%s,%s\n", role, p, fi.Size(), fi.ModTime().UTC().Format(time.RFC3339), hex.EncodeToString(sum[:]))
	}
	if err := os.WriteFile(filepath.Join(out, runInputsFile), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// touch moves a file's modification time on without changing it.
func touch(t *testing.T, p string) {
	t.Helper()
	at := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// One case per state: never run, didn't finish, untracked (no
// run_inputs.csv, or one that does not read), up to date.
func TestFreshnessStates(t *testing.T) {
	s := &Server{}
	model, last := freshModel(t)
	if got := s.freshnessOf(disk, nil, model, "dev"); got.State != freshNotRun {
		t.Errorf("never run: %+v", got)
	}
	failed := *last
	failed.Incomplete = "the run did not finish"
	if got := s.freshnessOf(disk, &failed, model, "dev"); got.State != freshFailed || got.Title != "the run did not finish" {
		t.Errorf("didn't finish: %+v", got)
	}
	if got := s.freshnessOf(disk, last, model, "dev"); got.State != freshUpToDate || len(got.Changes) != 0 || got.First != "" {
		t.Errorf("as run: %+v", got)
	}
	p := filepath.Join(last.Dir, runInputsFile)
	for _, bad := range []string{"role,file\nprogram,x\n", "role,file,size_bytes,modified,sha256\nprogram,actuarigo dev,,,\ntable,/x.csv,big,2026-01-01T00:00:00Z,ab\n", "\"unclosed\n"} {
		os.WriteFile(p, []byte(bad), 0o644)
		if got := s.freshnessOf(disk, last, model, "dev"); got.State != freshUntracked || !strings.HasPrefix(got.Title, runInputsFile+": ") {
			t.Errorf("malformed %q: %+v", bad, got)
		}
	}
	os.Remove(p)
	if got := s.freshnessOf(disk, last, model, "dev"); got.State != freshUntracked || got.Title == "" {
		t.Errorf("no run_inputs.csv: %+v", got)
	}
}

// An edited assumptions file makes the projection out of date, naming it
// relative to the model; a removed table is "removed"; a file saved with
// no change keeps it up to date, and is hashed once however often Home
// asks.
func TestFreshnessChanges(t *testing.T) {
	s := &Server{}
	model, last := freshModel(t)

	lapse := filepath.Join(model, "tables", "lapse.csv")
	touch(t, lapse)
	for range 3 {
		if got := s.freshnessOf(disk, last, model, "dev"); got.State != freshUpToDate {
			t.Fatalf("a table saved with no change: %+v", got)
		}
	}
	if s.hashes.hashes != 1 {
		t.Errorf("the table was hashed %d times over three draws: want once", s.hashes.hashes)
	}

	fda := filepath.Join(model, "assumptions", "fda.yaml")
	os.WriteFile(fda, []byte("basis_name: fda2\n"), 0o644)
	got := s.freshnessOf(disk, last, model, "dev")
	want := []freshChange{{File: "assumptions/fda.yaml", Role: "assumptions", How: "changed"}}
	if got.State != freshOutOfDate || got.First != "assumptions/fda.yaml changed" || !slices.Equal(got.Changes, want) {
		t.Errorf("an edited assumptions file: %+v", got)
	}

	os.Remove(lapse)
	got = s.freshnessOf(disk, last, model, "dev")
	if len(got.Changes) != 2 || got.Changes[1] != (freshChange{File: "tables/lapse.csv", Role: "table", How: "removed"}) || got.Title != "assumptions/fda.yaml changed\ntables/lapse.csv removed" {
		t.Errorf("a removed table: %+v", got)
	}
}

// A run by another version of Actuarigo is out of date, said first.
func TestFreshnessProgramVersion(t *testing.T) {
	s := &Server{}
	model, last := freshModel(t)
	os.WriteFile(filepath.Join(model, "inforce", "myga.csv"), []byte("id\n1\n2\n"), 0o644)
	got := s.freshnessOf(disk, last, model, "1.3.0")
	if got.State != freshOutOfDate || !got.Updated || got.First != "Actuarigo was updated" || got.Title != "Actuarigo was updated\ninforce/myga.csv changed" {
		t.Errorf("another version: %+v", got)
	}
}

// The whole stamp is compared (CL2a): a run made by another commit of the
// same version number, or one made before the stamp named the commit, is
// out of date with the same words; the started and finished rows are not
// files.
func TestFreshnessProgramCommit(t *testing.T) {
	s := &Server{}
	for _, program := range []string{"actuarigo dev (rev 0123456789ab)", "actuarigo dev (rev 0123456789ab+modified)", "actuarigo dev"} {
		model, last := freshModel(t)
		writeRunInputs(t, last.Dir, program, map[string]string{"run": "run.yaml"}, model, "run")
		got := s.freshnessOf(disk, last, model, "dev")
		if got.State != freshOutOfDate || !got.Updated || got.First != "Actuarigo was updated" || got.Title != "Actuarigo was updated" {
			t.Errorf("%s: %+v", program, got)
		}
	}
	model, last := freshModel(t)
	p := filepath.Join(last.Dir, runInputsFile)
	raw, _ := os.ReadFile(p)
	stamped := strings.Replace(string(raw), testStamp+",,,\n", testStamp+",,,\nstarted,2026-11-26T09:30:00Z,,,\nfinished,2026-11-26T09:31:00Z,,,\n", 1)
	os.WriteFile(p, []byte(stamped), 0o644)
	if got := s.freshnessOf(disk, last, model, "dev"); got.State != freshUpToDate {
		t.Errorf("with started and finished rows: %+v", got)
	}
	head, _, err := readRunInputs(disk, p)
	if err != nil || head != (runHead{program: testStamp, started: "2026-11-26T09:30:00Z", finished: "2026-11-26T09:31:00Z"}) {
		t.Errorf("head %+v %v", head, err)
	}
}

// testStamp is the build's stamp under go test.
const testStamp = "actuarigo dev (rev unknown)"

// More than ten changes: ten listed, More counting the rest.
func TestFreshnessMore(t *testing.T) {
	s := &Server{}
	model, last := freshModel(t)
	files := map[string]string{}
	var order []string
	for i := range 13 {
		role := fmt.Sprintf("table%02d", i)
		files[role] = fmt.Sprintf("tables/t%02d.csv", i)
		os.WriteFile(filepath.Join(model, files[role]), []byte("x\n"), 0o644)
		order = append(order, role)
	}
	writeRunInputs(t, last.Dir, testStamp, files, model, order...)
	for _, role := range order {
		os.Remove(filepath.Join(model, files[role]))
	}
	got := s.freshnessOf(disk, last, model, "dev")
	if got.State != freshOutOfDate || len(got.Changes) != maxChanges || got.More != 3 || got.Changes[0].File != "tables/t00.csv" || !strings.HasSuffix(got.Title, "and 3 more") {
		t.Errorf("13 changes: %d listed, more %d, %+v", len(got.Changes), got.More, got)
	}
}

// A real run's run_inputs.csv reads as up to date on Home's terms, so does
// a second run's whose lines came from the result store, and an edit to
// its run file makes it out of date.
func TestFreshnessAfterRun(t *testing.T) {
	// The result store, as a release build has it (a test binary has no
	// VCS revision, so it is off unless allowed).
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	s, runFile, out := runServer(t)
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	last, ok := readRunFolder(out)
	if !ok {
		t.Fatal("no run folder")
	}
	model := filepath.Dir(runFile)
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshUpToDate {
		t.Fatalf("after the run: %+v", got)
	}
	// Run again with nothing changed: the lines' results come from the
	// store, and run_inputs.csv notes each (lcf_reused, with its key's
	// hash). That note still reads as a note: up to date, not untracked.
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("second run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	if last, ok = readRunFolder(out); !ok {
		t.Fatal("no run folder after the second run")
	}
	if raw, _ := os.ReadFile(filepath.Join(last.Dir, runInputsFile)); !strings.Contains(string(raw), "\nlcf_reused,") {
		t.Fatalf("the second run reused no line, so this test checks nothing:\n%s", raw)
	}
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshUpToDate {
		t.Fatalf("after a second run that reused its lines: %+v", got)
	}
	raw, _ := os.ReadFile(runFile)
	os.WriteFile(runFile, append(raw, "# edited\n"...), 0o644)
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshOutOfDate || got.First != "run.yaml changed" {
		t.Errorf("an edited run file: %+v", got)
	}
}

// Home gives each projection its freshness.
func TestHomeFreshness(t *testing.T) {
	s, _ := homeModel(t)
	got := map[string]string{}
	for _, p := range getHomeOf(t, s).Projections {
		got[p.Name] = p.Freshness.State
	}
	// Base (run.yaml): finished before run_inputs.csv; p2: didn't finish; p3, p4: never run.
	want := map[string]string{"run": freshUntracked, "p2": freshFailed, "p3": freshNotRun, "p4": freshNotRun}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q (%v)", k, got[k], v, got)
		}
	}
}

type queueStatus struct {
	statusResp
	Queue *runQueue `json:"queue"`
}

func queueStatusOf(t *testing.T, s *Server) queueStatus {
	t.Helper()
	var st queueStatus
	if err := json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// queueRunFiles are n copies of the server's run file, each writing its
// own output folder.
func queueRunFiles(t *testing.T, runFile string, n int) []string {
	raw, _ := os.ReadFile(runFile)
	var out []string
	for i := range n {
		p := filepath.Join(filepath.Dir(runFile), fmt.Sprintf("q%d.yaml", i))
		os.WriteFile(p, []byte(strings.Replace(string(raw), "out: out\n", fmt.Sprintf("out: out_q%d\n", i), 1)), 0o644)
		out = append(out, p)
	}
	return out
}

// A queue runs its run files in order, each into its own folder with its
// own log; a failure in the first still runs the second, and stays in the
// queue's status.
func TestRunQueueInOrder(t *testing.T) {
	s, runFile, _ := runServer(t)
	files := queueRunFiles(t, runFile, 2)
	var ran []string
	defer func(f func(context.Context, runner.Options) error) { runProjection = f }(runProjection)
	runProjection = func(ctx context.Context, opt runner.Options) error {
		ran = append(ran, opt.RunFile)
		if opt.RunFile == files[0] {
			return fmt.Errorf("the first fails")
		}
		return nil
	}
	rec := s.call("POST", "/api/run/queue", map[string]any{"runs": []map[string]any{{"path": files[0]}, {"path": files[1]}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	waitRun(t, s)
	st := queueStatusOf(t, s)
	if !slices.Equal(ran, files) {
		t.Errorf("ran %v, want %v", ran, files)
	}
	q := st.Queue
	if q == nil || q.Active || q.Done != 2 || q.Total != 2 || len(q.Failed) != 1 || q.Failed[0].RunFile != files[0] || q.Failed[0].Error != "the first fails" {
		t.Fatalf("queue status %+v", q)
	}
	for i, f := range files {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(f), fmt.Sprintf("out_q%d", i), "run_log.txt"))
		if err != nil || !strings.Contains(string(raw), "run file    "+f) {
			t.Errorf("run %d's log: %v %q", i, err, raw)
		}
	}
	// A run started after it clears the queue from the status.
	if rec := s.call("POST", "/api/run", map[string]any{"path": files[1]}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	waitRun(t, s)
	if st := queueStatusOf(t, s); st.Queue != nil {
		t.Errorf("after a single run the status still has the queue: %+v", st.Queue)
	}
}

// While a queue runs, its status names the run going on, and no other run
// or queue starts; Stop stops that run and clears the rest.
func TestRunQueueStop(t *testing.T) {
	s, runFile, _ := runServer(t)
	files := queueRunFiles(t, runFile, 3)
	started := make(chan string, 3)
	defer func(f func(context.Context, runner.Options) error) { runProjection = f }(runProjection)
	runProjection = func(ctx context.Context, opt runner.Options) error {
		started <- opt.RunFile
		<-ctx.Done()
		return ctx.Err()
	}
	var runs []map[string]any
	for _, f := range files {
		runs = append(runs, map[string]any{"path": f})
	}
	if rec := s.call("POST", "/api/run/queue", map[string]any{"runs": runs}); rec.Code != http.StatusOK {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	if got := <-started; got != files[0] {
		t.Fatalf("started %s first", got)
	}
	st := queueStatusOf(t, s)
	if !st.Running || st.Queue == nil || !st.Queue.Active || st.Queue.Current != files[0] || st.Queue.Done != 0 {
		t.Fatalf("while the first runs: %+v %+v", st, st.Queue)
	}
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusConflict {
		t.Errorf("a run during a queue: %d", rec.Code)
	}
	if rec := s.call("POST", "/api/run/queue", map[string]any{"runs": runs[:1]}); rec.Code != http.StatusConflict {
		t.Errorf("a queue during a queue: %d", rec.Code)
	}
	s.call("POST", "/api/run/stop", nil)
	waitRun(t, s)
	st = queueStatusOf(t, s)
	if len(started) != 0 {
		t.Errorf("a run after Stop: %s", <-started)
	}
	if st.Stopped == "" || st.Queue.Active || st.Queue.Done != 1 || len(st.Queue.Failed) != 0 {
		t.Errorf("after Stop: stopped %q, queue %+v", st.Stopped, st.Queue)
	}
}

// A run's manifest names which results an edited file makes out of date:
// a table edit is "1 of N lines" (and the company statements); the edit
// reverted (same bytes, new time) is up to date after one hash.
func TestFreshnessNamesResults(t *testing.T) {
	s, runFile, out := runServer(t)
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	last, _ := readRunFolder(out)
	model := filepath.Dir(runFile)
	_, inputs, err := readRunInputs(disk, filepath.Join(out, runInputsFile))
	if err != nil {
		t.Fatal(err)
	}
	var table string
	for _, in := range inputs {
		if in.role == "table" {
			table = in.path
			break
		}
	}
	if table == "" {
		t.Skip("the run reads no table")
	}
	raw, _ := os.ReadFile(table)
	os.WriteFile(table, append(slices.Clone(raw), "\n"...), 0o644)
	got := s.freshnessOf(disk, &last, model, s.version)
	if got.State != freshOutOfDate || !strings.Contains(got.Results, "1 of ") || !strings.Contains(got.Results, " line") {
		t.Fatalf("an edited table: %+v", got)
	}
	before := s.hashes.hashes
	os.WriteFile(table, raw, 0o644)
	os.Chtimes(table, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshUpToDate {
		t.Errorf("the edit reverted: %+v", got)
	}
	if n := s.hashes.hashes - before; n > 1 {
		t.Errorf("the reverted table was hashed %d times, want at most one", n)
	}
}
