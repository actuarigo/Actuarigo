package main

// actuarigo table add and actuarigo library list|use (XL1b, D17, P5): the
// model's tables from the command line, each a thin layer over
// internal/modeltables, the code the GUI's Tables view calls (Add CSV
// files…, the Library's Add to this model).

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

const (
	tableUsage   = "usage: actuarigo table add -model PROJECTION.yaml [-folder SUBFOLDER] FILE.csv [FILE.csv ...]"
	libraryUsage = "usage: actuarigo library list [-model PROJECTION.yaml], or actuarigo library use -model PROJECTION.yaml PATH"
)

// modelRoot is the folder of the model whose projection file is model
// (modeltables.ModelFolder), refused when the file is not there.
func modelRoot(model string) (string, error) {
	abs, err := filepath.Abs(model)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(abs); err != nil || fi.IsDir() {
		return "", fmt.Errorf("the model's projection file %s cannot be found", model)
	}
	return modeltables.ModelFolder(abs), nil
}

// tableCommand runs actuarigo table on its arguments.
func tableCommand(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "add" {
		return errors.New(tableUsage)
	}
	fs := flag.NewFlagSet("table add", flag.ContinueOnError)
	model := fs.String("model", "", "the model's projection YAML: the CSV files are copied into its tables folder")
	folder := fs.String("folder", "", "a folder inside the model's tables folder to copy them into (named from it, such as lapse/vm20)")
	fs.SetOutput(out)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *model == "" || fs.NArg() == 0 {
		return errors.New(tableUsage)
	}
	root, err := modelRoot(*model)
	if err != nil {
		return err
	}
	var files []string
	for _, f := range fs.Args() {
		abs, err := filepath.Abs(f)
		if err != nil {
			return err
		}
		files = append(files, abs)
	}
	rep, err := modeltables.AddCSVs(modeltables.Disk, root, *folder, files)
	if err != nil {
		return err
	}
	for _, a := range rep.Files {
		if a.Link != "" {
			fmt.Fprintf(out, "%s (%s)\n", a.Words, a.Link)
		} else {
			fmt.Fprintln(out, a.Words)
		}
	}
	if rep.Refused > 0 {
		return fmt.Errorf("%d of %d files were not added", rep.Refused, len(rep.Files))
	}
	return nil
}

// libraryCommand runs actuarigo library on its arguments.
func libraryCommand(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "list" && args[0] != "use") {
		return errors.New(libraryUsage)
	}
	verb := args[0]
	fs := flag.NewFlagSet("library "+verb, flag.ContinueOnError)
	model := fs.String("model", "", "the model's projection YAML (list: say whether the model has each table; use: copy into its tables folder)")
	fs.SetOutput(out)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	root := ""
	if *model != "" {
		r, err := modelRoot(*model)
		if err != nil {
			return err
		}
		root = r
	}
	switch verb {
	case "list":
		if fs.NArg() > 0 {
			return fmt.Errorf("unexpected %q: %s", fs.Arg(0), libraryUsage)
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		head := "Path\tName\tKind\tFor"
		if root != "" {
			head += "\tIn this model"
		}
		fmt.Fprintln(w, head)
		for _, t := range modeltables.Library() {
			forWords := t.For
			if forWords == "" {
				forWords = "-"
			}
			line := strings.Join([]string{t.Path, t.Name, t.KindLabel, forWords}, "\t")
			if root != "" {
				switch in, same, _ := modeltables.InModel(modeltables.Disk, root, t); {
				case !in:
					line += "\tno"
				case same:
					line += "\tyes, the shipped table"
				default:
					line += "\tyes, its own version"
				}
			}
			fmt.Fprintln(w, line)
		}
		return w.Flush()
	default: // use
		if root == "" || fs.NArg() != 1 {
			return errors.New(libraryUsage)
		}
		t, ok := modeltables.LibraryAt(filepath.ToSlash(strings.TrimSpace(fs.Arg(0))))
		if !ok {
			return fmt.Errorf("the library has no table %s (actuarigo library list lists them)", fs.Arg(0))
		}
		u, err := modeltables.Use(modeltables.Disk, root, t, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s (%s)\n", u.Words, u.Link)
		return nil
	}
}
