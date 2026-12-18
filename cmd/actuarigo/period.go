package main

// actuarigo period: a reporting period's life from the command line
// (VB01_6a): new, run, refresh, sign, verify, list, reopen (VB01_13b), of one of the
// model's valuations (EB2a: -valuation NAME, left out when the model lists
// one). Behind the model's valuations: list; the GUI's period page (VB02)
// calls the same functions (reporting/period).

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// inputFlags collect -input ROLE=FILE, repeatable.
type inputFlags map[string][]string

func (f inputFlags) String() string { return "" }
func (f inputFlags) Set(v string) error {
	role, file, ok := strings.Cut(v, "=")
	if !ok || role == "" || file == "" {
		return fmt.Errorf("-input %q: ROLE=FILE (a snapshot source the model does not name: market, holdings, assumptions, actuals, tables)", v)
	}
	f[role] = append(f[role], file)
	return nil
}

// listFlag collects a repeatable flag's values.
type listFlag []string

func (f *listFlag) String() string     { return strings.Join(*f, ",") }
func (f *listFlag) Set(v string) error { *f = append(*f, v); return nil }

// periodCommand runs the period subcommand on its arguments.
func periodCommand(args []string, out io.Writer) error {
	usage := "usage: actuarigo period new|run|refresh|sign|verify|list -model PROJECTION.yaml [-valuation NAME] [-date YYYY-MM-DD] [-refresh] [-prior YYYY-MM-DD] [-by NAME] [-input ROLE=FILE ...] [-opening BALANCES.csv] [-protect DIR ...], or actuarigo period reopen -model PROJECTION.yaml [-valuation NAME] -reason TEXT YYYY-MM-DD"
	if len(args) == 0 {
		return errors.New(usage)
	}
	verb := args[0]
	fs := flag.NewFlagSet("period "+verb, flag.ContinueOnError)
	model := fs.String("model", "config/projection.yaml", "the model's projection YAML (its valuations: list names the valuations)")
	valuation := fs.String("valuation", "", "the valuation, by its name in the model's valuations: list (may be left out when the model lists one)")
	date := fs.String("date", "", "the close's date, its valuation date, YYYY-MM-DD (new: default the valuation's first_valuation_date)")
	prior := fs.String("prior", "", `new: the prior period's date, or "none" for a first period or a one-off valuation (default none)`)
	by := fs.String("by", "", "sign: the name of who signs the period off")
	reason := fs.String("reason", "", "reopen: why the signed period is re-opened (kept in its period.yaml history)")
	nonforfeiture := fs.String("nonforfeiture", "", `new: nonforfeiture basis YAML, or "none" (default the reporting setup's nonforfeiture:, else none)`)
	opening := fs.String("opening", "", "new: an opening balances import (a balances.csv) for a first period, or for a basis the prior does not carry")
	financials := fs.String("financials", "", `new: financial statement assumptions YAML, or "none" (default the reporting setup's financials:, else none)`)
	refresh := fs.Bool("refresh", false, "run: take the model's current files into the open close first (what period refresh does), then run")
	inputs := inputFlags{}
	fs.Var(inputs, "input", "new: ROLE=FILE, a snapshot source the model does not name (market, holdings, assumptions, actuals, tables); repeatable")
	var protect listFlag
	fs.Var(&protect, "protect", "sign: a projection output folder sharing the run store, whose run_manifest.yaml names stored results sign-off's retention keeps; repeatable")
	fs.SetOutput(out)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	// reopen takes the period's date as its argument (or -date).
	if verb == "reopen" && fs.NArg() == 1 && *date == "" {
		*date = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return fmt.Errorf("unexpected %q: %s", fs.Arg(0), usage)
	}
	set, err := projection.LoadSettings(*model)
	if err != nil {
		return err
	}
	setup, err := period.LoadValuation(set, *valuation)
	if err != nil {
		return err
	}
	options := session.Options(version, out, protect)
	// The close's results workbook (VX), built from the valuation pages'
	// own exhibits.
	options.Exhibits = gui.Workbooks{Version: version}
	f, err := period.Open(setup, *model, options)
	if err != nil {
		return err
	}
	needDate := func() (string, error) {
		if *date == "" {
			return "", errors.New("give the period's -date YYYY-MM-DD")
		}
		return *date, nil
	}
	switch verb {
	case "new":
		// The close's date: -date, else the valuation's own first date
		// (first_valuation_date); never the model's (PJ1a).
		d := *date
		if d == "" {
			d = setup.FirstDate
		}
		if d == "" {
			return errors.New("give the period's -date YYYY-MM-DD: the valuation gives no first valuation date")
		}
		p, err := f.New(period.Model{Projection: *model, Nonforfeiture: *nonforfeiture, Financials: *financials, Files: inputs, Opening: *opening}, d, *prior)
		if err != nil {
			return err
		}
		in, err := p.Inputs()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Period %s (%s) created in %s: %d input files snapshotted into %s.\n", p.Date, p.Meta.Label, p.Dir, len(in), f.StoreDir)
	case "run":
		d, err := needDate()
		if err != nil {
			return err
		}
		p, err := f.Get(d)
		if err != nil {
			return err
		}
		if *refresh {
			if err := refreshClose(out, p, setup.Name); err != nil {
				return err
			}
		} else if ch, err := p.InputsChanged(); err == nil && len(ch) > 0 {
			fmt.Fprintf(out, "Inputs changed since the snapshot (%d files, such as %s); this run reads the snapshot (period refresh, or run -refresh, takes them).\n", len(ch), ch[0].File)
		}
		res, err := p.Run(context.Background())
		if err != nil {
			return err
		}
		if err := res.Report.Text(out); err != nil {
			return err
		}
		fmt.Fprintf(out, "Period %s run: %d requirement(s) open, %d node(s) failed or skipped (%s).\n", d, len(res.Open), len(res.Failed), period.RequirementsFile)
		for _, s := range res.Open {
			fmt.Fprintln(out, "  "+s)
		}
		for _, s := range res.Failed {
			fmt.Fprintln(out, "  failed: "+s)
		}
		if res.WorkbookNotWritten != "" {
			fmt.Fprintln(out, res.WorkbookNotWritten)
		}
		// A close with a failure exits as failed (IV1a, D1): the report
		// and the lines above first, then this, the command's last line.
		if err := res.Failure(d); err != nil {
			// The refused file as the user names it: from the working
			// folder when it is under it.
			if f, ok := err.(*period.CloseFailed); ok && f.File != "" {
				if wd, werr := os.Getwd(); werr == nil {
					if rel, rerr := filepath.Rel(wd, f.File); rerr == nil && filepath.IsAbs(f.File) && !strings.HasPrefix(rel, "..") {
						f.File = filepath.ToSlash(rel)
					}
				}
			}
			return err
		}
	case "refresh":
		d, err := needDate()
		if err != nil {
			return err
		}
		p, err := f.Get(d)
		if err != nil {
			return err
		}
		if err := refreshClose(out, p, setup.Name); err != nil {
			return err
		}
	case "sign":
		d, err := needDate()
		if err != nil {
			return err
		}
		p, err := f.Get(d)
		if err != nil {
			return err
		}
		if err := p.Sign(*by); err != nil {
			return err
		}
		h, _ := p.Signed()
		fmt.Fprintf(out, "Period %s signed off by %s: %s (SIGNED %s).\n", d, strings.TrimSpace(*by), p.Dir, h)
	case "verify":
		d, err := needDate()
		if err != nil {
			return err
		}
		v, err := f.Verify(context.Background(), d)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Period %s reproduces: %d files the same to the bit.\n", d, v.Files)
	case "list":
		// From the index (Scan): needs_rerun is computed there, and the
		// chain's findings are said after the periods (VB01_13b).
		x, err := period.Scan(f.Dir)
		if err != nil {
			return err
		}
		if len(x.Periods) == 0 {
			fmt.Fprintf(out, "No periods in %s.\n", f.Dir)
		}
		for _, e := range x.Periods {
			line := fmt.Sprintf("%s  %-10s  %s", e.Date, e.Label, e.State)
			if e.Note != "" {
				line += ": " + e.Note
			}
			if e.Requirements > 0 {
				line += fmt.Sprintf(" (%d requirement(s) open)", e.Requirements)
			}
			fmt.Fprintln(out, line)
		}
		for _, fd := range x.Findings {
			fmt.Fprintf(out, "%s: %s\n", fd.Level, fd.Text)
		}
	case "reopen":
		d, err := needDate()
		if err != nil {
			return err
		}
		p, err := f.Reopen(d, *reason)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Period %s re-opened: %s. Run and sign it again; the periods after it need a re-run once it is signed.\n", d, p.Dir)
	default:
		return fmt.Errorf("unknown period command %q: %s", verb, usage)
	}
	return nil
}

// refreshClose takes the model's current files into the open close p, as the
// GUI's Run does (Period.RefreshFromModel), and says how many input files
// changed, the first few by name. A signed close is refused with Refresh's
// own message.
func refreshClose(out io.Writer, p *period.Period, valuation string) error {
	var ch []period.Change
	if p.Open() {
		var err error
		if ch, err = p.InputsChanged(); err != nil {
			return err
		}
	}
	if err := p.RefreshFromModel(valuation); err != nil {
		return err
	}
	if len(ch) == 0 {
		fmt.Fprintf(out, "No inputs changed.\n")
		return nil
	}
	var names []string
	for i, c := range ch {
		if i == 3 {
			break
		}
		names = append(names, c.File)
	}
	more := ""
	if len(ch) > len(names) {
		more = ", and more"
	}
	fmt.Fprintf(out, "Period %s refreshed: %d input file(s) changed (%s%s).\n", p.Date, len(ch), strings.Join(names, ", "), more)
	return nil
}
