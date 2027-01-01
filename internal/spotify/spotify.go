package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"spotgrab95/internal/model"
)

var keyRE = regexp.MustCompile(`^[a-zA-Z0-9]{22}$`)
var spotifyRE = regexp.MustCompile(`(?:spotify:|/)(track|playlist)[:/]([a-zA-Z0-9]{22})(?:[/?#]|$)`)
var nextData = regexp.MustCompile(`(?s)__NEXT_DATA__[^>]*>(.*?)</script>`)

func allowed(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch u.Hostname() {
	case "open.spotify.com", "spotify.link", "spotify.app.link", "spoti.fi", "i.scdn.co", "image-cdn-ak.spotifycdn.com":
		return true
	}
	return false
}

var client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) >= 6 || !allowed(r.URL) {
		return errors.New("invalid Spotify redirect")
	}
	return nil
}}

func Get(ctx context.Context, addr string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil || !allowed(req.URL) {
		return nil, "", errors.New("invalid Spotify URL")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("Spotify: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return data, resp.Request.URL.String(), err
}
func Resolve(ctx context.Context, s string) (string, string, error) {
	s = strings.TrimSpace(s)
	if keyRE.MatchString(s) {
		return "track", s, nil
	}
	u, err := url.Parse(s)
	if err == nil && allowed(u) && u.Hostname() != "open.spotify.com" {
		_, s, err = Get(ctx, s)
		if err != nil {
			return "", "", err
		}
		u, _ = url.Parse(s)
	}
	if strings.HasPrefix(s, "spotify:") || (u != nil && allowed(u) && u.Hostname() == "open.spotify.com") {
		if m := spotifyRE.FindStringSubmatch(s); m != nil {
			return m[1], m[2], nil
		}
	}
	return "", "", errors.New("not a Spotify track or playlist")
}

type entity struct {
	Title, Name, Subtitle string
	Duration, DurationMs  float64
	Artists               []struct{ Name string }
	ReleaseDate           struct{ ISOString string }
	VisualIdentity        struct {
		Image []struct {
			URL      string
			MaxWidth int
		}
	}
	TrackList []entity
}

func (e entity) track() model.Track {
	t := model.Track{Title: e.Title, Artist: e.Subtitle, Seconds: int(math.Round(max(e.Duration, e.DurationMs) / 1000))}
	if t.Title == "" {
		t.Title = e.Name
	}
	var names []string
	for _, a := range e.Artists {
		names = append(names, a.Name)
	}
	if len(names) > 0 {
		t.Artist = strings.Join(names, ", ")
	}
	width := 0
	for _, im := range e.VisualIdentity.Image {
		if im.MaxWidth >= width {
			t.Cover = im.URL
			width = im.MaxWidth
		}
	}
	t.Date = strings.Split(e.ReleaseDate.ISOString, "T")[0]
	return t
}
func ParseEmbed(data []byte, kind, id string) ([]model.Track, error) {
	var obj struct {
		Props struct {
			PageProps struct {
				State struct{ Data struct{ Entity entity } }
			}
		}
	}
	m := nextData.FindSubmatch(data)
	if m == nil || json.Unmarshal(m[1], &obj) != nil {
		return nil, errors.New("invalid Spotify embed")
	}
	e := obj.Props.PageProps.State.Data.Entity
	if kind == "track" {
		t := e.track()
		if t.Title == "" {
			return nil, errors.New("missing track title")
		}
		t.ID = id
		return []model.Track{t}, nil
	}
	if e.TrackList == nil {
		return nil, errors.New("playlist unavailable")
	}
	rows := []model.Track{}
	for _, v := range e.TrackList {
		rows = append(rows, v.track())
	}
	return rows, nil
}
func Metadata(ctx context.Context, kind, id string) ([]model.Track, error) {
	if !keyRE.MatchString(id) || (kind != "track" && kind != "playlist") {
		return nil, errors.New("invalid Spotify ID")
	}
	var err error
	for range 2 {
		var b []byte
		b, _, err = Get(ctx, "https://open.spotify.com/embed/"+kind+"/"+id)
		if err == nil {
			var rows []model.Track
			rows, err = ParseEmbed(b, kind, id)
			if err == nil {
				return rows, nil
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if kind == "track" {
		b, _, e := Get(ctx, "https://open.spotify.com/oembed?url="+url.QueryEscape("https://open.spotify.com/track/"+id))
		var v struct {
			Title     string
			Thumbnail string `json:"thumbnail_url"`
		}
		if e == nil && json.Unmarshal(b, &v) == nil && v.Title != "" {
			return []model.Track{{Title: v.Title, ID: id, Cover: v.Thumbnail}}, nil
		}
	}
	return nil, err
}

func ValidID(s string) bool { return keyRE.MatchString(s) }
