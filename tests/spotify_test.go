package tests

import (
	"spotgrab95/internal/spotify"
	"strings"
	"testing"
)

func TestMetadata(t *testing.T) {
	id := strings.Repeat("A", 22)
	for _, s := range []string{id, "spotify:track:" + id, "https://open.spotify.com/intl-ru/track/" + id + "?si=1"} {
		kind, key, err := spotify.Resolve(t.Context(), s)
		if err != nil || key != id || kind != "track" {
			t.Fatal(s, err)
		}
	}
	data := []byte(`<script id="__NEXT_DATA__">{"props":{"pageProps":{"state":{"data":{"entity":{"name":"Demo","duration":125000,"artists":[{"name":"Artist"}],"trackList":[{"title":"Test","subtitle":"Demo","duration":2100}]}}}}}}</script>`)
	rows, err := spotify.ParseEmbed(data, "track", id)
	if err != nil || len(rows) != 1 || rows[0].Artist != "Artist" || rows[0].Seconds != 125 || rows[0].ID != id {
		t.Fatal(rows, err)
	}
	rows, err = spotify.ParseEmbed(data, "playlist", id)
	if err != nil || len(rows) != 1 || rows[0].Seconds != 2 || rows[0].Title != "Test" {
		t.Fatal(rows, err)
	}
}
