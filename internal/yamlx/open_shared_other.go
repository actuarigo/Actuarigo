//go:build !windows

package yamlx

import "os"

func openShared(path string) (*os.File, error) { return os.Open(path) }
