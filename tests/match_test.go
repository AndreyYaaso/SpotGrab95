package tests

import (
	"spotgrab95/internal/youtube"
	"testing"

	"spotgrab95/internal/model"
)

func TestRanking(t *testing.T) {
	track := model.Track{Title: "Test", Artist: "Artist", Seconds: 180}
	exact := youtube.Candidate{Title: "Test", Channel: "Artist - Topic", Seconds: 180}
	for _, other := range []youtube.Candidate{{Title: "Test Live Remix", Seconds: 180}, {Title: "Test", Seconds: 900}, {Title: "Unknown"}} {
		if youtube.Score(track, exact, false) <= youtube.Score(track, other, false) {
			t.Error(other)
		}
	}
	if youtube.URL("https://youtu.be/abcdefghijk?foo=bar") != "https://www.youtube.com/watch?v=abcdefghijk" || youtube.URL("https://evil.example/watch?v=abcdefghijk") != "" {
		t.Error("URL validation")
	}
}
