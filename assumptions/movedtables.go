package assumptions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// movedTables names the folder each shipped table moved to when tables/ was
// split by country and kind (October 2026). A model written before then still
// names tables/<file>.
var movedTables = map[string]string{
	"1980_cso_ultimate_alb.csv":  "USA_Mortality",
	"2012_iam_period_anb.csv":    "USA_Mortality",
	"2015_preneed_basic_alb.csv": "USA_Mortality",
	"2015_vbt_anb.csv":           "USA_Mortality",
	"2017_cso_loaded_anb.csv":    "USA_Mortality",
	"ssa_2023_period_alb.csv":    "USA_Mortality",
	"scale_g2_anb.csv":           "USA_Improvements",
}

// openTableOf opens the table the file at base names (file, relative to
// base). When it is missing and a file of its name is beside base, where a
// table named in a file base extends was looked for before (ACT-483), the
// error says so.
func openTableOf(base, file string) (*os.File, error) {
	path := yamlx.Rel(base, file)
	f, err := openTable(path)
	if fe := (*yamlx.FileError)(nil); errors.As(err, &fe) && fe.Hint == "" && errors.Is(err, fs.ErrNotExist) {
		beside := yamlx.Rel(base, filepath.Base(path))
		if _, serr := os.Stat(beside); serr == nil && beside != filepath.Clean(path) {
			fe.Hint = "a file of that name is at " + beside + ": a table is looked for next to the file that names it"
		}
	}
	return f, err
}

// openTable opens a table file. When it is missing and the path names a
// shipped table at its old place (a tables folder's top), the error says
// where the table moved; nothing is read from the old path.
func openTable(path string) (*os.File, error) {
	f, err := yamlx.Open(path)
	if err != nil && errors.Is(err, fs.ErrNotExist) && filepath.Base(filepath.Dir(path)) == "tables" {
		if dir, ok := movedTables[filepath.Base(path)]; ok {
			if fe := (*yamlx.FileError)(nil); errors.As(err, &fe) {
				fe.Hint = fmt.Sprintf("moved to tables/%s/ in October 2026", dir)
				return nil, fe
			}
			return nil, fmt.Errorf("%w (moved to tables/%s/ in October 2026)", err, dir)
		}
	}
	return f, err
}
