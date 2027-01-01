package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"spotgrab95/internal/server"
	"strings"
	"testing"

	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
)

func post(s *server.Server, body, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/save", strings.NewReader(body))
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestSave(t *testing.T) {
	const origin = "http://127.0.0.1:8765"
	var dir string
	s := server.New("dist", func(ctx context.Context, tr model.Track, root string, f media.Format) (string, error) {
		if tr.Title == "one" || tr.Title == "error" {
			dir = root
		}
		if tr.Title == "error" {
			return "", errors.New("test error")
		}
		p := filepath.Join(root, "audio."+f.Ext)
		return p, os.WriteFile(p, []byte("fixture"), 0600)
	})
	b := `{"format":"mp3","tracks":[{"title":"one"}]}`
	if post(s, b, "").Code != 403 || post(s, strings.Replace(b, "mp3", "xyz", 1), origin).Code != 400 || post(s, strings.Replace(b, "one", "error", 1), origin).Code != 502 {
		t.Fatal("bad status")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("failed export not cleaned")
	}
	w := post(s, b, origin)
	if w.Code != 200 || w.Body.String() != "fixture" {
		t.Fatal(w.Body.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("temporary files left behind")
	}
	w = post(s, `{"format":"flac","tracks":[{"title":"../foo"},{"title":"two"}]}`, origin)
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
	for _, entry := range z.File {
		if strings.ContainsAny(entry.Name, "/\\") {
			t.Fatal(entry.Name)
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil || string(data) != "fixture" {
			t.Fatal(err)
		}
	}
}
