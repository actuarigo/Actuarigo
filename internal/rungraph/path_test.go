package rungraph

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestAnnualPathRoundTripAndCleanup(t *testing.T) {
	dir, id := t.TempDir(), "ebs/rm_entity/entity=company"
	path := []float64{1000, math.Nextafter(750, 1000), 0}
	if err := WriteOutput(dir, id, &NodeOutput{Path: path, Notes: []string{yamlx.UnvettedNote}}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPath(dir, id)
	if err != nil || !reflect.DeepEqual(got, path) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName(id), "path.csv")); err != nil {
		t.Fatal(err)
	}
	if err := WriteOutput(dir, id, &NodeOutput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPath(dir, id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale annual path survived: %v", err)
	}
	if _, err := ReadPath(dir, "../escape"); err == nil {
		t.Fatal("unsafe node accepted")
	}
	if err := WriteOutput(dir, id, &NodeOutput{Path: []float64{math.NaN()}}); err == nil {
		t.Fatal("nonfinite path accepted")
	}
}
