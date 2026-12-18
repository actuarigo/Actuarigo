package gui

// IFRS 17's opening at the first close (IP2c §3, P8): drawn only while the
// valuation has no close yet or its first close is its only one and is not
// signed off (condFirstClose). "Contracts already in force" is the
// valuation file's ifrs17: opening (Start fresh, the blank, or Imported
// balances); "Opening balances file", on Imported balances only, is a file
// row (kind file) whose place is the first close's own opening balances
// input (period.Period.SetOpening, role opening_balances): the close
// stores the file itself, so it is set once the save's files are written,
// on the close as it stands, the first close made for it where there is
// none yet (as New close… makes one). Saving Start fresh takes a stored
// opening balances file off the close, so the run measures as the page
// says (the engine reads a close's imported openings whatever the choice).

import (
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

const (
	// condFirstClose: the valuation has no close, or one that is not
	// signed off.
	condFirstClose = "first_close"
	// vinCloseInput is an input the current close stores itself: Key its
	// role (period.RoleOpening).
	vinCloseInput = "close_input"
	// openingKey is the valuation file's opening choice.
	openingKey = "ifrs17.opening"
	// textStartFresh is the line beneath Start fresh (D1).
	textStartFresh = "No contractual service margin where a cohort is a liability, and no loss component."
)

// firstCloseOnly is condFirstClose.
func firstCloseOnly(_ *Server, vc *valuationCtx) bool {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return false
	}
	switch len(idx.Periods) {
	case 0:
		return true
	case 1:
		e := idx.Periods[0]
		return e.Signed == "" && e.Date == vc.date
	}
	return false
}

// currentClose is the valuation's close of the page's date, nil when it
// has none.
func (s *Server) currentClose(vc *valuationCtx) (*period.Folder, *period.Period) {
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil, nil
	}
	if !firstCloseDated(vc) {
		return f, nil
	}
	p, err := f.Get(vc.date)
	if err != nil {
		return f, nil
	}
	return f, p
}

// firstCloseDated: the valuation has a close of the page's date.
func firstCloseDated(vc *valuationCtx) bool {
	for _, d := range closeDates(vc) {
		if d == vc.date {
			return true
		}
	}
	return false
}

// closeInputOf is the file the close p stores for role, as it was named
// when stored ("" none).
func closeInputOf(p *period.Period, role string) string {
	if p == nil {
		return ""
	}
	in, err := p.Inputs()
	if err != nil {
		return ""
	}
	for _, r := range in {
		if r.Role == role {
			return r.File
		}
	}
	return ""
}

// setCloseOpening sets the current close's opening balances file ("" takes
// it off), making the first close where there is none and a file is given.
func (s *Server) setCloseOpening(vc *valuationCtx, path string) error {
	f, p := s.currentClose(vc)
	switch {
	case p != nil:
		if closeInputOf(p, period.RoleOpening) == path {
			return nil
		}
		return p.SetOpening(path)
	case path == "" || f == nil:
		return nil
	}
	_, err := f.New(period.Model{Projection: s.modelPath(), Opening: path}, vc.date, "none")
	return err
}

var closeInputPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		_, cur := p.s.currentClose(p.vc)
		return closeInputOf(cur, h.Key)
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		file, _ := raw.(string)
		p.s.fileRow(p.vc, h, file, r)
		// The close keeps its own copy: a stored file moved since is no red.
		if file != "" && r.Error != "" && !p.s.files().Exists(file) {
			r.Error, r.Small = "", h.Small
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		path, _ := v.(string)
		if path != "" {
			path = yamlx.Resolve(filepath.Dir(sv.vc.setup.File), path)
			said := sv.s.fileSaid(sv.vc, h, path)
			if said.Error != "" {
				sv.Refuse(in, said.Error, true)
				return nil
			}
			if said.Line != "" {
				sv.Refuse(in, said.Line, false)
				return nil
			}
		}
		vc := sv.vc
		sv.After(func() error { return sv.s.setCloseOpening(vc, path) })
		return nil
	},
}

// openingChoicePlace is "Contracts already in force": the valuation
// file's key, as any block key; Start fresh also takes the first close's
// opening balances file off.
var openingChoicePlace = valuationPlace{
	Read: blockPlace.Read,
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		if err := blockPlace.Save(sv, h, in, v); err != nil {
			return err
		}
		if c, _ := v.(string); c == "" || c == reporting.IFRS17OpeningBlank {
			vc := sv.vc
			sv.After(func() error {
				if _, p := sv.s.currentClose(vc); p != nil && closeInputOf(p, period.RoleOpening) != "" {
					return p.SetOpening("")
				}
				return nil
			})
		}
		return nil
	},
}

// openingFileCheck is the opening balances file row's check: the file read
// as the close reads it (period.ReadBalances); "" when it takes it.
func openingFileCheck(_ *Server, _ *valuationCtx, path string) string {
	if _, err := period.ReadBalances(path); err != nil {
		return strings.TrimSpace(strings.ReplaceAll(uiMessage(err).Text, path, filepath.Base(path)))
	}
	return ""
}
