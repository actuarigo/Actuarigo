package parquetcache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
)

func TestFlagSpellingsWithoutCodeTable(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "flags.csv")
	spellings := []string{"yes", "1", "y", "TRUE", "True", "YES", "no", "0", "n", "FALSE", "False", "NO"}
	writeSource(t, source, "flag\n"+strings.Join(spellings, "\n")+"\n")
	r, err := FromCSV(source, layout.CSVSpec{Header: true}, []CSVColumn{{Name: "flag", Kind: layout.Switch}})
	if err != nil {
		t.Fatal(err)
	}
	out := build(t, filepath.Join(dir, "cache"), r)
	_, rows := readParquet(t, out.Path)
	if len(rows) != len(spellings) {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if row[0].Boolean() != (i < 6) {
			t.Errorf("%q: %v", spellings[i], row)
		}
	}
}

type trackedSource struct {
	*strings.Reader
	bytes         int
	seeks         int
	replaceOnSeek string
}

func (s *trackedSource) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	s.bytes += n
	return n, err
}
func (s *trackedSource) Seek(offset int64, whence int) (int64, error) {
	s.seeks++
	if s.replaceOnSeek != "" {
		s.Reader = strings.NewReader(s.replaceOnSeek)
		s.replaceOnSeek = ""
	}
	return s.Reader.Seek(offset, whence)
}

func TestHitsReadOnceAndDoNotWriteTemporaryFiles(t *testing.T) {
	for _, bad := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[bad], func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "cache")
			r, err := FromCSV("unused.csv", layout.CSVSpec{Header: true}, []CSVColumn{{Name: "value", Kind: layout.Number}})
			if err != nil {
				t.Fatal(err)
			}
			body := "value\n1\n"
			if bad {
				body = "value\ninvalid\n"
			}
			first := &trackedSource{Reader: strings.NewReader(body)}
			_, firstErr := buildFrom(context.Background(), root, r, first)
			if bad != (firstErr != nil) {
				t.Fatal(firstErr)
			}
			if first.bytes != 2*len(body) || first.seeks != 1 {
				t.Fatalf("miss: %d bytes, %d seeks", first.bytes, first.seeks)
			}
			if err := os.RemoveAll(filepath.Join(root, "tmp")); err != nil {
				t.Fatal(err)
			}
			second := &trackedSource{Reader: strings.NewReader(body)}
			result, secondErr := buildFrom(context.Background(), root, r, second)
			var failure *ConversionError
			if bad {
				if !errors.As(secondErr, &failure) || !failure.Remembered {
					t.Fatal(secondErr)
				}
			} else if secondErr != nil || !result.Cached {
				t.Fatalf("hit: %+v, %v", result, secondErr)
			}
			if second.bytes != len(body) || second.seeks != 0 {
				t.Fatalf("hit: %d bytes, %d seeks", second.bytes, second.seeks)
			}
			if _, err := os.Stat(filepath.Join(root, "tmp")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("cache hit touched tmp: %v", err)
			}
			// A changed input retries even when its previous key failed.
			changed := &trackedSource{Reader: strings.NewReader("value\n2\n")}
			if result, err := buildFrom(context.Background(), root, r, changed); err != nil || result.Cached {
				t.Fatalf("changed: %+v, %v", result, err)
			}
		})
	}
}

func TestSourceChangedBetweenPassesDoesNotPublish(t *testing.T) {
	for _, changed := range []string{"value\n2\n", "value\nbad\n"} {
		root := filepath.Join(t.TempDir(), "cache")
		r, err := FromCSV("unused.csv", layout.CSVSpec{Header: true}, []CSVColumn{{Name: "value", Kind: layout.Number}})
		if err != nil {
			t.Fatal(err)
		}
		source := &trackedSource{Reader: strings.NewReader("value\n1\n"), replaceOnSeek: changed}
		if _, err := buildFrom(context.Background(), root, r, source); err == nil || !strings.Contains(err.Error(), "source changed") {
			t.Fatal(err)
		}
		assertNoArtifacts(t, root)
	}
}

