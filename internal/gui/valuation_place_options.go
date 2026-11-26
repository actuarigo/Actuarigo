package gui

import (
	"fmt"
	"maps"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

const (
	vinCloseOption  = "close_option_pricing"
	vm20RiskFreeKey = "risk_free"
	vm20OptionBlank = "The floor reserve with no option cost"
)

func valuationOptionRows(s *Server, vc *valuationCtx, h valuationHome) []valuationHome {
	if !vc.membersKnown || vc.members.Empty || vc.plan == nil || vc.plan.Methods == nil {
		return nil
	}
	if len(s.valuationIndexNames(vc, projection.ProductTakesIndexedULOptionPricing)) == 0 {
		return nil
	}
	model, err := compile.PreviewModel(runner.Options{Projection: s.modelPath(), Reserves: "none", Nonforfeiture: "none", Financials: "none"}, vc.date, vc.setup.HorizonYears)
	if err != nil {
		return nil
	}
	names, err := compile.VM20OptionIndices(vc.setup, vc.plan, model, vc.members)
	if err != nil || len(names) == 0 {
		return nil
	}
	rows := []valuationHome{h}
	for _, index := range names {
		row := h
		row.Key, row.Label, row.Small = "indices."+index, index, ""
		row.Kind = vkRateLine
		row.Parts = []choiceItem{{Value: "volatility", Label: "Implied volatility"}, {Value: "dividend_yield", Label: "Dividend yield"}}
		rows = append(rows, row)
	}
	return rows
}

var vm20OptionPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		market := p.vc.setup.CloseOptionPricing(p.vc.date)
		if h.Kind == vkRate {
			if market.RiskFree == nil {
				return nil
			}
			return *market.RiskFree
		}
		return market.Indices[h.Label]
	},
	Row: func(_ *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		values, ok := raw.(reporting.IndexOptionRates)
		if !ok {
			return
		}
		r.Value = nil
		for i, part := range h.Parts {
			var val any
			if num := []*float64{values.Volatility, values.DividendYield}[i]; num != nil {
				val = *num
			}
			r.Members = append(r.Members, valuationMember{Name: part.Value, Label: part.Label, Value: val})
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		if h.Kind != vkRate {
			return fmt.Errorf(textNotEntered, h.Label)
		}
		var pricing reporting.OptionPricing
		if rate, ok := v.(float64); ok {
			pricing.RiskFree = &rate
		}
		if err := pricing.CheckRates(); err != nil {
			sv.Refuse(in, uiErr(err), false)
			return nil
		}
		sv.vm20OptionEdit().RiskFree = pricing.RiskFree
		return nil
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byPart map[string]any) error {
		if h.Kind != vkRateLine {
			return fmt.Errorf(textNotEntered, h.Label)
		}
		for k := range byPart {
			if k != "volatility" && k != "dividend_yield" {
				return fmt.Errorf(textNotEntered, h.Label)
			}
		}
		rates := sv.vc.setup.CloseOptionPricing(sv.vc.date).Indices[h.Label]
		for _, part := range h.Parts {
			value, sent := byPart[part.Value]
			if !sent {
				continue
			}
			var rate *float64
			if text := strings.TrimSpace(fmt.Sprint(value)); value != nil && text != "" {
				num, err := yamlx.ParseFinite(text)
				if err != nil {
					sv.Refuse(in, fmt.Sprintf(textNotFinite, part.Label, text), false)
					return nil
				}
				rate = &num
			}
			switch part.Value {
			case "volatility":
				rates.Volatility = rate
			case "dividend_yield":
				rates.DividendYield = rate
			}
		}
		pricing := reporting.OptionPricing{Indices: map[string]reporting.IndexOptionRates{h.Label: rates}}
		if err := pricing.CheckRates(); err != nil {
			sv.Refuse(in, uiErr(err), false)
			return nil
		}
		sv.vm20OptionEdit().Indices[h.Label] = rates
		return nil
	},
}

func (sv *valuationSaving) vm20OptionEdit() *reporting.OptionPricing {
	path := "at_close." + sv.vc.date + "." + reporting.CloseBlockKey + ".vm20." + reporting.CloseOptionPricingKey
	if whole, ok := lookupPath(sv.file, path).(wholeValue); ok {
		return whole.v.(*reporting.OptionPricing)
	}
	market := sv.vc.setup.CloseOptionPricing(sv.vc.date)
	market.Indices = maps.Clone(market.Indices)
	if market.Indices == nil {
		market.Indices = map[string]reporting.IndexOptionRates{}
	}
	putPath(sv.file, path, wholeValue{&market})
	return &market
}
