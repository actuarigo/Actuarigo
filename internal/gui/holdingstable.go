package gui

// The portfolio's holdings table (AM5a): every holding of one portfolio as
// its files give it, read as a run reads them but undated (the portfolio
// alone as a pool, loadPortfolioAlone), with its record, principal shape,
// rating, par and maturity date. No projection's date is read (PJ1a §5):
// WAL, final principal and extensions are a run's (asset_holdings_eoy.csv).
//
//	GET /api/portfolios/holdings?name=   {rows, total, yellow_line_text, error}

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// holdingsTableRow is one holding in the table.
type holdingsTableRow struct {
	ID     string `json:"id"`
	Record string `json:"record"` // bonds, mortgages, structured, external
	// Shape is the principal shape (bullet, schedule, level_payment,
	// window; "" for an external asset); ScheduleFile reports a schedule
	// read from a principal schedule file ("schedule · file").
	Shape        string  `json:"shape"`
	ScheduleFile bool    `json:"schedule_file,omitempty"`
	Structure    string  `json:"structure,omitempty"` // cmbs, clo, abs
	Rating       string  `json:"rating"`
	Par          float64 `json:"par"`
	// Maturity is the maturity (a structured holding's window end) as the
	// file gives it; "" for an external asset, whose flows end it.
	Maturity string `json:"maturity"`
	// BelowLine: a structured holding rated below A (AM3d's yellow line).
	BelowLine   bool     `json:"below_line,omitempty"`
	Blocks      []string `json:"blocks,omitempty"`
	SBACategory string   `json:"sba_category,omitempty"`
	// SBACategoryText is the category in plain words ("Not eligible").
	SBACategoryText string `json:"sba_category_text,omitempty"`
}

type holdingsTableResp struct {
	Rows              []holdingsTableRow `json:"rows"`
	Total             int                `json:"total"` // every holding; Rows are the first MaxHoldingsTableRows
	YellowLineText    string             `json:"yellow_line_text"`
	Error             string             `json:"error,omitempty"`
	Reporting         bool               `json:"reporting,omitempty"`
	SBACategoryMapped bool               `json:"sba_category_mapped,omitempty"`
}

// portfolioRead is one portfolio's holdings as its files give them: the
// portfolio, the folder it was read in, the undated load and its holdings.
// Problem is why the holdings were not read ("" when they were).
type portfolioRead struct {
	Portfolio *portfolioForm
	Dir       string
	Config    *assets.Config
	Problem   string
}

// readHoldings reads the holdings of the model's portfolio name as the
// holdings table does (loadPortfolioAlone, undated); the holdings table and
// the block view (ST3a) draw from it.
func (s *Server) readHoldings(name string) (*portfolioRead, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	files := s.files()
	ps, _, err := modelAssets(files, model)
	if err != nil {
		return nil, err
	}
	var p *portfolioForm
	for i := range ps {
		if ps[i].Name == name {
			p = &ps[i]
		}
	}
	dir := filepath.Dir(model)
	read := &portfolioRead{Portfolio: p, Dir: dir}
	switch {
	case p == nil:
		return nil, errors.New("the model has no portfolio " + name)
	case p.Assumptions == "":
		read.Problem = "it has no assumptions file"
	default:
		c, err := loadPortfolioAlone(dir, *p, resolve(dir, p.Assumptions), s.holdingsDate())
		if err != nil {
			read.Problem = "as a run reads it, it does not load: " + uiErr(err)
			break
		}
		read.Config = c
	}
	return read, nil
}

func (s *Server) getHoldingsTable(r *http.Request) (any, error) {
	name := r.URL.Query().Get("name")
	read, err := s.readHoldings(name)
	if err != nil {
		return nil, err
	}
	files := s.files()
	out := holdingsTableResp{Rows: []holdingsTableRow{}, YellowLineText: assets.YellowLineMessage}
	var structure *projection.Structure
	// The Block column is structure, always read (ST3a); the SBA category
	// is a valuation input, read only with a reporting: key.
	out.Reporting = s.reportingOn()
	if _, inspected, _ := s.inspectStructure(); inspected != nil {
		structure = inspected.Structure
	}
	p, dir, c := read.Portfolio, read.Dir, read.Config
	if read.Problem != "" {
		out.Error = read.Problem
		return out, nil
	}
	{
		rows := c.Bonds
		out.Total = len(rows)
		below := map[string]bool{}
		for _, id := range c.Pool.YellowLine {
			below[id] = true
		}
		fromFile := scheduleFileIDs(files, dir, *p)
		if out.Reporting {
			for _, f := range p.holdings() {
				if !layout.Builtin(f.Layout) {
					if layout, err := assets.LoadLayout(resolve(dir, f.Layout)); err == nil && slices.Contains(layout.FieldNames(), "sba_category") {
						out.SBACategoryMapped = true
					}
				}
			}
		}
		for i := range rows[:min(len(rows), yamlx.MaxHoldingsTableRows)] {
			h := &rows[i]
			row := holdingsTableRow{ID: h.ID, Rating: h.Rating, Par: h.Par, BelowLine: below[h.ID], Record: h.Kind(), Shape: h.FileShape()}
			if h.Structured != nil {
				row.Structure = h.Structured.Structure
			}
			if !h.IsExternal() && !h.Maturity.IsZero() {
				row.Maturity = h.Maturity.Format(yamlx.DateLayout)
			}
			row.ScheduleFile = row.Shape == assets.ShapeSchedule && fromFile[h.ID]
			row.Blocks = holdingBlocks(structure, name, h.Segment)
			if out.Reporting {
				row.SBACategory = h.SBACategory.String()
				if row.SBACategory != "" {
					row.SBACategoryText = sbaCategoryWord(row.SBACategory)
				}
			}
			out.Rows = append(out.Rows, row)
		}
	}
	return out, nil
}

// scheduleFileIDs are the assets p's principal schedule files name.
func scheduleFileIDs(files Files, dir string, p portfolioForm) map[string]bool {
	ids := map[string]bool{}
	for _, f := range p.holdings() {
		fr := readAssetFile(files, dir, "holdings", f, time.Time{}) // the schedule files name assets: no field read from a table
		if fr.Record == assets.RecordPrincipalSchedule {
			for _, id := range fr.ids {
				ids[id] = true
			}
		}
	}
	return ids
}
