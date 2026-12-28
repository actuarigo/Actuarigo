package gui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/projection"
)

// reportingWordsCache keeps the plans' labels while the plan files are
// unchanged (the period page reads several routes on every tick).
var reportingWordsCache struct {
	sync.Mutex
	key   string
	words *reportingWords
}

// reportingWordsOf are the labels of the bases of the open model's
// valuation named name (reportingName); nil (the model's keys only) when
// the valuation, its file or a plan cannot be read.
func (s *Server) reportingWordsOf(name string) *reportingWords {
	st, err := valuationModelSettings(s.modelPath())
	if err != nil || !st.ReportingOn() {
		return nil
	}
	setup, err := valuationSetup(&st, name)
	if err != nil {
		return nil
	}
	var key strings.Builder
	// The valuation file names the exclusion test groups (US4).
	if fi, err := s.files().Stat(setup.File); err == nil {
		fmt.Fprintf(&key, "%s@%d/%d;", setup.File, fi.ModTime().UnixNano(), fi.Size())
	}
	for _, b := range setup.Bases {
		file := filepath.Join(b, "plan.yaml")
		key.WriteString(file)
		if fi, err := s.files().Stat(file); err == nil {
			fmt.Fprintf(&key, "@%d/%d;", fi.ModTime().UnixNano(), fi.Size())
		}
	}
	// The model's own members' names (memberLead).
	for _, l := range st.Lines {
		fmt.Fprintf(&key, "line %s;", l.Name)
	}
	if st.Structure != nil {
		for _, b := range st.Structure.Blocks {
			fmt.Fprintf(&key, "block %s;", b.Name)
		}
		for _, e := range st.Structure.Entities {
			fmt.Fprintf(&key, "entity %s=%s;", e.Name, e.Label)
		}
	}
	c := &reportingWordsCache
	c.Lock()
	defer c.Unlock()
	if c.words != nil && c.key == key.String() {
		return c.words
	}
	plans, err := s.reportingPlans(setup)
	if err != nil {
		return nil
	}
	w := newReportingWords(plans)
	w.setModel(&st)
	for _, ch := range setup.USStat.Chapters {
		for _, g := range ch.ExclusionGroups {
			w.elected = append(w.elected, g.Name)
		}
	}
	c.key, c.words = key.String(), w
	return c.words
}

// plainError is err with its message in plain words, keeping its status.
func (w *reportingWords) plainError(err error) error {
	if err == nil {
		return nil
	}
	var taken nameTakenError
	if errors.As(err, &taken) {
		return err
	}
	text := w.plain(err.Error())
	if text == err.Error() {
		return err
	}
	if he, ok := err.(httpError); ok {
		return httpError{he.code, plainErr{text, err}}
	}
	return plainErr{text, err}
}

// plainErr is an error read in plain words; Unwrap keeps the engine's.
type plainErr struct {
	text string
	err  error
}

func (e plainErr) Error() string { return e.text }
func (e plainErr) Unwrap() error { return e.err }

// structureEntities are the model's entity names (none without a
// structure).
func structureEntities(st *projection.Structure) []string {
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.Entities))
	for _, e := range st.Entities {
		out = append(out, e.Name)
	}
	return out
}
