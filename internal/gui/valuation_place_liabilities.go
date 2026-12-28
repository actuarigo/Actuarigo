package gui

// UP2b: the rows of a valuation's Liabilities that UP1a placed and this
// spec draws, each a kind any basis could use:
//
//   - a table of a declared shape named by a key of the valuation file's own
//     block (vinBlock, Kind vkTable: the Moody's series): read and saved as
//     the block's other keys are, a table of another shape or a percent
//     refused in words, the last year it holds beside its name (its Unit);
//   - one line of cells (vinBlock, Kind vkRateLine: the starting year and
//     three rates), each cell a key under the row's, saved per cell (the
//     frame's members), a rate of 1 or more refused as a percent;
//   - a sensitivity by name (vinBlock, Kind vkSensitivity: the prudent
//     estimate), saved as a reference to one of the model's sensitivities
//     or a standalone file beside the valuation; a name the model no
//     longer has shows None with one line beneath;
//   - the valuation's products, read only (vinComputed, Kind vkProducts),
//     each with its own reserve basis in words and a link to its Valuation
//     settings, counted on the row of its subpage;
//
// and the one-line summaries of Liabilities' three VM-20 group subpages
// (valuationSubSummaries). The server computes every word and count; the
// page (web/pages/valuation_liabilities.js) shows them. Places of
// valuationPlaces.

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reserves"
)

// The Liabilities rows' words.
const (
	textSensitivityGone  = "The sensitivity \"%s\" is no longer in the model."
	textSensitivityNotIn = "The model has no sensitivity \"%s\"."
	textTableNotFound    = "%s cannot be found."
	textYearBlank        = "not calculated"
	textRateBlank        = "0"
	textYearWhole        = "%s: %s is not a year."
	textNotFinite        = "%s: %s is not a finite number."
	textNoReserveBasis   = "No reserve basis: its legacy records are not valued"
	textNoLegacyProducts = "The valuation's legal entities have no products."
	textPEUsedBy         = "Used by the valuation %s as its prudent estimate"
	textGroupsBlank      = "Each reserving category in each block"
	textAggregationBlank = "Each block alone"
	textAmountsBlank     = "None"
	textSensitivityRoute = "#/sensitivity/"
	textProductValuation = "#/product/%s/valuation"
	textCannotRead       = "%s cannot be read"
	textBlankSaid        = "Blank: "
	textNPRNotCalculated = "the net premium reserve is not calculated"
	subLegacyProducts    = "legacy_products"
)

// fileTablePlace is a table of a declared shape a key of the valuation
// file's own block names (the Moody's series).
var fileTablePlace = valuationPlace{
	Read: blockPlace.Read,
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		path, _ := raw.(string)
		if strings.TrimSpace(path) == "" {
			// Blank: its blank's words are the row's small print (§1.3).
			r.Small = textBlankSaid + lowerFirst(h.Blank)
			return
		}
		abs := resolve(filepath.Dir(p.vc.setup.File), path)
		if !p.s.files().Exists(abs) {
			r.Note = fmt.Sprintf(textTableNotFound, filepath.Base(abs))
			return
		}
		// The last year it holds, beside its name ("through 2025").
		r.Unit = shapeCheck(h.Table, abs, filepath.Base(abs)).Through
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		path, _ := v.(string)
		if strings.TrimSpace(path) == "" {
			putPath(sv.file, h.Key, nil)
			return nil
		}
		dir := filepath.Dir(sv.vc.setup.File)
		abs := resolve(dir, strings.TrimSpace(path))
		c := shapeCheck(h.Table, abs, filepath.Base(abs))
		switch {
		case c.Wrong != "":
			sv.Refuse(in, c.Wrong, !sv.s.files().Exists(abs))
			return nil
		case c.Problem != "":
			sv.Refuse(in, c.Problem, false)
			return nil
		}
		putPath(sv.file, h.Key, yamlx.RelTo(dir, abs))
		return nil
	},
}

