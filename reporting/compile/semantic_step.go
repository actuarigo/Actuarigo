package compile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// semanticMemberStep describes a computation independently of the folder
// where its frozen inputs were materialized. File fields come from the plan
// loader's own path declaration list, not a second list in the compiler.
func semanticMemberStep(fs *fstep) (json.RawMessage, error) {
	step := *fs.s
	step.File, step.Line = "", 0
	// Canonicalize disabled recovery only in this semantic copy. The shared
	// plan and its settings retain exactly what the user declared.
	if step.Run != nil && step.Run.Solve != nil {
		if _, set := step.Run.Solve.Args["earned_recovery"]; set {
			if mode, why := solveRecovery(step.Run.Solve); why == "" && mode == runner.EarnedRecoveryNone {
				run := *step.Run
				solve := *run.Solve
				solve.Args = map[string]any{}
				for k, v := range run.Solve.Args {
					if k != "earned_recovery" {
						solve.Args[k] = v
					}
				}
				if len(solve.Args) == 0 {
					solve.Args = nil
				}
				run.Solve = &solve
				step.Run = &run
			}
		}
	}
	if step.Derived != nil {
		derived := *step.Derived
		// The given spelling only supplies a grouping's name. Its resolved
		// Rules field below supplies the contents, regardless of work root.
		if derived.RulesGiven != "" {
			derived.RulesGiven = filepath.Base(derived.RulesGiven)
		}
		step.Derived = &derived
	}
	if step.Nested != nil {
		nested := *step.Nested
		// Loaded is loader state, not a step input; Plan is the declared file.
		nested.Loaded = nil
		step.Nested = &nested
	}
	body, err := json.Marshal(step)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, err
	}
	paths := map[string][]string{}
	for _, declaration := range plan.PathKeys {
		key, sentinels, _ := strings.Cut(declaration, ":")
		if key, ok := strings.CutPrefix(key, "steps[]."); ok && !strings.Contains(key, ".") {
			paths[strings.ReplaceAll(key, "_", "")] = strings.Split(sentinels, ",")
		}
	}
	var walk func(map[string]any) error
	walk = func(fields map[string]any) error {
		for key, v := range fields {
			if nested, ok := v.(map[string]any); ok {
				if err := walk(nested); err != nil {
					return err
				}
				continue
			}
			sentinels, declared := paths[strings.ToLower(strings.ReplaceAll(key, "_", ""))]
			if !declared {
				continue
			}
			if list, ok := v.([]any); ok {
				// A list of paths (asset_overlay, EB2b §1.1): each item.
				for i, item := range list {
					out, err := semanticPath(fs, key, item, sentinels)
					if err != nil {
						return err
					}
					list[i] = out
				}
				continue
			}
			out, err := semanticPath(fs, key, v, sentinels)
			if err != nil {
				return err
			}
			fields[key] = out
		}
		return nil
	}
	if err := walk(value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

// semanticPath is a path field's value in the semantic description: its
// file's hash, or a mark that it is absent; any other value (a setting
// reference, a sentinel, blank) as it is.
func semanticPath(fs *fstep, key string, v any, sentinels []string) (any, error) {
	path, text := v.(string)
	if !text || path == "" || strings.HasPrefix(path, "setting.") {
		return v, nil
	}
	for _, sentinel := range sentinels {
		if path == sentinel {
			return v, nil
		}
	}
	path = yamlx.Resolve(fs.p.Dir, path)
	hash, err := fileHash(path)
	if err != nil {
		// A path may disappear after loading. Its consumer reports the
		// scoped missing-input requirement; key construction must not turn
		// that into a failure of unrelated branches.
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{"file_absent": true}, nil
		}
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	return map[string]any{"file_sha256": hash}, nil
}
