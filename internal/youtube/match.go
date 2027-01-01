package youtube

import (
	"math"
	"strings"
	"unicode"

	"spotgrab95/internal/model"
)

func norm(s string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
}
func has(s, w string) bool { return strings.Contains(s, " "+w+" ") }
func coverage(need, s string) float64 {
	seen := map[string]bool{}
	n := 0.
	for _, w := range strings.Fields(need) {
		if !seen[w] && has(s, w) {
			n++
		}
		seen[w] = true
	}
	return n / float64(max(1, len(seen)))
}

var variants = strings.Split("live|cover|karaoke|instrumental|remix|mashup|medley|reaction|tutorial|lesson|acoustic|unplugged|slowed|reverb|nightcore|sped up|speed up|8d|bass boosted|looped|1 hour|10 hours|concert|performance|interview|parody|tribute|orchestral|lullaby|ai cover|ringtone|teaser|trailer|snippet|behind the scenes|making of|full album|acapella|a cappella|rehearsal|vocal coach|reacts|demo", "|")

func Score(t model.Track, c Candidate, video bool) float64 {
	title, name, ch := norm(t.Title), norm(c.Title), norm(c.Channel)
	core := norm(strings.Split(strings.Split(t.Title, " (")[0], " [")[0])
	artist, trust, penalty, bonus, duration := 0., 0., 0., 0., .5
	if t.Artist == "" {
		artist = .5
	}
	for _, s := range strings.Split(t.Artist, ",") {
		a := norm(s)
		if a == "  " {
			continue
		}
		artist = max(artist, coverage(a, name), coverage(a, ch))
		if strings.Contains(ch, a) {
			trust = .5
		}
	}
	if has(ch, "topic") {
		trust += .25
	}
	if c.Verified {
		trust += .15
	}
	if has(name, "official") || has(ch, "official") {
		trust += .1
	}
	if has(name, "official") {
		bonus += .03
	}
	if has(name, "visualizer") {
		bonus += .03
	}
	for _, v := range variants {
		if has(name, v) && !has(title, v) {
			penalty += .12
		}
	}
	penalty = min(.36, penalty)
	if t.Seconds > 0 && c.Seconds > 0 {
		d := math.Abs(float64(t.Seconds) - float64(c.Seconds))
		switch {
		case d <= 3:
			duration = 1
		case d <= 8:
			duration = .85
		case d <= 15:
			duration = .55
		case d <= 30:
			duration = .2
		default:
			duration = 0
		}
		if c.Seconds > max(2*t.Seconds, t.Seconds+90) {
			penalty += min(.55, .25+.1*d/float64(t.Seconds))
		}
	}
	base := .25*artist + .05*min(1, math.Log10(float64(max(0, c.Views))+1)/8) - penalty
	if video {
		if has(name, "video") {
			bonus += .08
		} else if has(name, "audio") {
			bonus -= .06
		}
		return max(0, base+.4*coverage(core, name)+.05*duration+.3*trust+min(.11, bonus))
	}
	if has(name, "audio") {
		bonus += .04
	}
	if has(name, "video") {
		bonus += .01
	}
	if has(name, "lyrics") || has(name, "lyric") {
		bonus += .02
	}
	return max(0, base+.45*coverage(core, name)+.2*duration+.1*trust+min(.08, bonus))
}
