package compile

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func textList(v any) ([]string, bool) {
	switch values := v.(type) {
	case []string:
		return slices.Clone(values), true
	case []any:
		out := make([]string, len(values))
		for i, value := range values {
			s, ok := value.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func (c *compiler) holdingsFilter(fs *fstep) (*assets.HoldingsFilter, string) {
	f := fs.s.Snapshot.Filter
	if f == nil {
		return nil, ""
	}
	if err := assets.CheckHoldingsFilterField(f.Field); err != nil {
		return nil, err.Error()
	}
	if len(f.Drop) > 0 {
		return &assets.HoldingsFilter{Field: f.Field, Drop: slices.Clone(f.Drop)}, ""
	}
	v := f.Keep
	if ref, ok := v.(string); ok {
		name := strings.TrimPrefix(ref, "setting.")
		var present bool
		v, present = fs.settings[name]
		if !present {
			return nil, fmt.Sprintf("holdings filter: setting.%s is not set: eligible holdings not computed", name)
		}
	}
	keep, ok := textList(v)
	if !ok {
		return nil, "holdings filter keep is not a list of text values"
	}
	return &assets.HoldingsFilter{Field: f.Field, Keep: keep}, ""
}

func filterText(f *assets.HoldingsFilter) string {
	if f == nil {
		return "all holdings"
	}
	if len(f.Drop) > 0 {
		return "filter " + f.Field + " drop " + strings.Join(f.Drop, "\n")
	}
	return "filter " + f.Field + " keep " + strings.Join(f.Keep, "\n")
}

// droppedWords are a drop filter's values in plain words ("not eligible").
func droppedWords(filter *assets.HoldingsFilter) string {
	words := make([]string, len(filter.Drop))
	for i, v := range filter.Drop {
		words[i] = assets.HoldingsFilterValueLabel(filter.Field, v)
	}
	return strings.Join(words, " or ")
}

func (c *compiler) holdingsInformation(fs *fstep, filter *assets.HoldingsFilter, member string) ([]string, string) {
	var info []string
	st := c.model.Structure()
	if st == nil {
		return nil, "holdings filter needs a model structure"
	}
	for _, block := range st.Blocks {
		if !c.blockInScope(fs, block) {
			continue
		}
		if member == "" {
			// An unscoped holdings snapshot describes asset segments that exist;
			// an assetless block does not create a fictitious portfolio requirement.
			hasPortfolio := false
			for _, segment := range st.Segments {
				if segment.Name == block.Segment && len(segment.Portfolios) > 0 {
					hasPortfolio = true
				}
			}
			if !hasPortfolio {
				continue
			}
		}
		if member != "" && member != "block="+block.Name {
			continue
		}
		selection, err := c.model.FilteredHoldings(block.Name, filter)
		if err != nil {
			return nil, err.Error()
		}
		// All but these (drop): the holdings left out are the ones marked.
		if len(filter.Drop) > 0 && selection.ExcludedCount > 0 {
			holdings, have := "holdings", "have"
			if selection.ExcludedCount == 1 {
				holdings, have = "holding", "has"
			}
			info = append(info, fmt.Sprintf("%d %s in segment %s %s %s %s: left out (market value %s); block %s", selection.ExcludedCount, holdings, block.Segment, have, assets.HoldingsFilterFieldLabel(filter.Field), droppedWords(filter), thousands(selection.ExcludedMarketValue), block.Name))
		}
		if selection.BlankCount > 0 {
			holdings, have := "holdings", "have"
			if selection.BlankCount == 1 {
				holdings, have = "holding", "has"
			}
			info = append(info, fmt.Sprintf("%d %s in segment %s %s no %s: not held by this filter (market value %s); block %s", selection.BlankCount, holdings, block.Segment, have, assets.HoldingsFilterFieldLabel(filter.Field), thousands(selection.BlankMarketValue), block.Name))
		}
	}
	return info, ""
}

func (c *compiler) runHoldingsFilter(fs *fstep, block string) (*assets.HoldingsFilter, string) {
	if fs.s.Run.Assets == "" {
		return nil, ""
	}
	t, _ := c.refStep(fs, fs.s.Run.Assets)
	if t == nil || t.s.Snapshot == nil {
		return nil, "assets is not a holdings snapshot"
	}
	// Resolve the snapshot's own reads; the run does not directly read its
	// filter settings and may still hold their complete per-member maps.
	snapshot, why := c.settingsForMember(t, "block="+block)
	if why != "" {
		return nil, why
	}
	return c.holdingsFilter(snapshot)
}

// SettingDowngradeShare is the per-block setting a plan declares to give
// each block's solves its own downgrade cost phase-in (EB2b §1.4): the
// share multiplies the merged asset overlay's downgrade table
// (assets.Overlay.WithDowngradeShare), never the table itself.
const SettingDowngradeShare = "dd_downgrade_share"

// downgradeShare is block's downgrade share when the plan declares
// SettingDowngradeShare (its value for the block, else the setup's or the
// plan's default); given is false when the plan does not declare it. why
// is the requirement when the value is not a number.
func (c *compiler) downgradeShare(fs *fstep, block string) (share float64, given bool, why string) {
	if _, declared := settingDecls(fs.p)[SettingDowngradeShare]; !declared {
		return 1, false, ""
	}
	member, why := c.settingsForMemberReads(fs, "block="+block, []string{SettingDowngradeShare})
	if why != "" {
		return 1, false, why
	}
	v, ok := member.settings[SettingDowngradeShare]
	if !ok {
		return 1, false, ""
	}
	x, ok := yamlx.YAMLNumber(v)
	if !ok {
		return 1, false, fmt.Sprintf("setting %s for block %s: %v is not a number: %s not computed", SettingDowngradeShare, block, v, fs.id)
	}
	return x, true, ""
}

// overlayInformationNode is the quiet information on a block solve's asset
// rules (EB2b §1.5), over the merged overlay ov of list: the rules every
// file leaves blank (the solve kept the segment's own); the default cost
// tables when a file of the plan's own supplies them, with the block's
// phase-in; a phase-in with no tables to scale; and what applying the
// rules set aside (the solve's OverlayNotes); and the information lines
// the rules carry on the configs they are applied to (US2a, VM-20's: the
// unvetted notice, the segment's maximum net spread adjustment, the assets
// left out of it, the holdings without a PBR credit rating, the
// alternative reinvestment; assets.Config.Notes, the solve's Notes), the
// block's own lines naming it, the notice said once for the basis. It
// says nothing when the solve is not computed, and is unkeyed (never
// cached).
func (c *compiler) overlayInformationNode(fs *fstep, id, solveID, block string, list []*assets.Overlay, ov *assets.Overlay, share float64, emit emitter) error {
	var lines []string
	// The user's file: the overlay a setting names, the plan's default
	// when the setting is blank.
	label, userBlank := "asset rules", false
	var own []string // the plan's own overlay files
	for _, ref := range fs.s.Run.AssetOverlay {
		name, ok := strings.CutPrefix(ref, "setting.")
		if !ok {
			own = append(own, ref)
			continue
		}
		d := settingDecls(fs.p)[name]
		if d.Label != "" {
			label = d.Label
		}
		if settingPath(c.setup, fs.settings[name]) == "" {
			userBlank = true
		}
	}
	if text := ov.BlankText(); text != "" {
		where := "the " + labelInSentence(label) + " file " + filepath.Base(ov.File) + " leaves them blank"
		if userBlank {
			where = "no " + labelInSentence(label) + " file is given"
		}
		lines = append(lines, fmt.Sprintf("%s · %s: the solves used the segment's own %s: %s", fs.b.name, labelInSentence(label), text, where))
	}
	switch {
	case ov.DefaultsFrom != "" && slices.Contains(own, ov.DefaultsFrom) && ov.DefaultCostTables():
		words := "default and downgrade cost tables"
		for _, o := range list {
			if o.File == ov.DefaultsFrom && o.Label != "" {
				words = o.Label
			}
		}
		lines = append(lines, fmt.Sprintf("%s · %s; phase-in %s for %s", fs.b.name, words, percent(share), block))
	case share != 1 && !ov.DefaultCostTables():
		lines = append(lines, fmt.Sprintf("%s · %s: the downgrade cost phase-in has nothing to scale: the default costs the solves use are not default cost tables", fs.b.name, labelInSentence(label)))
	}
	if len(lines) == 0 && !ov.DefaultCostTables() && !ov.HasNotes() {
		return nil // nothing to say, no tables to set a holding's own rate aside, no notes
	}
	_, err := emit(rungraph.Node{ID: id + "/overlay_blank", Deps: []string{solveID}, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r, why := result(in[solveID])
		if why != "" || r == nil {
			return &Result{}, nil
		}
		out := slices.Clone(lines)
		if r.Solve != nil {
			for _, note := range r.Solve.OverlayNotes {
				out = append(out, fmt.Sprintf("%s · %s for %s: %s", fs.b.name, labelInSentence(label), block, note))
			}
			for _, n := range r.Solve.Notes {
				if n == assets.VM20Unvetted {
					out = append(out, fmt.Sprintf("%s · asset rules: %s", fs.b.name, n))
					continue
				}
				out = append(out, fmt.Sprintf("%s · %s · asset rules: %s", fs.b.name, block, n))
			}
		}
		if len(out) == 0 {
			return &Result{}, nil
		}
		return &Result{Information: out}, nil
	}})
	return err
}

// labelInSentence is a label as it reads inside a sentence: its first
// letter lower case, an acronym ("SBA asset rules") kept.
func labelInSentence(label string) string {
	r := []rune(label)
	if len(r) < 2 || unicode.IsUpper(r[1]) {
		return label
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// percent is a share as a percentage, as few places as it needs (0.6:
// "60%", 0.125: "12.5%").
func percent(share float64) string {
	return strconv.FormatFloat(100*share, 'f', -1, 64) + "%"
}

// excludedAssetsNode is an inspectable part, separate from the BEL scalar so a
// sum of the solve's value never includes the assets excluded from the solve.
func (c *compiler) excludedAssetsNode(fs *fstep, id, solveID, block string, filter *assets.HoldingsFilter, emit emitter) error {
	_, err := emit(rungraph.Node{ID: id + "/excluded_assets", Deps: []string{solveID}, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		if r, why := result(in[solveID]); why != "" {
			return &Result{NotComputed: why}, nil
		} else if r == nil {
			return &Result{}, nil
		}
		selection, err := c.model.FilteredHoldings(block, filter)
		if err != nil {
			return nil, err
		}
		out := &Result{Scalars: []runner.Scalar{{Name: fs.id + ".excluded_assets", Level: runner.LevelBlock, Owner: block, Value: selection.ExcludedMarketValue}}}
		// All but these (drop): the count left out, read beside the value.
		if filter != nil && len(filter.Drop) > 0 && selection.ExcludedCount > 0 {
			holdings := "holdings"
			if selection.ExcludedCount == 1 {
				holdings = "holding"
			}
			out.Notes = []string{fmt.Sprintf("%d %s left out: %s %s (market value %s)", selection.ExcludedCount, holdings, assets.HoldingsFilterFieldLabel(filter.Field), droppedWords(filter), thousands(selection.ExcludedMarketValue))}
		}
		return out, nil
	}})
	return err
}
