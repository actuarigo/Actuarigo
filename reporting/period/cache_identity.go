package period

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"sync"
)

var executableIdentity struct {
	once sync.Once
	hash string
}

// Cache identity includes the actual executable: revision "unknown" and
// successive dirty builds are not distinct VCS identities. Hashing once also
// permits safe warm reuse by the same development/test executable. Failure to
// identify the binary disables node caching rather than sharing unknown data.
func nodeCacheIdentity(engine string) string {
	executableIdentity.once.Do(func() {
		path, err := os.Executable()
		if err != nil {
			return
		}
		fh, err := os.Open(path)
		if err != nil {
			return
		}
		defer fh.Close()
		hash := sha256.New()
		if _, err := io.Copy(hash, fh); err != nil {
			return
		}
		executableIdentity.hash = fmt.Sprintf("%x", hash.Sum(nil))
	})
	if executableIdentity.hash == "" {
		return ""
	}
	return engine + " binary " + executableIdentity.hash
}
