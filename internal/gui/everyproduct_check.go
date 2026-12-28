package gui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// creditingKeys are the keys of the crediting blocks an every-product page
// draws: a save of theirs the run would stop on is refused (ACT-171).
var creditingKeys = []string{
	"account_value.crediting",
	"interest_sensitive_whole_life.accumulation_rate",
	"interest_sensitive_whole_life.guaranteed_rate",
}

// everyProductStops is what an every-product file just saved (before: as it
// was; nil: a new file) does to the current projection's run, merged over
// each product it loads (runner.AllLinesStops). The file on its own can be
// right (saveCheck) and still leave a product that does not load. refuse are
// the reasons a crediting change of this save brings; said are the others,
// for a file that is kept (a setting no product run takes, which the run
// stops on, among them): the page says them once. A file whose crediting
// already stopped the run is kept too, so it can be repaired. Both are nil
// for any other document, and for a file the run does not read. unchecked is
// why products could not be checked, the projection itself not loading.
func (s *Server) everyProductStops(req docReq, before []byte) (refuse, said []error, unchecked error) {
	if req.Kind != docLiability || !req.AllLines {
		return nil, nil, nil
	}
	rf, err := loadRunFileOrDefault(s.prefs.RunFile)
	if err != nil || rf.Sensitivities == "" {
		return nil, nil, nil
	}
	o := rf.Options(s.prefs.RunFile)
	untaken := map[string]bool{}
	stops, unchecked := runner.AllLinesStops(o, req.Path, req.Path, creditingKeys)
	for _, x := range stops {
		if x.Untaken != "" {
			// Kept: a projection that runs a product taking it can use it.
			if k := fieldOf(x.Untaken); !untaken[k] {
				untaken[k] = true
				said = append(said, fmt.Errorf("No product in this projection's run takes the setting %s", k))
			}
			continue
		}
		e := fmt.Errorf("Product %s: %w", x.Line, x.Err)
		if x.FromKeys && !req.Draft {
			refuse = append(refuse, e)
		} else {
			said = append(said, e)
		}
	}
	if len(refuse) > 0 && before != nil && s.creditingStopped(o, req.Path, before) {
		return nil, append(refuse, said...), unchecked
	}
	return refuse, said, unchecked
}

// fieldOf is the field a key of a file belongs to (a block's part: the
// block), or the key itself when no field has it.
func fieldOf(key string) string {
	for k := key; k != ""; {
		if _, ok := fieldByKey(k); ok {
			return k
		}
		k = k[:max(strings.LastIndexByte(k, '.'), 0)]
	}
	return key
}

// creditingStopped reports whether the every-product file at path, its text
// before, already stopped the run o by its crediting. The text is read from
// a copy beside the file, as checkBlankRules reads one.
func (s *Server) creditingStopped(o runner.Options, path string, before []byte) bool {
	files := s.files()
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".check")
	if err := files.Write(tmp, before); err != nil {
		return false
	}
	defer files.Remove(tmp)
	stops, _ := runner.AllLinesStops(o, path, tmp, creditingKeys)
	for _, x := range stops {
		if x.FromKeys {
			return true
		}
	}
	return false
}
