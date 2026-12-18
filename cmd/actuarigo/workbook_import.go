package main

// actuarigo workbook import|reimport (XL2b, D11, D17, P5): a workbook's
// tables into the model, a thin layer over internal/modeltables, the code
// the GUI's Import from Excel… and Re-import from a workbook… call. The
// report is printed as the package gives it (the loud section first, its
// heading in capitals, D10); --apply writes it, --overwrite-edits beside it
// when tables edited in Actuarigo would be overwritten.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

const workbookImportUsage = "actuarigo workbook import -model PROJECTION.yaml [-v] [--apply [--overwrite-edits]] NEW.xlsx, " +
	"or actuarigo workbook reimport -model PROJECTION.yaml [-v] [--apply [--overwrite-edits]] OLD.xlsx [NEW.xlsx]"

// workbookImportCommand runs actuarigo workbook import|reimport on its
// arguments (workbookCommand sends them here).
func workbookImportCommand(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "import" && args[0] != "reimport") {
		return errors.New("usage: " + workbookImportUsage)
	}
	verb := args[0]
	fs := flag.NewFlagSet("workbook "+verb, flag.ContinueOnError)
	model := fs.String("model", "", "the model's projection YAML: the tables are imported into its tables")
	verbose := fs.Bool("v", false, "name the unchanged tables too")
	apply := fs.Bool("apply", false, "import the tables (without it the report is printed and nothing changes)")
	overwrite := fs.Bool("overwrite-edits", false, "with --apply: overwrite tables edited in Actuarigo since they were recorded")
	fs.SetOutput(out)
	// Flags may come before or after the workbooks.
	var pos []string
	rest := args[1:]
	for {
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if *model == "" || len(pos) == 0 || (verb == "import" && len(pos) != 1) || len(pos) > 2 {
		return errors.New("usage: " + workbookImportUsage)
	}
	if *overwrite && !*apply {
		return errors.New("--overwrite-edits goes with --apply: " + workbookImportUsage)
	}
	root, err := modelRoot(*model)
	if err != nil {
		return err
	}
	tables, err := cliModelTables(*model)
	if err != nil {
		return err
	}
	req := modeltables.ImportRequest{Root: root, Tables: tables}
	req.Workbook = pos[0]
	if verb == "reimport" {
		req.Old = filepath.Base(pos[0])
		if len(pos) == 2 {
			req.Workbook = pos[1]
		}
	}
	if abs, err := filepath.Abs(req.Workbook); err == nil {
		req.Workbook = abs
	}
	if !*apply {
		rep, err := modeltables.PlanImport(modeltables.Disk, req)
		if err != nil {
			return err
		}
		printReport(out, rep, *verbose)
		if rep.ToApply+rep.Moved > 0 {
			hint := "To import, run again with --apply."
			if rep.HasUnverifiedChanges() {
				hint = "To approve overwriting the listed tables, run again with --apply --overwrite-edits."
			} else if rep.Edited > 0 {
				hint = "To import, run again with --apply --overwrite-edits: the edited tables above are overwritten."
			}
			fmt.Fprintln(out, hint)
		}
		return unreadableErr(rep)
	}
	res, err := modeltables.ApplyImport(modeltables.Disk, req, *overwrite)
	if res != nil {
		printReport(out, res.Report, *verbose)
	}
	if err != nil {
		return err
	}
	if res.Stopped {
		return errors.New(res.Words + " Run again with --apply --overwrite-edits to overwrite them.")
	}
	fmt.Fprintln(out, res.Words)
	for _, f := range res.Written {
		fmt.Fprintln(out, "  "+filepath.ToSlash(relFrom(root, f)))
	}
	return unreadableErr(res.Report)
}

// unreadableErr is the error that makes the command exit non-zero when any
// tab could not be read (a script notices).
func unreadableErr(rep *modeltables.ImportReport) error {
	if rep.Unreadable == 0 {
		return nil
	}
	return fmt.Errorf("%d of the workbook's tabs could not be read (listed under Can't be read)", rep.Unreadable)
}

// printReport prints the report as given: its title, then each section,
// the loud one's heading in capitals; with verbose the names said on
// request (the unchanged tables).
func printReport(out io.Writer, rep *modeltables.ImportReport, verbose bool) {
	fmt.Fprintln(out, rep.Title)
	for _, s := range rep.Sections {
		fmt.Fprintln(out)
		head := s.Heading
		if s.Loud {
			head = strings.ToUpper(head)
		}
		fmt.Fprintln(out, head)
		for _, l := range s.Lines {
			fmt.Fprintln(out, "  "+l.Text)
			for _, sub := range l.Sub {
				fmt.Fprintln(out, "    "+sub)
			}
		}
		if verbose {
			for _, m := range s.More {
				fmt.Fprintln(out, "    "+m)
			}
		}
	}
	fmt.Fprintln(out)
	if rep.Nothing != "" {
		fmt.Fprintln(out, rep.Nothing)
	}
}

// cliModelTables are the model's tables the import matches among, the
// GUI's list (modeltables.ImportTables: the files the model's documents
// name and every CSV under its tables/ folder). Used by is not said here:
// its words are the GUI's pages' labels.
func cliModelTables(model string) ([]modeltables.ModelTable, error) {
	proj, err := filepath.Abs(model)
	if err != nil {
		return nil, err
	}
	return modeltables.ImportTables(modeltables.DiskReader, proj)
}

// relFrom is p from root where it is inside it, else p.
func relFrom(root, p string) string {
	if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return p
}
