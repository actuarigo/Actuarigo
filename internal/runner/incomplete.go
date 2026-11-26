package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// IncompleteFile is in an output folder while a run writes it, and stays
// there, with the reason, when the run does not finish: the folder's files
// are then a mix of this run's and earlier ones. A run removes it as its
// last step. The output folder is never renamed or replaced (it may hold
// other lines' outputs, or the user's files), and each output file is
// written whole or not at all (outFile).
const IncompleteFile = "RUN_INCOMPLETE.txt"

// incompleteLead is the marker's text before the reason.
const incompleteLead = "if this file is still here, the run did not finish: "

// markIncomplete writes out's IncompleteFile as a run starts at began. done
// takes the run's error: it removes the file after a run that finished, or
// writes the reason into it, and returns the run's error (or the removal's).
func markIncomplete(out string, began time.Time) (done func(error) error, err error) {
	path := filepath.Join(out, IncompleteFile)
	write := func(reason string) error {
		text := fmt.Sprintf("This run started at %s; %s%s\n", began.Format("2006-01-02 15:04:05"), incompleteLead, reason)
		return yamlx.WriteFileAtomic(path, []byte(text), 0o644)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	if err := write("it was still running, or the program was closed before it finished"); err != nil {
		return nil, err
	}
	return func(runErr error) error {
		switch {
		case runErr == nil:
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		case errors.Is(runErr, context.Canceled):
			write("stopped by the user")
		default:
			msg, _, _ := strings.Cut(runErr.Error(), "\n") // an internal error's stack stays in the log
			write(msg)
		}
		return runErr
	}, nil
}

// IncompleteReason is why the run that left an IncompleteFile holding text
// did not finish.
func IncompleteReason(text []byte) string {
	t := strings.TrimSpace(string(text))
	if _, r, found := strings.Cut(t, incompleteLead); found {
		return r
	}
	return t
}
