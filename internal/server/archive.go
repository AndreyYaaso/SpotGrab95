package server

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"sync"

	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
)

const parallelism = 3

// Share the export limit across browser tabs, including single-track requests.
func (s Server) exportOne(ctx context.Context, t model.Track, dir string, f media.Format) (string, error) {
	if s.slots != nil {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.export(ctx, t, dir, f)
}

func (s Server) Archive(parent context.Context, tracks []model.Track, root, path string, f media.Format) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	z := zip.NewWriter(file)
	ctx, cancel := context.WithCancelCause(parent)
	var wg sync.WaitGroup
	defer func() { cancel(nil); wg.Wait() }()

	// Only start another item after the oldest one has been written.
	// This bounds the number of temporary files even if the first track stalls.
	type result struct{ dir, path string }
	ready := make([]chan result, len(tracks))
	start := func(i int) {
		ready[i] = make(chan result, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			dir, err := os.MkdirTemp(root, "item-")
			if err != nil {
				cancel(err)
				return
			}
			p, err := s.exportOne(ctx, tracks[i], dir, f)
			if err != nil {
				cancel(fmt.Errorf("track %d: %w", i+1, err))
				return
			}
			ready[i] <- result{dir, p}
		}()
	}
	for i := range min(parallelism, len(tracks)) {
		start(i)
	}
	for i, t := range tracks {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case item := <-ready[i]:
			if err := context.Cause(ctx); err != nil {
				return err
			}
			name := fmt.Sprintf("%03d - %s.%s", i+1, media.Filename(t), f.Ext)
			if err := writeEntry(ctx, z, name, item.path); err != nil {
				return err
			}
			if err := os.RemoveAll(item.dir); err != nil {
				return err
			}
			if next := i + parallelism; next < len(tracks) {
				start(next)
			}
		}
	}
	return z.Close()
}

func writeEntry(ctx context.Context, z *zip.Writer, name, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	entry, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	buf := make([]byte, 128*1024)
	for {
		if err = context.Cause(ctx); err != nil {
			return err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, err = entry.Write(buf[:n]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
