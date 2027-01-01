import unittest,random
import spotidl as s
from webapp import playlist
class Match(unittest.TestCase):
    def test_sample(self):
        tracks=playlist("7B9Z638gb8Bb5tDjjDF8ah")
        for t in random.Random(73).sample(tracks,10):
            print(t["title"])
            m=s.TrackMeta(t["title"],[t["artist"]],t["seconds"])
            def score(title,duration):
                return s.score_candidate(dict(title=title,channel=t["artist"],duration=duration),m)
            exact=score(m.title,m.duration)
            self.assertGreater(exact,score("Unknown xyz",m.duration+90))
            self.assertGreater(exact,score(m.title+" Live Remix",m.duration+60))

class Notice(unittest.TestCase):
    def test_truncation_warning(self):
        from unittest.mock import patch
        from webapp import metadata
        with patch("webapp.playlist",return_value=[{}]*100):
            rows,notice=metadata("playlist","A"*22)
        self.assertIn("100",notice)

    def test_short_playlist_no_notice(self):
        from unittest.mock import patch
        from webapp import metadata
        with patch("webapp.playlist",return_value=[{}]*5):
            rows,notice=metadata("playlist","A"*22)
        self.assertEqual(notice,"")

    def test_track_metadata(self):
        from unittest.mock import patch
        from webapp import metadata
        track=s.TrackMeta("Song",["Artist"],123)
        with patch.object(s,"fetch_spotify_track",return_value=track):
            rows,notice=metadata("track","A"*22)
        self.assertEqual(rows,[{"title":"Song","artist":"Artist","seconds":123,"id":"A"*22}])
        self.assertEqual(notice,"")
