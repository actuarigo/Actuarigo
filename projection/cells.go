package projection

// New business cells: the model point templates of a sales plan
// (internal/runner/newbusiness.go), read through the line's own in-force
// layout so that its column names, code tables and scales apply.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Cell is one row of a cells file: a policy at issue, and its weight (its
// share of each period's issues before the weights are normalized).
type Cell struct {
	Row        int // 1-based data row
	Weight     float64
	ModelPoint ModelPoint // no ID or issue date; PolicyCount unused
}

// CellStateFields are the in-force fields that hold a policy's state at the
// valuation date (or, first_payment_date, a date rather than a term): a
// cell is a policy at issue, so a cells file leaves them blank. An account
// value at issue is the premium paid into it.
var CellStateFields = []string{"account_value", "minimum_cash_value", "strategy_values", "term_months_elapsed", "strategy_term_returns_to_date",
	"annuitant_status", "first_payment_date", "payments_to_date", "payment_basis", "pua_face", "dividend_accumulations", "premium_credit",
	"strategy_current_rates", "sg_status", "shadow_account_value", "sg_premiums_paid", "sg_minimum_due", "sg_deficit",
	"glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age", "guaranteed_fund", "increased_face", "credited_rate", "loan_balance", "loan_rate"}

// ReadCells reads a cells file: a delimited file with a header row in the
// in-force layout l, whose columns are the layout's less id and issue_date,
// plus weight. policy_count may be left out (the plan sets the counts), and
// so may the CellStateFields' columns (they are blank). The
// layout must map its fields by column name (or as constants), and each row
// is checked against the product and basis as an in-force record is. In
// the built-in standard layout (StandardLayout) a field whose column the
// file does not have is unmapped.
func ReadCells(r io.Reader, l *InforceLayout, product string, b *assumptions.Basis) ([]Cell, error) {
	if l.FixedWidth || !l.Header {
		return nil, fmt.Errorf("layout %q (%s) is not a delimited file with a header row: a cells file is read by its column names", l.Name, l.SourceFile)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	header, err := cellsHeader(data, l)
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	weightCol, ok := col["weight"]
	if !ok {
		return nil, errors.New("cells file has no weight column (each cell's share of the plan's issues)")
	}
	if l.Standard() {
		// The built-in standard layout maps every field by its name: the
		// fields whose column the file does not have are unmapped (the
		// state fields stay mapped, to be read blank, below).
		var absent []string
		for _, m := range l.Mappings() {
			keep := m.Field == "id" || m.Field == "issue_date" || m.Field == "policy_count" || slices.Contains(CellStateFields, m.Field)
			if _, ok := col[strings.ToLower(m.Column)]; !ok && !keep {
				absent = append(absent, m.Field)
			}
		}
		l = &InforceLayout{l.Without(absent...)}
	}
	cl := &InforceLayout{l.Copy()}
	var errs []error
	stateCol := map[int]string{} // header index -> field, for the fields a cell leaves blank
	for _, m := range l.Mappings() {
		if m.List != nil {
			continue // a constant list
		}
		if len(m.Columns) > 0 {
			// A list read from several columns is in the file when one of
			// them is (the reader names any missing).
			var in []int
			for _, c := range m.Columns {
				if i, ok := col[strings.ToLower(strings.TrimSpace(c))]; ok {
					in = append(in, i)
				}
			}
			if len(in) == 0 && slices.Contains(CellStateFields, m.Field) {
				cl.SetConstant(m.Field, "")
			}
			if slices.Contains(CellStateFields, m.Field) {
				for _, i := range in {
					stateCol[i] = m.Field
				}
			}
			continue
		}
		if m.Constant == nil && m.Column == "" {
			errs = append(errs, fmt.Errorf("layout %q maps %s by position: a cells file is read by its column names, so map every field by column", l.Name, m.Field))
			continue
		}
		column := strings.ToLower(m.Column)
		_, inFile := col[column]
		inFile = inFile && column != ""
		switch m.Field {
		case "id":
			if inFile {
				errs = append(errs, fmt.Errorf("cells file has column %q (id): a cell has none (a new issue's id is <cell row>_<YYYYMM>)", column))
			}
			cl.SetConstant(m.Field, "cell")
		case "issue_date":
			if inFile {
				errs = append(errs, fmt.Errorf("cells file has column %q (issue_date): the plan sets the issue dates", column))
			}
			cl.SetConstant(m.Field, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Format(l.GoDateLayout(m.Field))) // a placeholder
		case "policy_count":
			if !inFile {
				cl.SetConstant(m.Field, "1") // the plan sets the counts
			} else if m.Blank == nil {
				cl.SetBlank(m.Field, "1") // a blank count, as a left-out column
			}
		default:
			if !inFile && m.Constant == nil && slices.Contains(CellStateFields, m.Field) {
				cl.SetConstant(m.Field, "") // blank, as it must be
			}
		}
		if inFile && slices.Contains(CellStateFields, m.Field) {
			stateCol[col[column]] = m.Field
		}
	}
	for _, a := range l.AttributeMappings() {
		if a.Constant == nil && a.Column == "" {
			errs = append(errs, fmt.Errorf("layout %q maps attribute %s by position: a cells file is read by its column names, so map every attribute by column", l.Name, a.Field))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	// A column the layout names that the cells file lacks refuses it, as
	// before the in-force files' absent-column rule: the cells are the
	// plan's own (newInforceReader).
	ir, err := newInforceReader(bytes.NewReader(data), cl, false)
	if err != nil {
		return nil, fmt.Errorf("cells file: %w", err)
	}
	ir.r.SetKey(-1) // every cell has the same placeholder id
	ir.cells = true
	ir.SetBasis(b) // first: a rate_per_1000 premium's cells need no modal_premium
	if err := ir.SetProduct(product); err != nil {
		return nil, err
	}
	var weight string
	var state []string
	ir.r.OnRow(func(row []string) {
		weight, state = "", state[:0]
		if weightCol < len(row) {
			weight = strings.TrimSpace(row[weightCol])
		}
		for i, name := range stateCol {
			if i < len(row) && strings.TrimSpace(row[i]) != "" {
				state = append(state, name)
			}
		}
	})
	var cells []Cell
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Keeps the row numbers; every bad cell is listed (everyBadRow).
			msg := strings.Replace(err.Error(), " bad in-force rows (run with -reject-rows to skip them):", " bad cells:", 1)
			return nil, errors.New(strings.ReplaceAll(msg, "in-force line", "cells line"))
		}
		row := len(cells) + 1
		if len(state) > 0 {
			names, verb, them := strings.Join(slices.Sorted(slices.Values(state)), ", "), "describe", "them"
			if len(state) == 1 {
				verb, them = "describes", "it"
			}
			return nil, fmt.Errorf("cells line %d: %s %s a policy already in force (state at the valuation date); a cell is a policy at issue, so leave %s blank", ir.r.Line(), names, verb, them)
		}
		w, err := yamlx.ParseFinite(weight)
		if err != nil {
			return nil, fmt.Errorf("cells line %d: weight %q is not a %s", ir.r.Line(), weight, yamlx.Number(err))
		}
		if err := yamlx.NonNegative(fmt.Sprintf("cells line %d: weight", ir.r.Line()), w); err != nil {
			return nil, err
		}
		mp.ID, mp.IssueDate, mp.PolicyCount = "", time.Time{}, 0
		cells = append(cells, Cell{Row: row, Weight: w, ModelPoint: mp})
	}
	if len(cells) == 0 {
		return nil, errors.New("cells file has no cells")
	}
	return cells, nil
}

// cellsHeader is the header row of a cells file, after the layout's rows to
// skip.
func cellsHeader(data []byte, l *InforceLayout) ([]string, error) {
	cr := yamlx.NewCSVReader(bytes.NewReader(data))
	cr.Comma, cr.FieldsPerRecord = l.Delimiter, -1
	for i := 0; i <= l.SkipRows; i++ {
		row, err := cr.Read()
		if err != nil {
			return nil, fmt.Errorf("cells file: reading header: %w", err)
		}
		if i == l.SkipRows {
			return row, nil
		}
	}
	return nil, nil
}
