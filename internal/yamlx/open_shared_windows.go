package yamlx

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func openShared(path string) (*os.File, error) {
	if path == "" {
		return nil, &os.PathError{Op: "open", Path: path, Err: syscall.ENOENT}
	}
	name := path
	// Preserve support for long local and UNC paths when calling CreateFile
	// directly instead of going through os.Open's internal path conversion.
	if !strings.HasPrefix(name, `\\?\`) && !strings.HasPrefix(name, `\\.\`) {
		absolute, err := filepath.Abs(name)
		if err != nil {
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		}
		if len(absolute) >= 248 {
			if strings.HasPrefix(absolute, `\\`) {
				name = `\\?\UNC\` + absolute[2:]
			} else {
				name = `\\?\` + absolute
			}
		}
	}
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
