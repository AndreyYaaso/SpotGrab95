package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"spotgrab95/internal/model"
	"spotgrab95/internal/process"
	"spotgrab95/internal/spotify"
	"spotgrab95/internal/youtube"
)

type Engine struct{ youtube.Client }

func Valid(t model.Track) bool {
	return (strings.TrimSpace(t.Title) != "" || t.ID != "") && (t.ID == "" || spotify.ValidID(t.ID)) && utf8.RuneCountInString(t.Title) <= 500 && utf8.RuneCountInString(t.Artist) <= 500 && len(t.URL) <= 500 && (t.URL == "" || youtube.URL(t.URL) != "") && !strings.ContainsRune(t.Title+t.Artist, 0)
}

var invalid = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)`)

func Filename(t model.Track) string {
	s := t.Title
	if t.Artist != "" {
		s = t.Artist + " - " + s
	}
	s = invalid.ReplaceAllString(s, "_")
	if len(s) > 200 {
		s = s[:200]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	s = strings.Trim(s, ". ")
	if s == "" {
		return "track"
	}
	if reserved.MatchString(s) {
		s = "_" + s
	}
	return s
}
func (e Engine) Fetch(ctx context.Context, dir, source, f string, t model.Track, cli bool) (string, error) {
	link := youtube.URL(source)
	if link == "" {
		return "", errors.New("invalid video URL")
	}
	args := []string{"--ignore-config", "--no-playlist", "--no-progress", "--no-simulate", "--print", "after_move:filepath", "-P", dir, "-o", "source.%(ext)s"}
	args = append(args, e.Cookies...)
	for _, rt := range []string{"node", "deno", "bun"} {
		if _, err := exec.LookPath(rt); err == nil {
			args = append(args, "--js-runtimes", rt)
		}
	}
	if cli {
		args = append(args, "--embed-metadata", "--embed-thumbnail", "--write-info-json", "--no-embed-info-json")
	}
	switch f {
	case "best", "video":
		args = append(args, "-f", "bv*+ba/b", "-S", "res,fps,br", "--merge-output-format", "mp4", "--remux-video", "mp4")
	default:
		selector := "bestaudio/best"
		if f == "opus" {
			selector = "bestaudio[ext=webm]/bestaudio/best"
		}
		if f == "m4a" {
			selector = "bestaudio[ext=m4a]/bestaudio/best"
		}
		args = append(args, "-f", selector, "-x", "--audio-format", f, "--audio-quality", "0")
	}
	out, err := process.Run(ctx, "yt-dlp", append(args, "--", link)...)
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(string(out))
	if idx := strings.LastIndex(path, "\n"); idx >= 0 {
		path = path[idx+1:]
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("missing output from yt-dlp")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("empty media file")
	}
	if cli {
		path = tagFile(ctx, path, t)
	}
	return path, ctx.Err()
}
func Convert(ctx context.Context, src, dst string, f Format) error {
	args := []string{"-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", src, "-map", "0:a:0", "-map_metadata", "-1", "-c:a"}
	args = append(args, strings.Fields(f.codec)...)
	_, err := process.Run(ctx, "ffmpeg", append(args, dst)...)
	return err
}
func (e Engine) Export(ctx context.Context, t model.Track, dir string, f Format) (string, error) {
	if t.ID != "" && t.URL == "" && (t.Title == "" || t.Artist == "") {
		rows, err := spotify.Metadata(ctx, "track", t.ID)
		if err != nil {
			return "", err
		}
		t = rows[0]
	}
	if t.URL == "" {
		matches, err := e.Search(ctx, t, 8, false)
		if err != nil {
			return "", err
		}
		t.URL = matches[0].URL
	}
	src, err := e.Fetch(ctx, dir, t.URL, "opus", t, false)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "audio."+f.Ext)
	return dst, Convert(ctx, src, dst, f)
}