func TestDateAcceptanceRuleIsHashedWithoutLayoutSourceHash(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "dates.csv")
	writeSource(t, source, "date\n2026-11-05\n")
	flexible := testLayout(t, "name: dates\nfile: {type: delimited, header: true}\nfields:\n  date: {column: date}\n")
	strict := testLayout(t, "name: dates\nfile: {type: delimited, header: true}\nfields:\n  date: {column: date, date_format: YYYY-MM-DD}\n")
	flexible.SourceSHA256, strict.SourceSHA256 = "", ""
	a, b := request(t, source, flexible, nil), request(t, source, strict, nil)
	if bytes.Equal(a.recipe, b.recipe) {
		t.Fatal("date acceptance rule is absent from recipe")
	}
	root := filepath.Join(dir, "cache")
	if build(t, root, a).Key == build(t, root, b).Key {
		t.Fatal("date acceptance change reused cache")
	}
	writeSource(t, source, "date\n2026/11/05\n")
	build(t, root, a)
	if _, err := Build(context.Background(), root, b); err == nil {
		t.Fatal("strict layout accepted slash date")
	}
}

func TestEffectiveLayoutEditRetriesRememberedFailure(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "input.csv")
	writeSource(t, source, "value\nbad\n")
	l := testLayout(t, "name: amount\nfile: {type: delimited, header: true}\nfields:\n  amount: {column: value}\n")
	root := filepath.Join(dir, "cache")
	r := request(t, source, l, nil)
	if _, err := Build(context.Background(), root, r); err == nil {
		t.Fatal("invalid number accepted")
	}
	if _, err := Build(context.Background(), root, r); err == nil {
		t.Fatal("failed input was not remembered")
	}
	l.SetConstant("amount", "2")
	updated := build(t, root, request(t, source, l, nil))
	_, rows := readParquet(t, updated.Path)
	if updated.Cached || rows[0][0].Double() != 2 {
		t.Fatalf("layout edit did not retry: %+v %v", updated, rows)
	}
}

func TestRememberedFailureSuppressesDuplicateWarnings(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "bad.csv")
	writeSource(t, source, "value\ninvalid\n")
	r, err := FromCSV(source, layout.CSVSpec{Header: true}, []CSVColumn{{Name: "value", Kind: layout.Number}})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(oldLogger)
	root := filepath.Join(dir, "cache")
	for i := 0; i < 2; i++ {
		// Separate services demonstrate that failure records survive restart.
		s, err := New(context.Background(), root, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		j, err := s.Schedule("inforce", r)
		if err != nil {
			t.Fatal(err)
		}
		_, jobErr := waitResult(t, j)
		s.Close()
		var failure *ConversionError
		if !errors.As(jobErr, &failure) || failure.Remembered != (i == 1) {
			t.Fatalf("attempt %d: %v", i, jobErr)
		}
	}
	if got := strings.Count(logs.String(), "Parquet cache conversion failed"); got != 1 {
		t.Fatalf("%d warnings: %s", got, logs.String())
	}
}

func TestStartupSweepsOnlyOldTemporaryFiles(t *testing.T) {
	root := t.TempDir()
	tmp := filepath.Join(root, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * TempMaxAge)
	for _, name := range []string{"source-old", "old.tmp", "keep.txt", "source-recent"} {
		path := filepath.Join(tmp, name)
		writeSource(t, path, "temporary contents")
		if name != "source-recent" {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(tmp, "directory.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	writeSource(t, outside, "preserve")
	link := filepath.Join(tmp, "link.tmp")
	linkSupported := os.Symlink(outside, link) == nil
	s, err := New(context.Background(), root, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.Schedule("startup-barrier", csvRequest(t, filepath.Join(root, "missing.csv")))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = waitResult(t, j)
	s.Close()
	for _, name := range []string{"source-old", "old.tmp"} {
		if _, err := os.Stat(filepath.Join(tmp, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v", name, err)
		}
	}
	preserved := []string{filepath.Join(tmp, "source-recent"), filepath.Join(tmp, "keep.txt"), filepath.Join(tmp, "directory.tmp"), outside}
	if linkSupported {
		preserved = append(preserved, link)
	}
	for _, path := range preserved {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("should preserve %s: %v", path, err)
		}
	}
}

// Ensure the test reader implements the same streaming interface as Build's file.
var _ io.ReadSeeker = (*trackedSource)(nil)
