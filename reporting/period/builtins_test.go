package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
)

// builtinPlan is the snapshot's copy of the built-in plan file, read from
// the store by its input.
func builtinPlan(t *testing.T, p *Period) string {
	t.Helper()
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range in {
		if name, dir, ok := regimes.In(r.File); ok && name == "ebs" && r.File == filepath.Join(dir, "plan.yaml") {
			rc, err := p.f.st.Open(r.Hash)
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			var b strings.Builder
			buf := make([]byte, 4096)
			for {
				n, err := rc.Read(buf)
				b.Write(buf[:n])
				if err != nil {
					break
				}
			}
			return b.String()
		}
	}
	t.Fatalf("no built-in plan among the inputs: %+v", in)
	return ""
}

// EB1a, P1: a signed close keeps the steps it was signed on, whatever the
// program now carries; a new close takes the program's; an open close
// created before the change re-runs on the new files and says so once.
// The program's files are swapped by the test hook (a second embed whose
// plan differs from the first by one comment byte).
func TestBuiltinFilesFollowTheProgram(t *testing.T) {
	first := fstest.MapFS{"ebs/plan.yaml": {Data: []byte("# a\n" + testPlan)}}
	second := fstest.MapFS{"ebs/plan.yaml": {Data: []byte("# b\n" + testPlan)}}
	restore := regimes.Swap(first)
	defer func() { restore() }()
	m, _ := fixture(t, testPlan)
	dir := filepath.Dir(m.Projection)
	if err := os.RemoveAll(filepath.Join(dir, "regimes")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "reporting.yaml"), "format_version: 1\nbasis: ebs\nhorizon_years: 10\ncloses: periods\n")
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting.yaml"), "v")
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, m)
	ctx := context.Background()
	signed, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if run, err := signed.Run(ctx); err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("%+v %v", run, err)
	}
	want := total(t, signed.Dir)
	if err := signed.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "regimes")); !os.IsNotExist(err) {
		t.Fatalf("a close wrote the built-in into the model's folder: %v", err)
	}
	moveDate := func(date string) {
		raw, err := os.ReadFile(m.Projection)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, old := range []string{"2026-01-31", "2026-02-28"} {
			text = strings.Replace(text, "valuation_date: "+old, "valuation_date: "+date, 1)
		}
		write(t, m.Projection, text)
	}
	moveDate("2026-02-28")
	open1, err := f.New(m, "2026-02-28", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open1.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(builtinPlan(t, open1), "# a\n") {
		t.Fatal("the open close did not take the program's files")
	}
	// The same files at another store path (the model or its store moved)
	// are not an update (kickback 1).
	in, err := open1.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	moved := 0
	for i, r := range in {
		if _, dir, ok := regimes.In(r.File); ok {
			rel, _ := filepath.Rel(filepath.Dir(filepath.Dir(filepath.Dir(dir))), r.File)
			in[i].File = filepath.Join(t.TempDir(), "moved", "store", rel)
			moved++
		}
	}
	if moved == 0 {
		t.Fatal("no built-in inputs")
	}
	if _, lines, err := open1.takeBuiltins(in); err != nil || len(lines) != 0 {
		t.Fatalf("a moved store reads as an update: %v %v", lines, err)
	}

	restore()
	restore = regimes.Swap(second)
	got, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(builtinPlan(t, got), "# a\n") {
		t.Fatal("the signed close's snapshot changed")
	}
	verified, err := f.Verify(ctx, "2026-01-31")
	if err != nil || len(verified.Differ) != 0 {
		t.Fatalf("the signed close does not reproduce on its own steps: %+v %v", verified, err)
	}
	if total(t, got.Dir) != want {
		t.Fatal("signed result moved")
	}

	if _, err := open1.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(builtinPlan(t, open1), "# b\n") {
		t.Fatal("the open close kept the old steps")
	}
	line := "The EBS calculation was updated with the program since this close last ran."
	req, err := os.ReadFile(filepath.Join(open1.Dir, RequirementsFile))
	if err != nil || strings.Count(string(req), line) != 1 {
		t.Fatalf("no update line: %s %v", req, err)
	}
	if _, err := open1.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if req, _ := os.ReadFile(filepath.Join(open1.Dir, RequirementsFile)); strings.Contains(string(req), line) {
		t.Fatal("the update line repeated on a run with nothing new")
	}

	if err := open1.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	moveDate("2026-03-31")
	fresh, err := f.New(m, "2026-03-31", "2026-02-28")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(builtinPlan(t, fresh), "# b\n") {
		t.Fatal("a new close did not take the program's files")
	}
}
