package assumptions

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestMigratedDecrementsMatchOriginalReader(t *testing.T) {
	data, err := os.ReadFile("../testdata/select_ultimate_legacy_digests.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		want, file, ok := strings.Cut(line, " ")
		if !ok {
			t.Fatalf("missing original-reader digest for %q", file)
		}
		t.Run(file, func(t *testing.T) {
			path := filepath.Join("..", file)
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			meta, err := ReadTableMetadata(f)
			f.Close()
			if err != nil || meta.Name == "" || meta.Source == "" || meta.Units == "" || meta.Between == "" ||
				meta.PastLastRow == "" || meta.PastLastColumn == "" {
				t.Fatalf("incomplete table metadata %+v, %v", meta, err)
			}
			var tbl *SelectUltimateTable
			switch meta.Units {
			case yamlx.TableUnitPerThousand:
				tbl, err = LoadCOITableCSV(path)
			case yamlx.TableUnitMultiple:
				tbl, err = loadDecrementTable(path, "selection factors", yamlx.TableUnitMultiple, 1)
			default:
				tbl, err = LoadSelectUltimateCSV(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.New()
			mark := func(b bool) {
				if b {
					h.Write([]byte{1})
				} else {
					h.Write([]byte{0})
				}
			}
			put := func(x float64) {
				var b [8]byte
				binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
				h.Write(b[:])
			}
			for _, b := range tbl.Blocks() {
				for x := -1; x <= 121; x++ {
					for y := 0; y <= 121; y++ {
						put(b.Qx(x, y))
						q, err := b.QxStrict(x, y)
						mark(err == nil)
						put(q)
						mark(b.Ended(x, y))
					}
				}
			}
			if got := fmt.Sprintf("%x", h.Sum(nil)); got != want {
				t.Errorf("rate, issue age coverage, or terminal age changed: digest %s, want %s", got, want)
			}
		})
	}
}
