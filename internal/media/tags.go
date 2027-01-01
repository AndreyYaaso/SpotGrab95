package media

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"spotgrab95/internal/model"
	"spotgrab95/internal/process"
	"spotgrab95/internal/spotify"
)

type sourceInfo struct {
	Title, Track, Artist, Album, Genre, Description string
	ReleaseDate                                     string `json:"release_date"`
}

func tags(t model.Track, info sourceInfo) map[string]string {
	m := map[string]string{"album": info.Album, "genre": info.Genre, "artist": info.Artist, "title": info.Track, "date": info.ReleaseDate, "comment": t.URL}
	if m["title"] == "" {
		m["title"] = info.Title
	}
	if t.ID != "" {
		m["title"] = t.Title
		m["comment"] = "https://open.spotify.com/track/" + t.ID
		if t.Artist != "" {
			m["artist"] = t.Artist
		}
		if t.Date != "" {
			m["date"] = t.Date
		}
	}
	desc := strings.TrimSpace(strings.ReplaceAll(info.Description, "\r", ""))
	if strings.HasPrefix(desc, "Provided to YouTube by ") {
		sections := strings.Split(desc, "\n\n")
		if len(sections) > 2 && m["album"] == "" && !strings.HasPrefix(sections[2], "℗") {
			m["album"] = strings.TrimSpace(sections[2])
		}
		for _, line := range strings.Split(desc, "\n") {
			if strings.HasPrefix(line, "Provided to YouTube by ") {
				m["publisher"] = strings.TrimPrefix(line, "Provided to YouTube by ")
			}
			label, value, ok := strings.Cut(line, ": ")
			if !ok {
				continue
			}
			switch key := strings.TrimSuffix(strings.ToLower(label), "s"); key {
			case "composer", "lyricist":
				if m[key] != "" {
					m[key] += ", "
				}
				m[key] += value
			case "released on":
				if m["date"] == "" {
					m["date"] = value
				}
			}
		}
	}
	return m
}

// Remux without re-encoding. Keep the original file if optional artwork or tagging fails.
func tagFile(ctx context.Context, path string, t model.Track) string {
	dir, ext := filepath.Dir(path), filepath.Ext(path)
	raw, _ := os.ReadFile(filepath.Join(dir, "source.info.json"))
	var info sourceInfo
	if json.Unmarshal(raw, &info) != nil && t.ID == "" {
		return path
	}
	dst := filepath.Join(dir, "tagged"+ext)
	args := []string{"-nostdin", "-v", "error", "-i", path}
	cover := ""
	if t.Cover != "" && ext != ".opus" {
		data, _, err := spotify.Get(ctx, t.Cover)
		if err == nil && http.DetectContentType(data) == "image/jpeg" {
			file := filepath.Join(dir, "cover.jpg")
			if os.WriteFile(file, data, 0600) == nil {
				cover = file
			}
		}
	}
	if cover != "" {
		args = append(args, "-i", cover, "-map", "0:a")
		stream := "0"
		if ext == ".mp4" {
			args = append(args, "-map", "0:V:0")
			stream = "1"
		}
		args = append(args, "-map", "1:v", "-disposition:v:"+stream, "attached_pic")
	} else if ext == ".opus" || ext == ".ogg" {
		// Ogg containers cannot carry a video/thumbnail stream next to Opus;
		// yt-dlp may have embedded the YouTube thumbnail, so copy audio only.
		args = append(args, "-map", "0:a")
	} else {
		args = append(args, "-map", "0")
	}
	args = append(args, "-c", "copy", "-map_metadata", "0")
	meta := "-metadata"
	if ext == ".opus" || ext == ".ogg" {
		// Ogg keeps comments per stream; global -metadata is ignored there.
		meta = "-metadata:s:a:0"
	}
	for k, v := range tags(t, info) {
		if v != "" {
			args = append(args, meta, k+"="+v)
		}
	}
	if _, err := process.Run(ctx, "ffmpeg", append(args, dst)...); err != nil {
		fmt.Fprintln(os.Stderr, "Optional tags:", err)
		return path
	}
	return dst
}
