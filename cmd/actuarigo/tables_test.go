package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// xl1bRun runs this test binary again as actuarigo with args (XL1B_ARGS
// set), in dir: its output and exit code.
func xl1bRun(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestXL1bCommand$", "-test.count=1")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "XL1B_ARGS="+strings.Join(args, "\x1f"))
	out, err := cmd.CombinedOutput()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(string(out), "PASS\n"), code // the test binary's own last line
}

// TestXL1bCommand is the command itself when XL1B_ARGS is set (the
// tests below run it); otherwise it does nothing.
func TestXL1bCommand(t *testing.T) {
	if a := os.Getenv("XL1B_ARGS"); a != "" {
		os.Args = append([]string{"actuarigo"}, strings.Split(a, "\x1f")...)
		main()
	}
}

// starterCopy is a copy of the starter model in a temporary folder, its
// projection file's path (relative to the returned folder) and the folder.
func starterCopy(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "starter")
	if err := os.CopyFS(model, os.DirFS(filepath.Join("..", "..", "examples", "starter", "model"))); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join("starter", "config", "projection.yaml")
}

// XL1b item 5: actuarigo table add on a copy of the starter model: one line
// per file, where it went or why it was refused; a taken name gets _2; a
// refused file exits non-zero (the others still added); -folder names a
// subfolder of tables/; a usage line without files.
func TestTableAddCLI(t *testing.T) {
	dir, proj := starterCopy(t)
	tables := filepath.Join(dir, "starter", "tables")
	os.MkdirAll(filepath.Join(dir, "in"), 0o755)
	os.WriteFile(filepath.Join(dir, "in", "budget.csv"), []byte("year,amount\n1,100\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "in", "notes.txt"), []byte("hello\n"), 0o644)

	out, code := xl1bRun(t, dir, "table", "add", "-model", proj, "in/budget.csv")
	if code != 0 || out != "budget.csv was added. (tables/budget.csv)\n" {
		t.Errorf("table add: %d %q", code, out)
	}
	if raw, _ := os.ReadFile(filepath.Join(tables, "budget.csv")); string(raw) != "year,amount\n1,100\n" {
		t.Errorf("the copy: %q", raw)
	}
	out, code = xl1bRun(t, dir, "table", "add", "-model", proj, "in/budget.csv")
	if code != 0 || out != "budget.csv is already in this model's tables folder: that copy is used. (tables/budget.csv)\n" {
		t.Errorf("the same file again: %d %q", code, out)
	}
	os.WriteFile(filepath.Join(dir, "in", "budget.csv"), []byte("year,amount\n1,200\n"), 0o644)
	out, code = xl1bRun(t, dir, "table", "add", "-model", proj, "-folder", "lapse/vm20", "in/notes.txt", "in/budget.csv")
	want := "notes.txt was not added: it is not a CSV file.\nbudget.csv was added. (tables/lapse/vm20/budget.csv)\nactuarigo: 1 of 2 files were not added\n"
	if code != 1 || out != want {
		t.Errorf("a refused file: %d %q, want %q", code, out, want)
	}
	out, code = xl1bRun(t, dir, "table", "add", "-model", proj, "in/budget.csv")
	if code != 0 || out != "budget.csv was added as budget_2.csv: the model already has a different budget.csv. (tables/budget_2.csv)\n" {
		t.Errorf("a taken name: %d %q", code, out)
	}
	if raw, _ := os.ReadFile(filepath.Join(tables, "budget.csv")); string(raw) != "year,amount\n1,100\n" {
		t.Errorf("the model's budget.csv was overwritten: %q", raw)
	}
	if out, code = xl1bRun(t, dir, "table", "add", "-model", proj); code != 1 || !strings.Contains(out, tableUsage) {
		t.Errorf("no files: %d %q", code, out)
	}
	if out, code = xl1bRun(t, dir, "table", "add", "-model", "nowhere.yaml", "in/budget.csv"); code != 1 || !strings.Contains(out, "cannot be found") {
		t.Errorf("no model: %d %q", code, out)
	}
}

// XL1b item 5: actuarigo library list prints one line per shipped table
// (path, name, kind, for), and with -model whether the model has it and
// whether its copy is the shipped bytes; actuarigo library use copies one
// in by its path as list prints it and prints the link, then says the model
// has it, or its own version, never overwriting.
func TestLibraryCLI(t *testing.T) {
	dir, proj := starterCopy(t)
	const vbt = "USA_Mortality/2015_vbt_anb.csv"
	out, code := xl1bRun(t, dir, "library", "list")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if code != 0 || len(lines) != 25 || !strings.HasPrefix(lines[0], "Path") || strings.Contains(lines[0], "In this model") {
		t.Fatalf("library list: %d\n%s", code, out)
	}
	row := func(out string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, vbt+" ") {
				return strings.Join(strings.Fields(l), " ")
			}
		}
		t.Fatalf("no %s in\n%s", vbt, out)
		return ""
	}
	if r := row(out); r != vbt+" 2015 VBT, age nearest birthday Mortality life" {
		t.Errorf("the 2015 VBT's line %q", r)
	}
	out, _ = xl1bRun(t, dir, "library", "list", "-model", proj)
	if r := row(out); !strings.HasSuffix(r, " life no") {
		t.Errorf("not in the model: %q", r)
	}

	out, code = xl1bRun(t, dir, "library", "use", "-model", proj, vbt)
	if code != 0 || out != "Copied 2015 VBT, age nearest birthday into this model's tables folder. (tables/"+vbt+")\n" {
		t.Errorf("library use: %d %q", code, out)
	}
	copyAt := filepath.Join(dir, "starter", "tables", filepath.FromSlash(vbt))
	if _, err := os.Stat(copyAt); err != nil {
		t.Fatal(err)
	}
	out, _ = xl1bRun(t, dir, "library", "list", "-model", proj)
	if r := row(out); !strings.HasSuffix(r, " life yes, the shipped table") {
		t.Errorf("in the model: %q", r)
	}
	if out, code = xl1bRun(t, dir, "library", "use", "-model", proj, vbt); code != 0 || !strings.HasPrefix(out, "This model already has 2015 VBT, age nearest birthday") {
		t.Errorf("used again: %d %q", code, out)
	}
	os.WriteFile(copyAt, []byte("attained_age,rate\n0,0.1\n"), 0o644)
	if out, code = xl1bRun(t, dir, "library", "use", "-model", proj, vbt); code != 0 || !strings.HasPrefix(out, "This model has its own version of 2015 VBT") {
		t.Errorf("over its own version: %d %q", code, out)
	}
	if raw, _ := os.ReadFile(copyAt); string(raw) != "attained_age,rate\n0,0.1\n" {
		t.Error("the model's own version was overwritten")
	}
	out, _ = xl1bRun(t, dir, "library", "list", "-model", proj)
	if r := row(out); !strings.HasSuffix(r, " life yes, its own version") {
		t.Errorf("its own version: %q", r)
	}
	if out, code = xl1bRun(t, dir, "library", "use", "-model", proj, "USA_Mortality/nothing.csv"); code != 1 || !strings.Contains(out, "the library has no table USA_Mortality/nothing.csv") {
		t.Errorf("not a library table: %d %q", code, out)
	}
	if out, code = xl1bRun(t, dir, "library", "use", vbt); code != 1 || !strings.Contains(out, libraryUsage) {
		t.Errorf("use without -model: %d %q", code, out)
	}
	if out, code = xl1bRun(t, dir, "library"); code != 1 || !strings.Contains(out, libraryUsage) {
		t.Errorf("no verb: %d %q", code, out)
	}
}
