package gui

// The File formats preview's count against the portfolio's own checks
// (ACT-184): a sample that is a holdings file of one of the model's
// portfolios is loaded with that portfolio through the format as the
// wizard has it, as the Holdings files card loads it (loadPortfolioWith),
// so a row the portfolio leaves out (a call date with no price, no cash
// flows) is rejected in the preview too. A sample no portfolio holds has no
// portfolio to check it: its rows are the reader's.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// laterRejections are a load's rejections of the holdings a file's reader
// accepted (bonds, read from file): one for each holding.
func laterRejections(bonds []assets.Bond, file string, rejected []assets.RejectedRow) (out []assets.RejectedRow, dropped map[string]bool) {
	ids := map[string]bool{}
	for _, b := range bonds {
		ids[b.ID] = true
	}
	dropped = map[string]bool{}
	for _, rj := range rejected {
		m := rejectedAsset.FindStringSubmatch(rj.Reason)
		if rj.File != file || m == nil || !ids[m[1]] || dropped[m[1]] {
			continue // the file's reader's own rejection, counted already
		}
		dropped[m[1]] = true
		out = append(out, rj)
	}
	return out, dropped
}

// portfolioRejects are the holdings of sample the model's portfolios reject
// after its reader accepted them (bonds), the format's text raw read in
// place of the one saved at path ("" for a new format). Of several
// portfolios holding the file, the one rejecting the most.
func (s *Server) portfolioRejects(raw []byte, path, sample string, bonds []assets.Bond, val time.Time) (most []assets.RejectedRow, dropped map[string]bool) {
	model := s.modelPath()
	if model == "" || len(bonds) == 0 {
		return nil, nil
	}
	files, dir := s.files(), filepath.Dir(model)
	ps, _, err := modelAssets(files, model)
	if err != nil {
		return nil, nil
	}
	sample = filepath.Clean(sample)
	holds := func(p portfolioForm) bool {
		return p.Assumptions != "" && portfolioComplete(files, dir, p) == "" &&
			slices.ContainsFunc(p.Classes, func(c classForm) bool { return filepath.Clean(resolve(dir, c.File)) == sample })
	}
	if !slices.ContainsFunc(ps, holds) {
		return nil, nil
	}
	draft, remove, err := draftFormat(files, raw, path)
	if err != nil {
		return nil, nil // the preview says what is wrong with the format
	}
	defer remove()
	for _, p := range ps {
		if !holds(p) {
			continue
		}
		p.Classes = slices.Clone(p.Classes)
		for i := range p.Classes {
			c := &p.Classes[i]
			if filepath.Clean(resolve(dir, c.File)) == sample || path != "" && layoutRef(dir, c.Layout) == path {
				c.Layout = draft
			}
		}
		var rejected []assets.RejectedRow
		// Its other errors are the portfolio page's: the rows are asked for.
		_, _ = loadPortfolioWith(dir, p, resolve(dir, p.Assumptions), val, func(r assets.RejectedRow) {
			r.File = filepath.Clean(r.File)
			rejected = append(rejected, r)
		})
		if out, ids := laterRejections(bonds, sample, rejected); len(out) > len(most) {
			most, dropped = out, ids
		}
	}
	return most, dropped
}

// draftFormat writes a format's text to a file of its own outside the
// model, for a loader that reads formats from disk, the tables it names
// (relative to path) made whole; remove deletes it.
func draftFormat(files Files, raw []byte, path string) (file string, remove func(), err error) {
	doc, err := yamlx.ParseText(raw, path)
	if err != nil {
		return "", nil, err
	}
	var whole func(n *yamlx.Node)
	whole = func(n *yamlx.Node) {
		if n == nil {
			return
		}
		for i, v := range n.Values {
			if n.Keys[i] == "from_table" && v != nil && v.IsStr && path != "" {
				v.Str = yamlx.Rel(path, strings.TrimSpace(v.Str))
			}
			whole(v)
		}
		for _, v := range n.Items {
			whole(v)
		}
	}
	whole(doc)
	text, _ := doc.Canonical()
	for n := time.Now().UnixNano(); ; n++ {
		file = filepath.Join(os.TempDir(), ".actuarigo-format-"+strconv.FormatInt(n, 36)+".yaml")
		if !files.Exists(file) {
			break
		}
	}
	if err := files.Write(file, text); err != nil {
		return "", nil, err
	}
	return file, func() { _ = files.Remove(file) }, nil
}
