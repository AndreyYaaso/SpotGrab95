package install

import (
	"runtime"
	"strings"
)

// normalizePathEntry trims whitespace and trailing separators from a PATH entry.
func normalizePathEntry(p string) string {
	p = strings.TrimSpace(p)
	return strings.TrimRight(p, `\/`)
}

// samePathEntry compares two PATH entries the way the current OS does.
func samePathEntry(a, b string) bool {
	a, b = normalizePathEntry(a), normalizePathEntry(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
