// Package actuarigo is the module root: it only ships the actuarial
// documentation inside the binaries, for the GUI's Help menu. go:embed
// cannot reach above a package's folder, so the embedding lives here; the
// GUI takes the files as an fs.FS (gui.Options.Docs) and never imports this
// package.
package actuarigo

import "embed"

// Docs is the actuarial documentation: the index, the documents beside it,
// the product overviews and the quick start's pictures (img/). The documentation sessions write those files;
// this only ships them. The globs take whatever is there, so a document not
// written yet is simply absent; the GUI shows the ones it lists
// (internal/gui/help.go, helpPages), not validation.md or tables.md.
//
//go:embed docs/actuarial/*.md docs/actuarial/products/*.md docs/actuarial/img/*.png
var Docs embed.FS

// DocsRoot is the folder in Docs the documents' links are relative to.
const DocsRoot = "docs/actuarial"
