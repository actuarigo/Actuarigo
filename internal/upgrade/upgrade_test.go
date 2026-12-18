package upgrade

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// copyTestdata copies testdata/ and tables/ into a temp folder.
func copyTestdata(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"testdata", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return filepath.Join(dir, "testdata")
}

// load reads a file with its kind's loader (an old single asset file has
// none now: TD1c).
func load(t testing.TB, kind, path string) (any, error) {
	switch kind {
	case KindLiability:
		b, err := loadFixture(t, path)
		if err == nil {
			b.SourceSHA256, b.FormatVersion, b.Warnings = "", 0, nil
		}
		return b, err
	case KindReinsurance:
		return reinsurance.Load(path)
	case KindFinancials:
		return financials.LoadConfig(path)
	case KindSensitivities:
		return runner.LoadSensitivities(path)
	}
	return nil, nil
}

// Every fixture is at the current format version: upgrading it changes
// nothing.
func TestFixturesAreCurrent(t *testing.T) {
	td := copyTestdata(t)
	n := 0
	for _, pat := range []string{"*.yaml", "sens/*.yaml", "assets/*.yaml"} {
		m, _ := filepath.Glob(filepath.Join(td, pat))
		for _, p := range m {
			c, err := File(p, "")
			if err != nil {
				t.Errorf("%s: %v", p, err)
				continue
			}
			if c != nil {
				t.Errorf("%s needs an upgrade: %v", p, c.Made)
			}
			n++
		}
	}
	if n < 90 {
		t.Errorf("only %d fixtures", n)
	}
}