// rateLinePlace is one line of cells, each a key under the row's (Parts).
var rateLinePlace = valuationPlace{
	Read: blockPlace.Read,
	Row: func(_ *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		cells, _ := raw.(map[string]any)
		if y := cells[h.Parts[0].Value]; y == nil || strings.TrimSpace(fmt.Sprint(y)) == "" {
			// The starting year blank: the net premium reserve is not
			// calculated, said as the row's small print (§1.3).
			r.Small = textBlankSaid + textNPRNotCalculated
		}
		r.Members = []valuationMember{}
		for i, part := range h.Parts {
			blank := textRateBlank
			if i == 0 {
				blank = textYearBlank
			}
			r.Members = append(r.Members, valuationMember{Name: part.Value, Label: part.Label, Value: cells[part.Value], Blank: blank})
		}
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byPart map[string]any) error {
		for i, part := range h.Parts {
			v, sent := byPart[part.Value]
			if !sent {
				continue
			}
			text := strings.TrimSpace(fmt.Sprint(v))
			if v == nil || text == "" {
				putPath(sv.file, h.Key+"."+part.Value, nil)
				continue
			}
			if i == 0 {
				year, err := strconv.Atoi(strings.TrimSuffix(text, ".0"))
				if err != nil {
					sv.Refuse(in, fmt.Sprintf(textYearWhole, part.Label, text), false)
					continue
				}
				putPath(sv.file, h.Key+"."+part.Value, year)
				continue
			}
			f, err := yamlx.ParseFinite(text)
			if err != nil {
				sv.Refuse(in, fmt.Sprintf(textNotFinite, part.Label, text), false)
				continue
			}
			if why := decimalProblem(valuationHome{Label: part.Label, Decimal: true}, f); why != "" {
				sv.Refuse(in, why, false)
				continue
			}
			putPath(sv.file, h.Key+"."+part.Value, f)
		}
		for part := range byPart {
			if !slices.ContainsFunc(h.Parts, func(c choiceItem) bool { return c.Value == part }) {
				return fmt.Errorf("%s has no cell %s", h.Label, part)
			}
		}
		return nil
	},
}

// modelSensitivities is the model's sensitivities file (the run's, else
// the Sensitivities page's default beside the run file) and its
// sensitivities' names (none when it does not load).
func (s *Server) modelSensitivities() (string, []string) {
	_, ctx, err := s.sensContext()
	if err != nil {
		return "", nil
	}
	path := ctx.Path
	if path == "" {
		path = ctx.Default
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		return path, nil
	}
	names := make([]string, len(list))
	for i, x := range list {
		names[i] = x.Name
	}
	return path, names
}

// sensitivityChoice is a sensitivity row's saved value: the sensitivities
// file the engine reads (resolved) and the sensitivity's name ("" none); a
// file holding one sensitivity, the old form, gives that one's name.
func sensitivityChoice(dir string, raw any) (file, name string) {
	switch x := raw.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return "", ""
		}
		file = resolve(dir, strings.TrimSpace(x))
		if list, err := runner.LoadSensitivities(file); err == nil && len(list) == 1 {
			name = list[0].Name
		}
		return file, name
	case map[string]any:
		f, _ := x["file"].(string)
		n, _ := x["sensitivity"].(string)
		if strings.TrimSpace(f) == "" {
			return "", ""
		}
		return resolve(dir, strings.TrimSpace(f)), strings.TrimSpace(n)
	}
	return "", ""
}

// valuationSensitivity links a picker option to the file it will actually
// use. Standalone files are selected by path, not added to projection runs.
type valuationSensitivity struct {
	choiceItem
	file, name string
	standalone bool
}

// valuationSensitivities lists the model's sensitivities and single-sensitivity
// files beside the valuation. The latter are also available when no margins
// are selected, so clearing the valuation's reference does not hide them.
func (s *Server) valuationSensitivities(dir string) []valuationSensitivity {
	model, names := s.modelSensitivities()
	out := make([]valuationSensitivity, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		seen[name] = true
		out = append(out, valuationSensitivity{choiceItem: choiceItem{Value: name, Label: name}, file: model, name: name})
	}
	entries, _ := s.files().ReadDir(dir)
	for _, entry := range entries {
		base := entry.Name()
		ext := filepath.Ext(base)
		if !entry.Type().IsRegular() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		file := filepath.Join(dir, base)
		if filepath.Clean(model) == file {
			continue
		}
		list, err := runner.LoadSensitivities(file)
		if err != nil || len(list) != 1 {
			continue
		}
		name := list[0].Name
		choice := choiceItem{Value: name + "@" + base, Label: name}
		if seen[name] {
			// A model sensitivity with the same name may change different
			// assumptions. Keep the two sources separately selectable.
			choice.Label += " · " + strings.TrimSuffix(base, ext)
		}
		seen[name] = true
		out = append(out, valuationSensitivity{choiceItem: choice, file: file, name: name, standalone: true})
	}
	return out
}

