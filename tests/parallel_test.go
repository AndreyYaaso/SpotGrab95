package tests

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"spotgrab95/internal/server"
	"sync/atomic"
	"testing"
	"time"

	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
)

// Use identical, offline latency for each item so network variance does not mask scheduling.
func BenchmarkPlaylist(b *testing.B) {
	s := server.New("dist", func(ctx context.Context, tr model.Track, dir string, f media.Format) (string, error) {
		time.Sleep(100 * time.Millisecond)
		p := filepath.Join(dir, "tone.mp3")
		return p, os.WriteFile(p, []byte("fixture"), 0600)
	})
	tracks := make([]model.Track, 9)
	root := b.TempDir()
	b.ResetTimer()
	for range b.N {
		if err := s.Archive(b.Context(), tracks, root, filepath.Join(root, "out.zip"), media.Formats["mp3"]); err != nil {
			b.Fatal(err)
		}
	}
}
func TestParallelOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var active, peak atomic.Int32
	third := make(chan struct{})
	s := server.New("dist", func(ctx context.Context, tr model.Track, dir string, f media.Format) (string, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); old < n && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		if tr.Title == "c" {
			close(third)
		} else if tr.Title == "a" {
			select {
			case <-third:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		p := filepath.Join(dir, "audio.mp3")
		return p, os.WriteFile(p, []byte(tr.Title), 0600)
	})
	root := t.TempDir()
	path := filepath.Join(root, "test.zip")
	tracks := []model.Track{{Title: "a"}, {Title: "b"}, {Title: "c"}, {Title: "d"}}
	if err := s.Archive(ctx, tracks, root, path, media.Formats["mp3"]); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 3 {
		t.Fatal("exceeded limit")
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != len(tracks) {
		t.Fatal("missing entries")
	}
	for i, entry := range z.File {
		if entry.Name[6:] != tracks[i].Title+".mp3" {
			t.Fatal(entry.Name)
		}
	}
}
func TestParallelFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	boom := errors.New("fixture failed")
	started := make(chan struct{})
	var running atomic.Int32
	s := server.New("dist", func(ctx context.Context, tr model.Track, dir string, f media.Format) (string, error) {
		running.Add(1)
		defer running.Add(-1)
		if tr.Title == "first" {
			close(started)
			<-ctx.Done()
			return "", ctx.Err()
		}
		select {
		case <-started:
			return "", boom
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	root := t.TempDir()
	err := s.Archive(ctx, []model.Track{{Title: "first"}, {Title: "second"}}, root, filepath.Join(root, "x.zip"), media.Formats["mp3"])
	if !errors.Is(err, boom) || running.Load() != 0 {
		t.Fatalf("failure: %v, active: %d", err, running.Load())
	}
}
