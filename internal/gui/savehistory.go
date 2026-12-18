package gui

// A save that puts a file back to what it was earlier in this session
// writes it as it was then, byte for byte: rules entered, saved and then
// removed again, a source picked and picked back, leave the file's own
// spelling, layout and comments, not the GUI's way of writing the keys it
// rewrote on the way. The texts are kept in memory only (a new session
// starts from the files as they are).

import (
	"bytes"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// maxEarlier is how many earlier texts of one file a session keeps.
const maxEarlier = 16

// earlierText records before (the file as the save found it) among the
// texts this session has seen of path, and gives the earliest of them
// that says the same as text (the file the save would write), or text
// when none does.
func (s *Server) earlierText(req docReq, before, text []byte) []byte {
	if s.noEarlier {
		return text
	}
	s.earlierMu.Lock()
	defer s.earlierMu.Unlock()
	if s.earlier == nil {
		s.earlier = map[string][][]byte{}
	}
	h := s.earlier[req.Path]
	// Changed outside the app since this session last wrote it (edited in
	// a text editor): what the session remembers of it is dropped.
	if last, ok := s.lastText[req.Path]; ok && !bytes.Equal(last, before) {
		h = nil
	}
	if len(h) == 0 || !bytes.Equal(h[len(h)-1], before) {
		h = append(h, bytes.Clone(before))
		if len(h) > maxEarlier {
			// The first (the file as the session first saved it) is kept.
			h = append(h[:1], h[2:]...)
		}
		s.earlier[req.Path] = h
	}
	if bytes.Equal(text, before) {
		return text
	}
	for _, t := range h {
		if bytes.Equal(t, text) {
			return text
		}
		if sameDocument(t, text) {
			return bytes.Clone(t)
		}
	}
	return text
}

// sameDocument reports whether two texts of a file say exactly the same:
// the same YAML once parsed (comments, spelling, layout and key order
// aside), in the same format. Nothing else is read as the same: a key
// written at its default and the key left out are different texts (the
// loader may read them differently).
func sameDocument(a, b []byte) bool {
	// (An earlier text in an older format is never written back: a save
	// writes the current one.)
	if va, err := yamlx.Version(a); err != nil {
		return false
	} else if vb, err := yamlx.Version(b); err != nil || va != vb {
		return false
	}
	pa, ok := parsedYAML(a)
	if !ok {
		return false
	}
	pb, ok := parsedYAML(b)
	return ok && sameValue(pa, pb)
}

// parsedYAML is a text's YAML as plain values, through JSON.
func parsedYAML(text []byte) (any, bool) {
	var v any
	if yaml.Unmarshal(text, &v) != nil {
		return nil, false
	}
	return jsonRound(plain(v)), true
}

// wrote records the text a save left a file at (earlierText's check for a
// change made outside the app).
func (s *Server) wrote(path string, text []byte) {
	if s.noEarlier {
		return
	}
	s.earlierMu.Lock()
	defer s.earlierMu.Unlock()
	if s.lastText == nil {
		s.lastText = map[string][]byte{}
	}
	s.lastText[path] = bytes.Clone(text)
}

// firstOwn is the file's own YAML as this session first found it on disk
// at a save (the file as the page opened it, or as last read after a
// change outside the app): the earliest text remembered, else raw, the
// file now. With the memory off, or after a restart, it is the file now,
// so a key the file holds now is never taken for one the session made.
func (s *Server) firstOwn(path string, raw []byte) map[string]any {
	text := raw
	if !s.noEarlier {
		s.earlierMu.Lock()
		h := s.earlier[path]
		last, seen := s.lastText[path]
		if len(h) > 0 && (!seen || bytes.Equal(last, raw)) {
			text = h[0]
		}
		s.earlierMu.Unlock()
	}
	var own map[string]any
	if yaml.Unmarshal(text, &own) != nil || own == nil {
		own = map[string]any{}
	}
	yamlx.MoveMap(own, assumptions.UpgradeMoves)
	return own
}

// firstState is docResp.First.
type firstState struct {
	Own []string `json:"own"`
}
