package plan

import (
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The vetting statuses a plan may declare (vetting: {status: …}).
const (
	VettingUnvetted = "unvetted"
	VettingVetted   = "vetted"
)

// DefaultVettingNote is the notice of a plan that declares no note of its
// own: the one unvetted sentence (yamlx.UnvettedNote). A plan's own note
// adds a fact about its basis after it.
const DefaultVettingNote = yamlx.UnvettedNote

// Vetting is a plan's declared vetting status and the note said while it is
// not vetted. status: vetted is set by hand once the basis is signed off.
type Vetting struct {
	Status string `yaml:"status"`
	Note   string `yaml:"note"`
}

// Notice is the plan's unvetted notice, from its declared vetting: key. Every
// plan whose status is not vetted has one: DefaultVettingNote, followed by
// the plan's own note, a fact about its basis, as a sentence of its own;
// consumers never hard-code a regime or supply their own assurance status.
func (p *Plan) Notice() (bool, string) {
	if p.Vetting.Status == VettingVetted {
		return false, ""
	}
	if note := strings.TrimSpace(p.Vetting.Note); note != "" {
		return true, DefaultVettingNote + " " + note
	}
	return true, DefaultVettingNote
}