// zeroHashes clears every string field named like a SHA-256 in a loaded
// value: the upgraded file's bytes differ, so its hash does.
func zeroHashes(v any) {
	seen := map[uintptr]bool{}
	var walk func(r reflect.Value)
	walk = func(r reflect.Value) {
		switch r.Kind() {
		case reflect.Pointer:
			if r.IsNil() || seen[r.Pointer()] {
				return
			}
			seen[r.Pointer()] = true
			walk(r.Elem())
		case reflect.Struct:
			for i := 0; i < r.NumField(); i++ {
				f := r.Field(i)
				if strings.Contains(strings.ToUpper(r.Type().Field(i).Name), "SHA") && f.Kind() == reflect.String && f.CanSet() {
					f.SetString("")
					continue
				}
				walk(f)
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < r.Len(); i++ {
				walk(r.Index(i))
			}
		case reflect.Map:
			for _, k := range r.MapKeys() {
				walk(r.MapIndex(k))
			}
		}
	}
	walk(reflect.ValueOf(v))
}

// Every pre-upgrade fixture kept under testdata/v1 loads, in place of its
// upgraded twin, to the same result, with one warning per key it moves
// (liability assumptions); and upgrading it gives the twin's text.
func TestV1FixturesLoadLikeUpgraded(t *testing.T) {
	td := copyTestdata(t)
	var v1 []string
	err := filepath.Walk(filepath.Join(td, "v1"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Ext(p) == ".yaml" {
			v1 = append(v1, p)
		}
		return err
	})
	if err != nil || len(v1) < 50 {
		t.Fatalf("%d v1 fixtures (%v)", len(v1), err)
	}
	for _, old := range v1 {
		rel, _ := filepath.Rel(filepath.Join(td, "v1"), old)
		twin := filepath.Join(td, rel)
		oldText, _ := os.ReadFile(old)
		if kind, _ := KindOfFile(old); kind == KindAssets || kind == KindFinancials && HasLegacyAssets(oldText) {
			// An old single asset file, and financials naming one: only the
			// model's cross-file step moves them (assets_test.go), and their
			// twins were converted by it into the model's portfolio files
			// (TD1c), so the v1 copy is checked for its text only: upgrading
			// it alone leaves it as it is.
			if text, _, err := Text(oldText, kind); err != nil || string(text) != string(oldText) {
				t.Errorf("%s: upgrading the v1 copy alone changes it (%v)", rel, err)
			}
			continue
		}
		upgraded, err := os.ReadFile(twin)
		if err != nil {
			t.Errorf("%s: no upgraded twin: %v", rel, err)
			continue
		}
		kind, _ := KindOfFile(twin)
		want, errNew := load(t, kind, twin)
		if text, _, err := Text(oldText, kind); err != nil || string(text) != string(upgraded) {
			t.Errorf("%s: upgrading the v1 copy does not give the fixture (%v)", rel, err)
		}
		// The v1 text in the twin's place, so its paths resolve the same.
		if err := os.WriteFile(twin, oldText, 0o644); err != nil {
			t.Fatal(err)
		}
		got, errOld := load(t, kind, twin)
		os.WriteFile(twin, upgraded, 0o644)
		switch {
		case errOld != nil && errNew != nil:
			continue // a fixture that does not load alone
		case errOld != nil || errNew != nil:
			t.Errorf("%s: the v1 copy and the upgraded fixture load differently: %v / %v", rel, errOld, errNew)
			continue
		}
		if kind == KindLiability {
			b, _ := loadFixture(t, filepathJoinOld(twin, oldText, upgraded))
			os.WriteFile(twin, upgraded, 0o644)
			if b != nil {
				nMoves := strings.Count(movesMade(oldText), "->")
				deprecations := 0
				for _, w := range b.Warnings {
					if strings.Contains(w, "(actuarigo upgrade rewrites the file)") {
						deprecations++
					}
				}
				if deprecations < nMoves {
					t.Errorf("%s (v1): %d move warnings for %d moved keys: %q", rel, deprecations, nMoves, b.Warnings)
				}
			}
		}
		zeroHashes(want)
		zeroHashes(got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s: the v1 copy loads differently from the upgraded fixture", rel)
		}
	}
}

// movesMade lists the liability key moves a text's upgrade makes.
func movesMade(raw []byte) string {
	_, made, _ := yamlx.RewriteMoves(raw, assumptions.Moves)
	return strings.Join(made, "\n")
}

// filepathJoinOld writes the v1 text at path for one load and returns the
// path; the caller's next write restores the upgraded text.
func filepathJoinOld(path string, old, upgraded []byte) string {
	os.WriteFile(path, old, 0o644)
	return path
}

// A us_stat valuation-basis file is its own kind, at format version 1 with
// nothing to move: the upgrade leaves it as it is.
func TestValuationBasisKind(t *testing.T) {
	p := "../../testdata/us_stat/r1_basis.yaml"
	if k, err := KindOfFile(p); err != nil || k != KindValuationBasis {
		t.Fatalf("kind %q, %v", k, err)
	}
	if Current(KindValuationBasis) != 1 || Moves(KindValuationBasis) != nil {
		t.Fatal("the valuation-basis kind is at version 1 with no moves")
	}
	if c, err := File(p, ""); err != nil || c != nil {
		t.Fatalf("upgrade changed the file: %+v, %v", c, err)
	}
	if k := Kind([]byte("products: [spia]\n")); k == KindValuationBasis {
		t.Fatal("products without bands is not a valuation basis")
	}
}

// A valuation file is sniffed on its basis (or its closes or at_close)
// key, is versioned, and is current at 1 with no moves (EB2a).
func TestValuationKind(t *testing.T) {
	for _, raw := range []string{"basis: ebs\nentities: [re]\n", "closes: closes\n", "at_close: {2026-09-30: {ecr: 1}}\n"} {
		if got := Kind([]byte(raw)); got != KindValuation {
			t.Fatalf("Kind(%q) = %q, want %q", raw, got, KindValuation)
		}
	}
	if Current(KindValuation) != 1 || len(Moves(KindValuation)) != 0 || !slices.Contains(Versioned, KindValuation) {
		t.Errorf("current %d, moves %v, versioned %v", Current(KindValuation), Moves(KindValuation), slices.Contains(Versioned, KindValuation))
	}
	current := []byte("format_version: 1\nbasis: ebs\nhorizon_years: 40\n")
	out, made, err := Text(current, KindValuation)
	if err != nil || len(made) != 0 || string(out) != string(current) {
		t.Errorf("a current file changed: %q %v %v", out, made, err)
	}
}

func TestKindMarket(t *testing.T) {
	if k := Kind([]byte("valuation_date: 2026-09-30\ncurves: []\n")); k != KindMarket {
		t.Errorf("kind %q", k)
	}
	if Current(KindMarket) != 1 {
		t.Error("market snapshot is format version 1")
	}
}

// A regime plan (reporting/plan) is sniffed on its regime and steps keys,
// is versioned, and is current at 1 with no moves.
func TestRegimePlanKind(t *testing.T) {
	raw := []byte("regime: ebs\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n")
	if got := Kind(raw); got != KindRegimePlan {
		t.Fatalf("Kind = %q, want %q", got, KindRegimePlan)
	}
	if Current(KindRegimePlan) != 1 || len(Moves(KindRegimePlan)) != 0 || !slices.Contains(Versioned, KindRegimePlan) {
		t.Errorf("current %d, moves %v", Current(KindRegimePlan), Moves(KindRegimePlan))
	}
	current := []byte("format_version: 1\n" + string(raw))
	out, made, err := Text(current, KindRegimePlan)
	if err != nil || len(made) != 0 || string(out) != string(current) {
		t.Errorf("a current file changed: %q %v %v", out, made, err)
	}
}

// OT2d (VB01_11e QA): a close's period.yaml is its own kind (not the
// entities file its entities key would suggest). The upgrade writes
// format_version 2 on one whose history carries a re-opening's blobs (the
// keys version 2 added) and leaves one without them at 1; a signed
// close's period.yaml is never rewritten (its bytes are the close's hash).
func TestPeriodKind(t *testing.T) {
	const body = "format_version: 1\nvaluation_date: \"2026-03-31\"\nlabel: 2026 Q1\nprior: none\nbases: []\nentities: [co]\ninputs: {}\nengine: e\n"
	const history = "history:\n  - {reason: r, at: x, signed: abc, balances: 0123}\n"
	if k := Kind([]byte(body)); k != KindPeriod {
		t.Fatalf("kind %q", k)
	}
	if !slices.Contains(Versioned, KindPeriod) || Current(KindPeriod) != 2 {
		t.Fatal("the period kind is versioned, current at 2")
	}
	out, made, err := Text([]byte(body+history), KindPeriod)
	if err != nil || !strings.Contains(string(out), "format_version: 2\n") || len(made) != 1 {
		t.Errorf("re-opened close: %q %v %v", out, made, err)
	}
	out, made, err = Text([]byte(body), KindPeriod)
	if err != nil || string(out) != body || len(made) != 0 {
		t.Errorf("a close never re-opened changed: %q %v %v", out, made, err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "period.yaml")
	if err := os.WriteFile(p, []byte(body+history), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, err := File(p, ""); err != nil || c == nil || c.Kind != KindPeriod {
		t.Fatalf("open close: %+v %v", c, err)
	}
	if err := os.WriteFile(filepath.Join(dir, PeriodSignedFile), []byte("h\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, err := File(p, ""); err != nil || c != nil {
		t.Errorf("signed close rewritten: %+v %v", c, err)
	}
}
