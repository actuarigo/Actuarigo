package gui

// "Copy from another valuation…" on a valuation's Assets and Reinvestment
// pages (VP2c, D23): POST /api/valuation/copy?name=<this>, {from: <other>}
// writes this valuation's own SBA asset rules file as a copy of the
// other's (a valuation naming none: the basis's blank rules), each table
// it names copied beside the new file, never linked, and each block's
// downgrade cost phase-in copied for the blocks of the same name. The
// rules file is this valuation's own: one it names that another valuation
// names too, or the other's, is never written over (a new file is). The
// files are checked as a save is, and written together.

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

type valuationCopy struct {
	From string `json:"from"`
}

func (s *Server) copyValuation(r *http.Request, vc *valuationCtx) (any, error) {
	release, err := s.holdJob("The valuation copy")
	if err != nil {
		return nil, err
	}
	defer release()
	req, err := decode[valuationCopy](r)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(s.valuationsOnBasis(vc), func(c choiceItem) bool { return c.Value == req.From }) {
		return nil, fmt.Errorf("the model has no other valuation %s on this basis", req.From)
	}
	other, err := s.valuationContext(req.From)
	if err != nil {
		return nil, err
	}
	// The other's rules, as written (the basis's blank rules for none).
	src := valuationRulesFile(other)
	var raw []byte
	if src != "" {
		if raw, err = s.files().Read(src); os.IsNotExist(err) {
			raw, err, src = nil, nil, ""
		} else if err != nil {
			return nil, namingFile(src, err)
		}
	}
	if raw == nil {
		raw = s.newRulesText(vc)
	}
	// This valuation's own file: the one it names, unless another
	// valuation names it too.
	target, rulesNew := valuationRulesFile(vc), false
	if target == "" || target == src || s.rulesShared(vc, target) {
		target, rulesNew = s.freeRulesFile(vc), true
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		return nil, namingFile(src, err)
	}
	var made []string
	defer func() {
		for _, p := range made {
			_ = s.files().Remove(p)
		}
	}()
	// Each table copied beside the new file.
	srcDir := filepath.Dir(src)
	if src == "" {
		srcDir = filepath.Dir(target)
	}
	paths := map[string]any{}
	for _, k := range assets.OverlayPathKeys {
		p, _ := lookupPath(doc, k).(string)
		if strings.TrimSpace(p) == "" {
			continue
		}
		rel, err := s.copyTable(target, rulesPathOf(srcDir, p), &made)
		if err != nil {
			return nil, err
		}
		paths[k] = rel
	}
	next := raw
	if len(paths) > 0 {
		if next, err = patchLeaves(raw, paths); err != nil {
			return nil, err
		}
	}
	if err := yamlx.CheckFinite(next, target); err != nil {
		return nil, err
	}
	standIn, done, err := s.rulesStandIn(vc, target, next, nil)
	if err != nil {
		return nil, err
	}
	defer done()
	// The phase-in, for the blocks of the same name.
	setupReq := map[string]any{}
	mine := map[string]any{}
	if share, ok := s.copiedShares(vc, other); ok {
		mine[settingShare] = share
	}
	check := map[string]any{}
	named := standIn
	if rel, err := filepath.Rel(filepath.Dir(vc.setup.File), standIn); err == nil {
		named = filepath.ToSlash(rel)
	}
	checkMine := map[string]any{sbaAssetRulesSetting: named}
	for k, v := range mine {
		checkMine[k] = v
	}
	check["settings"] = map[string]any{vc.regime: checkMine}
	if _, err := s.valuationFileText(vc, check); err != nil {
		return nil, err
	}
	if rulesNew {
		mine[sbaAssetRulesSetting] = filepath.Base(target)
	}
	changes := []yamlx.FileChange{{Path: target, Data: next}}
	if len(mine) > 0 {
		setupReq["settings"] = map[string]any{vc.regime: mine}
		text, err := s.valuationFileText(vc, setupReq)
		if err != nil {
			return nil, err
		}
		changes = append(changes, yamlx.FileChange{Path: vc.setup.File, Data: text})
	}
	if err := yamlx.WriteFileSet(s.files(), changes); err != nil {
		return nil, err
	}
	made = nil
	again, err := s.valuationContext(vc.name)
	if err != nil {
		return nil, err
	}
	return s.valuationPageOf(again)
}

// settingShare is the downgrade cost phase-in's setting.
const settingShare = "dd_downgrade_share"

// copiedShares is this valuation's phase-in setting with each block it
// shares with other set to other's (its own, else other's default, else
// the basis's blank); false when the two share no block.
func (s *Server) copiedShares(vc, other *valuationCtx) (any, bool) {
	odef, oown := memberValues(other.setup.Settings[other.regime][settingShare], "block")
	raw := vc.setup.Settings[vc.regime][settingShare]
	def, own := memberValues(raw, "block")
	common := false
	for _, b := range vc.members.Blocks {
		if !slices.Contains(other.members.Blocks, b) {
			continue
		}
		common = true
		v, ok := oown[b]
		if !ok || v == nil {
			v = odef
		}
		if v == nil && def != nil {
			v = settingDefault(vc.plan, settingShare) // the other's blank, against this one's default
		}
		if v == nil {
			delete(own, b)
		} else {
			own[b] = v
		}
	}
	if !common {
		return nil, false
	}
	next := map[string]any{}
	if def != nil {
		next["default"] = def
	}
	if len(own) > 0 {
		next["blocks"] = own
	}
	if len(next) == 0 {
		return nil, raw != nil
	}
	return wholeValue{next}, true
}

// copyTable copies a table into <rules>_tables/ beside the rules file
// (its own name; a file there with the same bytes reused, else the next
// free name), relative to the rules file.
func (s *Server) copyTable(rulesPath, src string, made *[]string) (string, error) {
	raw, err := s.files().Read(src)
	if err != nil {
		return "", namingFile(src, err)
	}
	dir := filepath.Join(filepath.Dir(rulesPath), strings.TrimSuffix(filepath.Base(rulesPath), filepath.Ext(rulesPath))+"_tables")
	stem, ext := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)), filepath.Ext(src)
	for n := 1; ; n++ {
		name := stem + ext
		if n > 1 {
			name = fmt.Sprintf("%s_%d%s", stem, n, ext)
		}
		p := filepath.Join(dir, name)
		if s.files().Exists(p) {
			if have, err := s.files().Read(p); err == nil && bytes.Equal(have, raw) {
				return rulesRel(rulesPath, p), nil
			}
			continue
		}
		if err := s.files().Write(p, raw); err != nil {
			return "", err
		}
		*made = append(*made, p)
		return rulesRel(rulesPath, p), nil
	}
}

// rulesShared reports whether another of the model's valuations names the
// rules file path.
func (s *Server) rulesShared(vc *valuationCtx, path string) bool {
	for _, v := range vc.set.Reporting {
		if v.Name == vc.name {
			continue
		}
		other, err := s.valuationContext(v.Name)
		if err == nil && filepath.Clean(valuationRulesFile(other)) == filepath.Clean(path) {
			return true
		}
	}
	return false
}