func valuationSensitivityLink(name, file string) string {
	link := textSensitivityRoute + url.PathEscape(name)
	if file != "" {
		link += "?" + url.Values{"in": {file}}.Encode()
	}
	return link
}

// sensitivityPickPlace is one of the model's or valuation's sensitivities.
var sensitivityPickPlace = valuationPlace{
	Row: func(p *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		dir := filepath.Dir(p.vc.setup.File)
		file, name := sensitivityChoice(dir, lookupEntries(p.fileDoc(), h.Key))
		r.Options = []choiceItem{{Value: "", Label: h.Blank}}
		r.Links = map[string]string{}
		r.Value = ""
		var selected string
		for _, opt := range p.s.valuationSensitivities(dir) {
			r.Options = append(r.Options, opt.choiceItem)
			linkFile := ""
			if opt.standalone {
				linkFile = opt.file
			}
			r.Links[opt.Value] = valuationSensitivityLink(opt.name, linkFile)
			if opt.file == file && opt.name == name {
				selected = opt.Value
			}
		}
		switch {
		case name == "":
		case selected != "":
			r.Value = selected
		case !runner.HasSensitivity(file, name):
			// Renamed or removed since it was picked: None, said beneath;
			// the run takes it as none.
			r.Note = fmt.Sprintf(textSensitivityGone, name)
		default:
			// An existing reference may be outside both configured sources.
			// Keep showing it without conflating it with a same-named choice.
			id := runner.SensitivityIn(file, name)
			r.Options = append(r.Options, choiceItem{Value: id, Label: name})
			r.Links[id] = valuationSensitivityLink(name, file)
			r.Value = id
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		value, _ := v.(string)
		if value = strings.TrimSpace(value); value == "" {
			putPath(sv.file, h.Key, nil)
			return nil
		}
		dir := filepath.Dir(sv.vc.setup.File)
		for _, opt := range sv.s.valuationSensitivities(dir) {
			if opt.Value != value {
				continue
			}
			path := yamlx.RelTo(dir, opt.file)
			if opt.standalone {
				putPath(sv.file, h.Key, path)
			} else {
				putPath(sv.file, h.Key, wholeValue{map[string]any{"sensitivity": opt.name, "file": path}})
			}
			return nil
		}
		file, name := sensitivityChoice(dir, lookupEntries(sv.file, h.Key))
		if name != "" && runner.SensitivityIn(file, name) == value && runner.HasSensitivity(file, name) {
			return nil // the original external reference was left unchanged
		}
		sv.Refuse(in, fmt.Sprintf(textSensitivityNotIn, value), false)
		return nil
	},
}

// productsPlace is the valuation's products, read only: each covered
// legal entity's products (a linked new-sales line is its parent's), each
// with its legacy US statutory reserve in words (the product's legacy
// settings file, whatever its reserve method) and the way to its Valuation
// settings.
var productsPlace = valuationPlace{
	Row: func(p *plainReader, _ valuationHome, _ string, _ any, r *valuationRow) {
		vc := p.vc
		r.Members = []valuationMember{}
		r.Links = map[string]string{}
		r.Empty = textNoLegacyProducts
		st := vc.set.Structure
		if st == nil {
			return
		}
		members, _ := p.s.valuationEntities(vc)
		covered := map[string]bool{}
		for _, m := range members {
			covered[m.Name] = m.Covered
		}
		words := map[string]string{} // a settings file's words, read once
		for _, b := range st.Blocks {
			if !covered[b.Entity] {
				continue
			}
			for _, name := range b.Lines {
				i := slices.IndexFunc(vc.set.Lines, func(x projection.Line) bool { return x.Name == name })
				if i < 0 || vc.set.Lines[i].NewSalesOf != "" || slices.ContainsFunc(r.Members, func(m valuationMember) bool { return m.Name == name }) {
					continue
				}
				l := vc.set.Lines[i]
				basis := l.Reserve.StatutoryBasis
				if _, ok := words[basis]; !ok {
					words[basis] = reserveBasisWords(basis)
				}
				r.Members = append(r.Members, valuationMember{Name: l.Name, Label: l.Name, Value: words[basis], Small: productLabel(l.Product)})
				r.Links[l.Name] = fmt.Sprintf(textProductValuation, url.PathEscape(l.Name))
			}
		}
	},
}

// reserveBasisWords is the legacy US statutory method on a settings file,
// in words (its own description, the "unvetted" of a basis not signed off
// included).
func reserveBasisWords(path string) string {
	if path == "" {
		return textNoReserveBasis
	}
	b, err := reserves.NewStatutory(path, true)
	if err != nil {
		return fmt.Sprintf(textCannotRead, filepath.Base(path))
	}
	if b.ReserveBasis == nil {
		return textNoReserveBasis
	}
	return sentenceStart(b.ReserveBasis.Name())
}

// The summaries of Liabilities' VM-20 group subpages (UP2c's pages), on
// their rows: what the valuation's file sets, in one line.

// vm20Choices are the valuation's VM-20 choices as the engine reads them.
func vm20Choices(vc *valuationCtx) reporting.ChapterChoices {
	return vc.setup.USStat.Chapters["vm20"]
}

func exclusionGroupsSummary(_ *Server, vc *valuationCtx) string {
	c := vm20Choices(vc)
	var parts []string
	if n := len(c.ExclusionGroups); n > 0 {
		parts = append(parts, countWords(n, "group", "groups"))
	} else {
		parts = append(parts, textGroupsBlank)
	}
	certified := map[string]bool{}
	for _, g := range append(slices.Clone(c.SetCertified), c.DetCertified...) {
		certified[g] = true
	}
	if n := len(certified); n > 0 {
		parts = append(parts, fmt.Sprintf("%d certified", n))
	}
	return strings.Join(parts, " · ")
}

func aggregationSummary(_ *Server, vc *valuationCtx) string {
	var sets []string
	for _, g := range vm20Choices(vc).Subgroups {
		if len(g.Blocks) > 0 {
			sets = append(sets, strings.Join(g.Blocks, " with "))
		}
	}
	if len(sets) == 0 {
		return textAggregationBlank
	}
	return strings.Join(sets, "; ")
}

func amountsSummary(_ *Server, vc *valuationCtx) string {
	n := 0
	for _, a := range vm20Choices(vc).Amounts {
		if a.Additional != 0 || a.PIMR != 0 {
			n++
		}
	}
	if n == 0 {
		return textAmountsBlank
	}
	return "Given for " + countWords(n, "group", "groups")
}

// prudentEstimateUsers are the model's valuations that take the
// sensitivity name of the sensitivities file path as their prudent
// estimate, each in words, with the way to its Liabilities (the
// Sensitivities page's read-back of that sensitivity).
func (s *Server) prudentEstimateUsers(path, name string) []map[string]string {
	out := []map[string]string{}
	st, err := valuationModelSettings(s.modelPath())
	if err != nil {
		return out
	}
	for _, v := range st.Reporting {
		setup, _, err := reporting.ReadSetup(v.File, v.Name)
		if err != nil {
			continue
		}
		for _, c := range setup.USStat.Chapters {
			if c.PrudentEstimate == "" {
				continue
			}
			file, sens := sensitivityChoice(filepath.Dir(setup.File), c.PrudentEstimate)
			if c.PrudentEstimateName != "" {
				sens = c.PrudentEstimateName
			}
			if sens != name || filepath.Clean(file) != filepath.Clean(path) {
				continue
			}
			out = append(out, map[string]string{"text": fmt.Sprintf(textPEUsedBy, valuationLabel(v.Name, setup.Regime)),
				"href": "#/valuation/" + url.PathEscape(v.Name) + "/" + vsecLiabilities})
		}
	}
	return out
}
