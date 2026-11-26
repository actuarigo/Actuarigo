package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The new document path, writing a file whole (rewrite), reproduces the
// Phase 0 emitter reference (testdata/gui_emitted) for the kinds that had
// an emitter: liability assumptions and sensitivities files.
func TestEmitterReproducesReference(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	for name, f := range referenceFixtures(t) {
		if f[1] != "liability" && f[1] != "sensitivities" {
			continue
		}
		golden, err := os.ReadFile(filepath.Join(testdataDir, "gui_emitted", name+".yaml"))
		if err != nil {
			continue // a fixture today's page cannot save (NAME.error)
		}
		rel, _ := filepath.Rel(testdataDir, f[0])
		p := filepath.Join(td, rel)
		kind := docLiability
		if f[1] == "sensitivities" {
			kind = docSensitivities
		}
		d := apiGetDoc(t, s, kind, p, "")
		req := reqFrom(d, "")
		req.Rewrite = true
		text, mode, err := s.emitDoc(req)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if name == "sensitivities_nb" {
			// Today's emitter writes a sales plan override as "" (it loses
			// it); the new one keeps it.
			golden = bytes.Replace(golden, []byte(`preneed_nb: ""`), []byte(`preneed_nb: {new_business: nb_preneed_down_20.yaml}`), 1)
			golden = bytes.Replace(golden, []byte(`term_re_nb: ""`), []byte(`term_re_nb: {new_business: nb_term_down_20.yaml}`), 1)
			golden = bytes.Replace(golden, []byte(`fda_3_nb: ""`), []byte(`fda_3_nb: {new_business: nb_fda_down_20.yaml}`), 1)
		}
		if mode != "rewritten" || !bytes.Equal(text, golden) {
			t.Errorf("%s (%s): the new emitter differs from the reference:\n%s", name, mode, firstDiff(golden, text))
		}
	}
	_ = strings.TrimSpace
}
