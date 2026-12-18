package gui

import (
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// projectionReportPrefixes distinguishes the projection runner's emitted
// CSVs from input files with similar names. The stable leading columns
// come from the output writers, before columns supplied by product features.
var projectionReportPrefixes = map[string][]string{
	"aggregate_cashflows.csv":         {"group,month,period_start,inforce_bom,deaths,lapses,"},
	"aggregate_summary.csv":           {"group,records,policies,pv_premiums,pv_death_benefits,"},
	"alm_metrics.csv":                 {"month,as_of,asset_pv,liability_pv,asset_duration,liability_duration,"},
	"asset_cashflows.csv":             {"month,as_of,par_eom,book_value_eom,accrued_eom,market_value_eom,"},
	"asset_holdings_eoy.csv":          {"month,as_of,asset_id,template,rating,par,book_value,accrued_interest,market_value,maturity_date,"},
	"asset_load_report.csv":           {"portfolio,role,file,layout,record,sha256,rows_read,rows_accepted,rows_rejected,asset_id\n"},
	"asset_rejected_records.csv":      {"file,line,reason,row\n"},
	"asset_trades.csv":                {"month,as_of,kind,holding,template,par,price,book_value,accrued_interest,"},
	"balance_sheet_annual.csv":        {"group,as_of,assets,reserves,total_liabilities,capital_and_surplus,gross_reserves,"},
	"balance_sheet_monthly.csv":       {"group,month,as_of,assets,reserves,total_liabilities,capital_and_surplus,gross_reserves,"},
	"earned_rate_solve.csv":           {"sensitivity,scenario,passes,largest_move,month,status\n"},
	"external_reconciliation.csv":     {"asset_id,scenario,month,as_of,"},
	"income_statement_annual.csv":     {"group,year,months,premiums,investment_income,death_benefits,surrenders,"},
	"income_statement_monthly.csv":    {"group,month,period_start,premiums,investment_income,death_benefits,surrenders,"},
	"intercompany_reconciliation.csv": {"deal,deal_name,ceding_lines,assumed_lines,month,period_start,ceded_premiums,"},
	"load_report.csv":                 {"section,key,value\nabout,counts,", "section,key,value\nassets,scale_to,"},
	"model_point_groups.csv":          {"id,model_point\n"},
	"opening_reconciliation.csv":      {"group,policies_projected,policies_ledger,", "line,policies_projected,policies_ledger,"},
	"policy_summary.csv":              {"id,plan_code,sex,issue_age,issue_date,effective_issue_date,face,face_growth,policy_count,"},
	"reinsurance_cashflows.csv": {
		"treaty,form,group,month,period_start,ceded_premiums,allowances,",
		"treaty,deal,form,group,month,period_start,ceded_premiums,allowances,",
		"treaty,form,reinsurer,group,month,period_start,ceded_premiums,allowances,",
		"treaty,deal,form,reinsurer,group,month,period_start,ceded_premiums,allowances,",
	},
	"reinsurance_deals.csv":   {"deal,treaty,reinsurer,form,lines,month,period_start,ceded_premiums,"},
	"rejected_records.csv":    {"line,reason,row\n"},
	"scenario_summary.csv":    {"scenario,group,reads_scenario,records,policies,"},
	"sensitivity_summary.csv": {"sensitivity,scenario,line,reprojected,extends_line_base,basis_name,"},
	"structure_summary.csv":   {"level,name,entity,fungibility,lines,segment,"},
	"run_inputs.csv":          {"role,file,size_bytes,modified,sha256\nprogram,actuarigo "},
	"run_log.txt":             {"actuarigo "},
	runner.IncompleteFile:     {"This run started at "},
}

const detailCSVPrefix = "month,period_start,policy_year,attained_age,qx_table,mortality_scalar,improvement_factor,mortality_additive,qx_annual,qx_monthly,"

// projectionResultFile matches a writer's signature anywhere in the model,
// including old output roots with no run record. A name alone is not proof.
func projectionResultFile(files Files, p string) bool {
	name := filepath.Base(p)
	if name == runner.ManifestFile {
		info, err := files.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		if fileHasPrefix(files, p, "# What each result of this run read, by input hash (run_inputs.csv lists the files).\n") {
			return true
		}
		if info.Size() > yamlx.MaxYAMLBytes {
			return false
		}
		m := readRunManifest(files, filepath.Dir(p))
		return m != nil && m.FormatVersion > 0 && m.Program != "" && len(m.Results) != 0
	}
	if name == "financial_statements.xlsx" {
		return isStatementWorkbook(files, p)
	}
	prefixes := projectionReportPrefixes[name]
	detail := strings.HasSuffix(name, "_cashflows.csv")
	if len(prefixes) == 0 && !detail {
		return isResultStoreFile(files, p)
	}
	if detail {
		prefixes = append(slices.Clone(prefixes), detailCSVPrefix)
	}
	return fileHasPrefix(files, p, prefixes...)
}

func fileHasPrefix(files Files, p string, prefixes ...string) bool {
	if len(prefixes) == 0 {
		return false
	}
	f, err := files.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [256]byte
	n, _ := io.ReadFull(f, b[:])
	for _, prefix := range prefixes {
		if strings.HasPrefix(string(b[:n]), prefix) {
			return true
		}
	}
	return false
}

func isStatementWorkbook(files Files, p string) bool {
	info, err := files.Stat(p)
	if err != nil {
		return false
	}
	f, err := files.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	r, ok := f.(io.ReaderAt)
	if !ok {
		return false
	}
	return runner.IsStatementWorkbook(r, info.Size())
}

// LCF entries and key receipts are identifiable in custom or retired stores.
// The runner's file fingerprints have their own hashed name and wire shape.
func isResultStoreFile(files Files, p string) bool {
	name := filepath.Base(p)
	shard := filepath.Dir(p)
	namespace := filepath.Dir(shard)
	for _, ext := range []string{".gob.gz", ".key.txt", ".txt"} {
		key, ok := strings.CutSuffix(name, ext)
		if !ok || !isResultHash(key) || filepath.Base(shard) != key[:2] {
			continue
		}
		switch {
		case ext == ".gob.gz" && filepath.Base(namespace) == "lcf":
			return fileHasPrefix(files, p, "actuarigo-lcf ")
		case ext == ".key.txt" && filepath.Base(namespace) == "lcf":
			return fileHasPrefix(files, p, "lcf 1\nengine ")
		case ext == ".txt" && filepath.Base(namespace) == "files" && filepath.Base(filepath.Dir(namespace)) == "lcf":
			f, err := files.Open(p)
			if err != nil {
				return false
			}
			defer f.Close()
			line, err := io.ReadAll(io.LimitReader(f, 128))
			fields := strings.Fields(string(line))
			if err != nil || len(line) == 128 || len(fields) != 3 || !isResultHash(fields[2]) {
				return false
			}
			size, sizeErr := strconv.ParseInt(fields[0], 10, 64)
			_, timeErr := strconv.ParseInt(fields[1], 10, 64)
			return sizeErr == nil && size >= 0 && timeErr == nil
		}
	}
	return false
}

func isResultHash(s string) bool {
	return len(s) == 64 && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f')
	}) < 0
}

// A reporting close has its own managed tree. The writer's period marker
// identifies it even if no current valuation names that close.
func isCloseHistory(files Files, dir string) bool {
	return fileHasPrefix(files, filepath.Join(dir, period.PeriodFile),
		"# The reporting period (actuarigo period): written by actuarigo, read by the period index.\n")
}

// Classify linked files by both spellings. In particular a result is not
// turned into an input just by giving its symlink a different extension.
func linkedResultFile(files Files, path string) bool {
	if projectionResultFile(files, path) {
		return true
	}
	real, err := filepath.EvalSymlinks(path)
	return err == nil && real != path && projectionResultFile(files, real)
}

func inCloseHistory(files Files, path string) bool {
	for d := path; filepath.Dir(d) != d; d = filepath.Dir(d) {
		if isCloseHistory(files, d) {
			return true
		}
	}
	return false
}
