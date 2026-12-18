package main

// actuarigo workbook export (XL2a, D17, P5): every table a model uses
// written to one workbook, a thin layer over internal/modeltables' Export,
// the code the GUI's Tables view calls (Export to Excel…).

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"text/tabwriter"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

const workbookUsage = "usage: actuarigo workbook export -model PROJECTION.yaml -out FILE.xlsx [-force], " + workbookImportUsage

// workbookCommand runs actuarigo workbook on its arguments.
func workbookCommand(args []string, out io.Writer) error {
	if len(args) > 0 && (args[0] == "import" || args[0] == "reimport") {
		return workbookImportCommand(args, out)
	}
	if len(args) == 0 || args[0] != "export" {
		return errors.New(workbookUsage)
	}
	fs := flag.NewFlagSet("workbook export", flag.ContinueOnError)
	model := fs.String("model", "", "the model's projection YAML: every table it uses is written")
	file := fs.String("out", "", "the workbook to write (.xlsx)")
	force := fs.Bool("force", false, "overwrite the workbook when it is already there")
	fs.SetOutput(out)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *model == "" || *file == "" || fs.NArg() > 0 {
		return errors.New(workbookUsage)
	}
	if _, err := modelRoot(*model); err != nil {
		return err
	}
	proj, err := filepath.Abs(*model)
	if err != nil {
		return err
	}
	dst, err := filepath.Abs(*file)
	if err != nil {
		return err
	}
	res, err := modeltables.Export(modeltables.DiskReader, modeltables.Disk, proj, dst, *force)
	if errors.Is(err, modeltables.ErrExists) {
		return fmt.Errorf("%s is already there: give -force to overwrite it", *file)
	}
	if res != nil {
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		for _, t := range res.Tabs {
			fmt.Fprintf(w, "%s\t%s\n", t.Sheet, t.From)
		}
		w.Flush()
		for _, n := range res.Notes {
			fmt.Fprintln(out, n)
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, res.Words)
	return nil
}
