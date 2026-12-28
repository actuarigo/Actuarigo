package gui

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// structureDocs are the model's blocks and segments files as Structure
// reads them, and their paths; a file the model does not name is left out.
func (s *Server) structureDocs(model string) (docSet, map[string]string, error) {
	proj, err := s.loadDoc(docProjection, model, "")
	if err != nil {
		return nil, nil, err
	}
	d, files := docSet{}, map[string]string{}
	for _, kind := range []docKind{docBlocks, docSegments} {
		key := string(kind)
		p, _ := proj.Values["structure."+key].(string)
		if p == "" {
			continue
		}
		p = resolve(filepath.Dir(model), p)
		if !s.files().Exists(p) {
			continue
		}
		doc, err := s.loadDoc(kind, p, "")
		if err != nil {
			return nil, nil, err
		}
		d[key], files[key] = doc.Values, p
	}
	return d, files, nil
}

// planStructure takes what is removed (gone: a product and its new sales,
// or a portfolio) out of the blocks and segments files: left there, the
// model does not load. A segment that held only the portfolio goes, as on
// Mapping; refused when a product credits off that segment's earned rate.
func (s *Server) planStructure(plan *removePlan, gone []string) error {
	d, files, err := s.structureDocs(plan.model)
	if err != nil {
		plan.Refused = append(plan.Refused, fmt.Sprintf("the structure does not load (%v): fix it first", err))
		return nil
	}
	before := docSet(cloneDocs(d))
	switch plan.Kind {
	case "line":
		for _, line := range gone {
			for _, b := range d.dropLine(line) {
				if !slices.Contains(plan.Blocks, b) {
					plan.Blocks = append(plan.Blocks, b)
				}
			}
		}
	case "portfolio":
		for _, name := range gone {
			held, emptied := d.dropPortfolio(name)
			for _, g := range held {
				if !emptied[g] {
					plan.Segments = append(plan.Segments, g)
				}
			}
			for _, b := range d.list("blocks") {
				for _, line := range strs(b["lines"]) {
					if emptied[str(b["segment"])] && s.lineReadsPool(line) {
						plan.Refused = append(plan.Refused, fmt.Sprintf("segment %s holds only %s, and %s credits off its earned rate: put another portfolio in block %s on Structure › Mapping first", str(b["segment"]), name, line, str(b["name"])))
					}
				}
			}
			d.dropSegments(emptied)
			plan.SegmentsGone = append(plan.SegmentsGone, slices.Sorted(maps.Keys(emptied))...)
		}
	}
	for _, kind := range changedKinds(before, d) {
		if files[kind] == "" {
			continue // not a file of the model
		}
		text, err := s.structureText(docKind(kind), files[kind], d[kind])
		if err != nil {
			return err
		}
		plan.structure = append(plan.structure, valEdit{files[kind], text})
	}
	return nil
}

// strategyBlocks are the blocks that use a strategy.
func (s *Server) strategyBlocks(model, name string) ([]removeUser, error) {
	d, _, err := s.structureDocs(model)
	if err != nil {
		return nil, err
	}
	var users []removeUser
	for _, b := range d.list("blocks") {
		if str(b["strategy"]) == name {
			users = append(users, removeUser{Name: str(b["name"]), Kind: "block"})
		}
	}
	return users, nil
}

// dealNames are the portfolio (kind "portfolio") or the products assuming
// it (kind "line") the deal at path names. One that does not load is read
// as text, with the files it extends: it names them too.
func (s *Server) dealNames(path, kind string) []string {
	if ts, err := reinsurance.Load(path); err == nil && ts != nil {
		switch {
		case kind == "portfolio" && ts.Assets != nil:
			return []string{ts.Assets.Portfolio}
		case kind == "line" && ts.Intercompany != nil:
			return ts.Intercompany.AssumedBy
		}
		return nil
	}
	var names []string
	for _, p := range projectionChain(s.files(), path) {
		raw, _ := s.files().Read(p)
		doc := parsedDoc(raw)
		if kind == "portfolio" {
			assets, _ := doc["assets"].(map[string]any)
			names = append(names, str(assets["portfolio"]))
			continue
		}
		link, _ := doc["intercompany"].(map[string]any)
		names = append(names, strs(link["assumed_by"])...)
	}
	return names
}

// refuseDeals refuses the removal of a portfolio or a product that a deal
// of a product left names: as its assets, or as a product assuming it.
func (s *Server) refuseDeals(plan *removePlan, lines []lineForm, gone []string) {
	var users []removeUser
	for _, l := range lines {
		if plan.Kind == "line" && slices.Contains(gone, l.Name) {
			continue // its own deals go with it
		}
		for _, p := range treatyPaths(l.Reinsurance) {
			if p == "" || p == "none" {
				continue
			}
			names := s.dealNames(resolve(filepath.Dir(plan.model), p), plan.Kind)
			named := slices.ContainsFunc(names, func(n string) bool { return slices.Contains(gone, strings.TrimSpace(n)) })
			if u := (removeUser{Name: filepath.Base(p), Kind: "deal"}); named && !slices.Contains(users, u) {
				users = append(users, u)
			}
		}
	}
	if len(users) > 0 {
		plan.refuseUsedBy(users, "change that deal first")
	}
}
