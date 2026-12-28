package gui

// The Help (?) menu's files: the actuarial documentation the binary ships
// (Options.Docs, the module root's actuarigo.Docs, links relative to
// docs/actuarial: the index README.md, the pages in helpPages and the
// product overviews products/*.md, the quick start among the pages) and the
// app's own help (web/help/: the sensitivity operators, the asset file
// formats and the like). GET /help/img/<file> serves the documentation's pictures.
// GET /api/help lists the documentation the menu shows;
// GET /api/help?doc=<name> serves one of those files' text (set=app: the
// app's help). A document not written yet is not embedded, so not listed.

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"runtime"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
)

// The license lines About shows: the license's name, the copyright line
// (NOTICE) and where the license and the third-party notices are (the
// repository's root, and the package's folder: tools/package_beta.sh).
const (
	License   = "Licensed under the Apache License, Version 2.0."
	Copyright = "Copyright 2026 The Actuarigo Authors"
	Notices   = "The license and the third-party notices are in LICENSE, NOTICE and THIRD_PARTY_NOTICES.md, in the folder Actuarigo came in."
)

// helpProducts is the engine id each product document is for: the Help
// menu's Product documentation opens it from that product's page. A test
// fails when a document under products/ has no entry.
var helpProducts = map[string]string{
	"fixed_deferred_annuity.md":        "fda",
	"fixed_indexed_annuity.md":         "fia",
	"indexed_universal_life.md":        "iul",
	"term.md":                          "term",
	"universal_life.md":                "ul",
	"payout_annuity.md":                "spia",
	"whole_life.md":                    "whole_life",
	"endowment.md":                     "endowment",
	"interest_sensitive_whole_life.md": "iswl",
	"preneed.md":                       "preneed",
}

// helpPages are the documents beside the index that the Help menu shows.
// The public repository also holds validation.md (how the model is checked)
// and tables.md (the shipped tables' sources and hashes): both are embedded
// by the glob but not shown, and a link to one shows as text (help.js,
// linker).
var helpPages = map[string]bool{
	"quick_start.md":   true,
	"ebs.md":           true,
	"ifrs17.md":        true,
	"us_statutory.md":  true,
	"asset_classes.md": true,
	"limitations.md":   true,
	"known_issues.md":  true,
	"table_library.md": true,
}

// helpShown reports whether the Help menu shows the document at name
// (relative to docs/actuarial): the index, a page in helpPages, or a
// product overview.
func helpShown(name string) bool {
	if name == "README.md" || helpPages[name] {
		return true
	}
	dir, file := path.Split(name)
	return dir == "products/" && strings.HasSuffix(file, ".md")
}

// ProductDocuments is the engine id each product overview under products/
// is for, by its file name (a copy of helpProducts): the documentation
// checks (internal/docscheck) find an overview's worked example inputs by
// the id.
func ProductDocuments() map[string]string {
	out := make(map[string]string, len(helpProducts))
	for file, id := range helpProducts {
		out[file] = id
	}
	return out
}

type helpDoc struct {
	Name    string `json:"name"`    // "products/fixed_deferred_annuity.md", relative to docs/actuarial
	Title   string `json:"title"`   // its first heading
	Product string `json:"product"` // the engine id a product document is for; "" for the index
}

// helpList is every embedded document the menu shows, the index first.
func helpList(docs fs.FS) []helpDoc {
	out := []helpDoc{}
	if docs == nil {
		return out
	}
	fs.WalkDir(docs, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !helpShown(p) {
			return nil
		}
		raw, _ := fs.ReadFile(docs, p)
		doc := helpDoc{Name: p, Title: firstHeading(string(raw), p)}
		if dir, file := path.Split(p); dir == "products/" {
			doc.Product = helpProducts[file]
		}
		out = append(out, doc)
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name == "README.md" && out[j].Name != "README.md" })
	return out
}

func firstHeading(text, name string) string {
	for _, line := range strings.Split(text, "\n") {
		if t, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return name
}

func (s *Server) getHelp(r *http.Request) (any, error) {
	name := r.URL.Query().Get("doc")
	if name == "" {
		return helpList(s.docs), nil
	}
	src, app := s.docs, r.URL.Query().Get("set") == "app"
	if app {
		src, _ = fs.Sub(webFS, "web/help")
	}
	if src == nil || !fs.ValidPath(name) || !strings.HasSuffix(name, ".md") || (!app && !helpShown(name)) {
		return nil, notFound(errors.New("no help document " + name))
	}
	raw, err := fs.ReadFile(src, name)
	if err != nil {
		return nil, notFound(errors.New("no help document " + name))
	}
	return map[string]string{"name": name, "text": string(raw)}, nil
}

// getHelpImage serves one of the documentation's pictures, img/<file>.png
// (the quick start's), for the Help pages' <img>: outside /api/, as the
// pages' own files are, since an image cannot send the token.
func (s *Server) getHelpImage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if s.docs == nil || !fs.ValidPath(file) || strings.Contains(file, "/") || !strings.HasSuffix(file, ".png") {
		http.NotFound(w, r)
		return
	}
	raw, err := fs.ReadFile(s.docs, "img/"+file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(raw)
}

// about is what About Actuarigo shows, sent in /api/state: build is the
// build's full stamp (CL2a, buildstamp).
func (s *Server) about() map[string]string {
	return map[string]string{"version": s.version, "build": buildstamp.Stamp(s.version), "go": runtime.Version(), "license": License, "copyright": Copyright, "notices": Notices}
}
