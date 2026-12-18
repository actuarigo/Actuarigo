package period

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// RequirementEntry preserves source identity beside the unchanged human text.
// Old periods without this optional metadata stay readable and unlinked.
type RequirementEntry struct {
	Category    string   `yaml:"category" json:"category"`
	Text        string   `yaml:"text" json:"text"`
	Consequence string   `yaml:"consequence" json:"consequence"`
	Basis       string   `yaml:"basis,omitempty" json:"basis,omitempty"`
	Kind        string   `yaml:"kind,omitempty" json:"kind,omitempty"`
	Ref         string   `yaml:"ref,omitempty" json:"ref,omitempty"`
	Member      string   `yaml:"member,omitempty" json:"member,omitempty"`
	Source      string   `yaml:"source,omitempty" json:"source,omitempty"`
	File        string   `yaml:"file,omitempty" json:"file,omitempty"`
	Nodes       []string `yaml:"nodes,omitempty" json:"nodes,omitempty"`
	// Plain: the line is already in the pages' words (an IFRS 17 close's
	// one line when it formed no cohorts), said as written.
	Plain bool `yaml:"plain,omitempty" json:"plain,omitempty"`
}

func inputEntry(in compile.MissingInput, text string) RequirementEntry {
	return RequirementEntry{Category: "open", Text: text, Consequence: in.What, Basis: in.Basis, Kind: in.Kind, Ref: in.Ref, Member: in.Member, Source: in.Source, File: in.File, Nodes: in.Nodes, Plain: in.Plain}
}

// RequirementEntries returns entries in the same order as the legacy arrays.
// No metadata means an honest shared, unlinked entry, never a guessed target.
func (p *Period) RequirementEntries() ([]RequirementEntry, error) {
	path := filepath.Join(p.Dir, RequirementsFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return []RequirementEntry{}, nil
	}
	raw, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodeRequirementEntries(raw)
}

// DecodeRequirementEntries is the same engine readback for callers with an
// injected filesystem. It neither opens a path nor guesses metadata from text.
func DecodeRequirementEntries(raw []byte) ([]RequirementEntry, error) {
	version, err := yamlx.Version(raw)
	if err != nil {
		return nil, err
	}
	if version > FormatVersion {
		return nil, fmt.Errorf("requirements format_version %d is newer than %d", version, FormatVersion)
	}
	var rf requirementsFile
	if _, err := yamlx.Parse(raw, RequirementsFile, &rf); err != nil {
		return nil, err
	}
	metadata := map[string]RequirementEntry{}
	for _, entry := range rf.Entries {
		metadata[entry.Category+"\x00"+entry.Text] = entry
	}
	out := []RequirementEntry{}
	for _, group := range []struct {
		category string
		texts    []string
	}{{"open", rf.Open}, {"failed", rf.Failed}, {"information", rf.Information}} {
		for _, text := range group.texts {
			entry, ok := metadata[group.category+"\x00"+text]
			if !ok {
				entry = RequirementEntry{Category: group.category, Text: text, Consequence: text}
			}
			out = append(out, entry)
		}
	}
	return out, nil
}

// restoreRequirementPaths maps snapshot work paths back to the input identities
// the GUI can edit. The temporary materialization is never exposed as a link.
func restoreRequirementPaths(entries []RequirementEntry, w work) {
	for i := range entries {
		restore := func(path string) string {
			if path == "" || !w.inside(path) {
				return path
			}
			rel, err := filepath.Rel(w.dir, path)
			if err != nil {
				return ""
			}
			return filepath.Join(w.root, rel)
		}
		if entries[i].Kind == "file" {
			entries[i].Ref = restore(entries[i].Ref)
		}
		entries[i].File = restore(entries[i].File)
	}
}
