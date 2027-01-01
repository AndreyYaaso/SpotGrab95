package server

import (
	"encoding/json"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
	"spotgrab95/internal/spotify"
	"spotgrab95/internal/youtube"
)

func reply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"detail": msg})
}
func (s Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != "127.0.0.1:8765" {
		fail(w, 403, "Invalid host")
		return
	}
	if r.Method == "POST" && r.URL.Path == "/save" {
		if r.Header.Get("Origin") != "http://"+r.Host {
			fail(w, 403, "Invalid origin")
			return
		}
		s.save(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		fail(w, 405, "Method not allowed")
		return
	}
	q := r.URL.Query()
	ctx := r.Context()
	switch r.URL.Path {
	case "/":
		http.ServeFile(w, r, filepath.Join(s.assets, "index.html"))
	case "/style.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		http.ServeFile(w, r, filepath.Join(s.assets, "style.css"))
	case "/app.js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		http.ServeFile(w, r, filepath.Join(s.assets, "app.js"))
	case "/resolve":
		kind, key, err := spotify.Resolve(ctx, q.Get("url"))
		if err != nil {
			fail(w, 404, "Not a Spotify track or playlist link")
			return
		}
		reply(w, 200, map[string]string{"kind": kind, "key": key})
	case "/candidates":
		t := model.Track{Title: strings.TrimSpace(q.Get("title")), Artist: q.Get("artist")}
		if t.Title == "" || !media.Valid(t) {
			fail(w, 400, "Invalid track")
			return
		}
		t.Seconds, _ = strconv.Atoi(q.Get("seconds"))
		t.Seconds = min(3600, max(0, t.Seconds))
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil {
			limit = 4
		}
		rows, err := (youtube.Client{}).Search(ctx, t, 8, false)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		reply(w, 200, map[string]any{"rows": rows[:min(len(rows), 8, max(1, limit))]})
	default:
		kind, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if !spotify.ValidID(key) || (kind != "track" && kind != "playlist") {
			fail(w, 404, "Not found")
			return
		}
		rows, err := spotify.Metadata(ctx, kind, key)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		notice := ""
		if len(rows) >= 100 {
			notice = "Spotify preview. Choose Next to check for more tracks."
		}
		reply(w, 200, map[string]any{"rows": rows, "notice": notice})
	}
}
func (s Server) save(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength <= 0 || r.ContentLength > 1<<20 {
		fail(w, 413, "Invalid size")
		return
	}
	var req struct {
		Format string
		Tracks []model.Track
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || json.Unmarshal(data, &req) != nil {
		fail(w, 400, "Invalid JSON")
		return
	}
	f, ok := media.Formats[req.Format]
	if !ok || len(req.Tracks) < 1 || len(req.Tracks) > 100 {
		fail(w, 400, "Invalid format or selection")
		return
	}
	for _, t := range req.Tracks {
		if !media.Valid(t) {
			fail(w, 400, "Invalid track or source URL")
			return
		}
	}
	root, err := os.MkdirTemp("", "spotgrab-")
	if err != nil {
		fail(w, 500, "Temporary folder unavailable")
		return
	}
	defer os.RemoveAll(root)
	name, mtype := media.Filename(req.Tracks[0])+"."+f.Ext, f.MIME
	var path string
	if len(req.Tracks) == 1 {
		path, err = s.exportOne(r.Context(), req.Tracks[0], root, f)
	} else {
		name, mtype = "SpotGrab95.zip", "application/zip"
		path = filepath.Join(root, name)
		err = s.Archive(r.Context(), req.Tracks, root, path, f)
	}
	if err != nil {
		log.Printf("export: %v", err)
		fail(w, 502, err.Error())
		return
	}
	w.Header().Set("Content-Type", mtype)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeFile(w, r, path)
}
