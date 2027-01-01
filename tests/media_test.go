package tests

import (
	"os/exec"
	"path/filepath"
	"spotgrab95/internal/media"
	"testing"

	"spotgrab95/internal/process"
)

func TestConversion(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "tone.wav")
	if _, err := process.Run(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.1", src); err != nil {
		t.Fatal(err)
	}
	for key, f := range media.Formats {
		dst := filepath.Join(dir, key+"."+f.Ext)
		if err := media.Convert(t.Context(), src, dst, f); err != nil {
			t.Fatal(err)
		}
		if _, err := process.Run(t.Context(), "ffmpeg", "-v", "error", "-xerror", "-i", dst, "-f", "null", "-"); err != nil {
			t.Fatal(key, err)
		}
	}
}
