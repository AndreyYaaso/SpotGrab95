package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"spotgrab95/internal/model"
	"spotgrab95/internal/process"
)

type Candidate struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	URL      string  `json:"url"`
	Seconds  int     `json:"seconds"`
	Views    int64   `json:"views"`
	Verified bool    `json:"-"`
	Score    float64 `json:"score"`
}

var videoID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func URL(s string) string {
	u, e := url.Parse(s)
	if e != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	var id string
	switch u.Hostname() {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
			id = parts[1]
		}
	}
	return canonical(id)
}
func canonical(id string) string {
	if videoID.MatchString(id) {
		return "https://www.youtube.com/watch?v=" + id
	}
	return ""
}

type Client struct{ Cookies []string }

func (e Client) Search(ctx context.Context, t model.Track, limit int, video bool) ([]Candidate, error) {
	query := t.Title
	if t.Artist != "" {
		query = strings.Split(t.Artist, ",")[0] + " - " + query
	}
	args := append([]string{"--ignore-config", "--flat-playlist", "-J", "--skip-download"}, e.Cookies...)
	args = append(args, "--", fmt.Sprintf("ytsearch%d:%s", limit, query))
	data, err := process.Run(ctx, "yt-dlp", args...)
	if err != nil {
		return nil, err
	}
	var result struct {
		Entries []struct {
			ID, Title, Channel, Uploader string
			Duration                     float64
			Views                        int64 `json:"view_count"`
			Verified                     bool  `json:"channel_is_verified"`
		}
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	var rows []Candidate
	for _, v := range result.Entries {
		if canonical(v.ID) == "" {
			continue
		}
		if v.Channel == "" {
			v.Channel = v.Uploader
		}
		c := Candidate{ID: v.ID, Title: v.Title, Channel: v.Channel, Seconds: int(math.Round(v.Duration)), Views: v.Views, URL: canonical(v.ID), Verified: v.Verified}
		c.Score = math.Round(Score(t, c, video)*1000) / 1000
		rows = append(rows, c)
	}
	if len(rows) == 0 {
		return nil, errors.New("no matching videos found")
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Score > rows[j].Score })
	return rows, nil
}
