package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnvPath(t *testing.T) {
	sep := ";"
	if runtime.GOOS != "windows" {
		sep = ":"
	}
	dir := filepath.Join("home", "user", ".local", "bin")
	other := filepath.Join("usr", "bin")
	list := other + sep + dir
	if !pathContains(list, dir, sep) {
		t.Fatal("existing entry not found")
	}
	if got := appendEnvPath(list, dir, sep); got != list {
		t.Fatalf("duplicate entry added: %q", got)
	}
	if got := appendEnvPath(other, dir, sep); got != other+sep+dir {
		t.Fatalf("append failed: %q", got)
	}
	if got := appendEnvPath("", dir, sep); got != dir {
		t.Fatalf("append to empty list failed: %q", got)
	}
	if got := removeEnvPath(list, dir, sep); got != other {
		t.Fatalf("remove failed: %q", got)
	}
	if got := removeEnvPath(other+sep+dir+sep, dir, sep); got != other {
		t.Fatalf("remove with trailing separator failed: %q", got)
	}
}

func TestFindSourceRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cmd", "spotgrab"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module spotgrab95\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "spotgrab", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := findSourceRoot(nested)
	if err != nil {
		t.Fatal(err)
	}
	if !samePathEntry(got, root) {
		t.Fatalf("got %q, want %q", got, root)
	}
	if _, err := findSourceRoot(t.TempDir()); err == nil {
		t.Fatal("expected an error outside the repository")
	}
}

func TestBanner(t *testing.T) {
	lines := strings.Split(Banner, "\n")
	if len(lines) != 8 {
		t.Fatalf("banner has %d lines, want 8", len(lines))
	}
	for _, line := range lines {
		if !strings.ContainsAny(line, `_|\`) {
			t.Fatalf("unexpected banner line: %q", line)
		}
	}
}
