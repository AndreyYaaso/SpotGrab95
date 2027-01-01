package install

import "strings"

// pathContains reports whether dir is already listed in a PATH-style string.
func pathContains(list, dir, sep string) bool {
	for _, p := range strings.Split(list, sep) {
		if samePathEntry(p, dir) {
			return true
		}
	}
	return false
}

// appendEnvPath returns list with dir appended unless it is already present.
func appendEnvPath(list, dir, sep string) string {
	if pathContains(list, dir, sep) {
		return list
	}
	list = strings.TrimRight(list, sep)
	if list == "" {
		return dir
	}
	return list + sep + dir
}

// removeEnvPath returns list without entries matching dir, preserving the order.
func removeEnvPath(list, dir, sep string) string {
	var kept []string
	for _, p := range strings.Split(list, sep) {
		if strings.TrimSpace(p) == "" || samePathEntry(p, dir) {
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, sep)
}
