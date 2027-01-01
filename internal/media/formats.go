package media

type Format struct{ Ext, MIME, codec string }

var Formats = map[string]Format{
	"flac": {"flac", "audio/flac", "flac"}, "wav": {"wav", "audio/wav", "pcm_s16le"}, "wav24": {"wav", "audio/wav", "pcm_s24le"}, "ogg": {"ogg", "audio/ogg", "libvorbis -q:a 6"},
	"mp3": {"mp3", "audio/mpeg", "libmp3lame -b:a 320k"}, "mp3-128": {"mp3", "audio/mpeg", "libmp3lame -b:a 128k"}, "mp3-192": {"mp3", "audio/mpeg", "libmp3lame -b:a 192k"}, "mp3-256": {"mp3", "audio/mpeg", "libmp3lame -b:a 256k"},
}
