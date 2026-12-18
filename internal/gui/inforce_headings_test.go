package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// matchHeadings is the field the In-force file page's attach (headerMatch)
// reads from each heading of a file with the header row header, every
// catalog field wanted; "" for a heading it reads nothing from.
func matchHeadings(t *testing.T, header []string) map[string]string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inforce.csv")
	row := strings.TrimSuffix(strings.Repeat("1,", len(header)), ",")
	if err := os.WriteFile(p, []byte(strings.Join(header, ",")+"\n"+row+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat := projection.InforceCatalog()
	want := map[string]bool{}
	for _, f := range cat.Fields {
		want[f.Name] = true
	}
	_, _, _, matched, err := headerMatch(localFiles{}, p, "x", cat, want)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for field, cols := range matched {
		for _, c := range cols {
			got[c] = field
		}
	}
	return got
}

// writerHeadings are the header rows the program's own writers give an
// in-force file, by product type: the starter's generator
// (tools/starter/gen_starter.py: each block's header line, and Q1_HEADERS'
// renamed March payout file), and the roll-forward (-roll-months,
// internal/runner/rolled.go), which keeps the file's own headings and adds
// a column per changed field under the field's name (checked for every
// field in TestFieldNameHeadings). Each heading's field: its own name,
// but the payout annuity's single_premium, its premium.
var writerHeadings = []struct {
	product, writer string
	header          string
	field           map[string]string // a heading whose field is not its own name
}{
	{"whole_life", "gen_wl", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort", nil},
	{"term", "gen_term", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age", nil},
	{"preneed", "us_preneed", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age", nil},
	{"ul", "gen_ulsg", "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort", nil},
	{"fda", "gen_myga", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,credited_rate,cohort", nil},
	{"fda", "us_fda", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort,credited_rate", nil},
	{"fia", "gen_fia", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,strategies,strategy_values,strategy_current_rates,term_months_elapsed,cohort,strategy_term_returns_to_date", nil},
	{"fia", "rolled", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,strategies,strategy_values,strategy_current_rates,term_months_elapsed,cohort,strategy_term_returns_to_date,strategy_premium_allocation", nil},
	{"spia", "gen_spia", "id,plan_code,sex,issue_age,issue_date,policy_count,single_premium,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,cohort,joint_sex,joint_issue_age,survivor_pct,reduce_on,annuitant_status,payment_timing,first_payment_date,cola_rate,cola_type,refund_type,deferral_death_benefit,rop_interest,payments_to_date,payment_basis",
		map[string]string{"single_premium": "modal_premium"}},
	{"spia", "Q1_HEADERS", "id,plan_code,sex,issue_age,issue_date,policy_count,modal_premium,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,cohort,joint_sex,joint_issue_age,survivor_pct,reduce_on,annuitant_status,payment_timing,first_payment_date,cola_rate,cola_type,refund_type,deferral_death_benefit,rop_interest,payments_to_date,payment_basis", nil},
	{"spia", "rolled settlement", "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,benefit_type,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,deferral_months,rated_years,annuitant_status", nil},
}

// Every heading the program's own writers give an in-force file is read
// as the field it is when the file is chosen on the In-force file page.
func TestWriterHeadingsMatch(t *testing.T) {
	for _, w := range writerHeadings {
		header := strings.Split(w.header, ",")
		got := matchHeadings(t, header)
		for _, h := range header {
			want := h
			if f, ok := w.field[h]; ok {
				want = f
			}
			if got[h] != want {
				t.Errorf("%s (%s): heading %s read as %q, want %q", w.product, w.writer, h, got[h], want)
			}
		}
	}
}

// A column headed with a field's own name is read as that field: the
// roll-forward's added columns (one per field it changes, under the
// field's name) are read back as their fields.
func TestFieldNameHeadings(t *testing.T) {
	var names []string
	for _, f := range projection.InforceCatalog().Fields {
		names = append(names, f.Name)
	}
	got := matchHeadings(t, names)
	for _, n := range names {
		if got[n] != n {
			t.Errorf("heading %s read as %q", n, got[n])
		}
	}
}

// single_premium is a fallback heading for the premium: read only when no
// column is headed with the premium's name or one of its aliases, which
// keep their first-in-file-order rule. The page's suggestions
// (suggestColumns) read the same column as the attach.
func TestSinglePremiumFallback(t *testing.T) {
	cat := projection.InforceCatalog()
	for _, c := range []struct{ header, want string }{
		{"id,single_premium,modal_premium", "modal_premium"},
		{"id,modal_premium,single_premium", "modal_premium"},
		{"id,premium,modal_premium", "premium"},
		{"id,single_premium", "single_premium"},
		{"id,Single Premium", "Single Premium"},
	} {
		header := strings.Split(c.header, ",")
		got := ""
		for h, f := range matchHeadings(t, header) {
			if f == "modal_premium" {
				got = h
			}
		}
		if got != c.want {
			t.Errorf("%s: the premium read from %q, want %q", c.header, got, c.want)
		}
		cols := make([]sniffColumn, len(header))
		for i, h := range header {
			cols[i] = sniffColumn{Index: i, Name: h}
		}
		if i, ok := suggestColumns(cat, cols)["modal_premium"]; !ok || header[i] != c.want {
			t.Errorf("%s: the premium suggested from column %d (%v), want %q", c.header, i, ok, c.want)
		}
	}
}
