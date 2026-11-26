package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// maxFileNameID is the longest policy ID kept whole in a file name.
const maxFileNameID = 100

// fileNameOf maps a policy ID to a name that is safe in a file name on every
// system: it keeps A-Z, a-z, 0-9, '.', '_' and '-', puts '_' for anything
// else, and cuts it to maxFileNameID characters. When that changed the ID,
// or the ID is a name Windows reserves (CON, PRN, AUX, NUL, COM1-COM9,
// LPT1-LPT9, in any case, with or without an extension), it appends "-" and
// the first 8 hex digits of the ID's SHA-256, so two IDs never share a file.
// An ID such as "../x" therefore never leaves the output folder.
func fileNameOf(id string) string {
	b := []byte(id)
	for i, c := range b {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			b[i] = '_'
		}
	}
	name := string(b[:min(len(b), maxFileNameID)])
	if name == id && !windowsReserved(name) {
		return name
	}
	sum := sha256.Sum256([]byte(id))
	return name + "-" + hex.EncodeToString(sum[:4])
}

// windowsReserved reports whether name, up to its first '.', is a device name
// Windows reserves.
func windowsReserved(name string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9'
}
