#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
spotidl - качает трек по ссылке на Spotify.

Как работает:
  1. Достаёт из ссылки ID трека и тянет название/исполнителей/длительность/обложку
     с embed-страницы Spotify (запасной вариант - oEmbed).
  2. Ищет трек на YouTube через yt-dlp (ytsearch) и выбирает самый похожий результат
     по названию, исполнителю, длительности и каналу.
  3. Качает в максимальном качестве через yt-dlp + ffmpeg, пишет теги и обложку
     из Spotify (если установлен mutagen).

Зависимости: yt-dlp, ffmpeg; mutagen - опционально (теги/обложка).
"""

from __future__ import annotations

import argparse
import base64
import functools
import glob
import json
import math
import os
import re
import shutil
import subprocess
import sys
import time
import unicodedata
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path

__version__ = "1.1.0"

UA = (
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 "
    "(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

# Пресеты форматов. "ext" - ожидаемое расширение итогового файла.
FORMATS: dict[str, dict] = {
    "best": {
        # максимум: лучшее видео (сортировка: разрешение -> fps -> битрейт) + лучшее аудио,
        # склейка в mp4. Это же качество yt-dlp выбирает для "bestvideo*+bestaudio/best".
        "ext": "mp4",
        "args": ["-f", "bv*+ba/b", "-S", "res,fps,br", "--merge-output-format", "mp4"],
    },
    "mp3": {
        "ext": "mp3",
        "args": ["-f", "bestaudio/best", "-x", "--audio-format", "mp3", "--audio-quality", "0"],
    },
    "m4a": {
        # если у YouTube есть AAC-дорожка, yt-dlp просто перепакует её без перекодирования
        "ext": "m4a",
        "args": ["-f", "bestaudio[ext=m4a]/bestaudio", "-x", "--audio-format", "m4a", "--audio-quality", "0"],
        # запасной вариант, если AAC-поток не качается: берём любой лучший звук и кодируем в m4a
        "fallback_args": ["-f", "bestaudio/best", "-x", "--audio-format", "m4a", "--audio-quality", "0"],
    },
    "opus": {
        # Opus с YouTube обычно копируется как есть (webm -> opus, без перекодирования)
        "ext": "opus",
        "args": ["-f", "bestaudio[ext=webm]/bestaudio", "-x", "--audio-format", "opus", "--audio-quality", "0"],
        # запасной вариант, если webm/opus не качается: берём любой лучший звук и кодируем в opus
        "fallback_args": ["-f", "bestaudio/best", "-x", "--audio-format", "opus", "--audio-quality", "0"],
    },
    "flac": {
        # lossless-контейнер; сам звук всё равно из lossy-источника (YouTube)
        "ext": "flac",
        "args": ["-f", "bestaudio/best", "-x", "--audio-format", "flac", "--audio-quality", "0"],
    },
}
# -f video оставляем как алиас для -f best
FORMATS["video"] = FORMATS["best"]

# Слова-маркеры "не той" версии трека. Не штрафуем, если такое слово есть в самом названии трека.
BAD_WORDS = [
    "live", "cover", "karaoke", "instrumental", "remix", "mashup", "medley", "reaction",
    "tutorial", "lesson", "acoustic", "unplugged", "slowed", "reverb", "nightcore",
    "sped up", "speed up", "8d", "bass boosted", "looped", "1 hour", "10 hours",
    "concert", "performance", "interview", "parody", "tribute", "orchestral", "lullaby",
    "ai cover", "ringtone", "teaser", "trailer", "snippet", "behind the scenes", "making of",
    "full album", "acapella", "a cappella", "rehearsal", "vocal coach", "reacts", "demo",
]

RESERVED_NAMES = {
    "CON", "PRN", "AUX", "NUL",
    *(f"COM{i}" for i in range(1, 10)),
    *(f"LPT{i}" for i in range(1, 10)),
}


class UserError(Exception):
    """Ожидаемая ошибка, которую показываем пользователю без трейсбека."""


@dataclass
class TrackMeta:
    title: str
    artists: list[str] = field(default_factory=list)
    duration: int | None = None
    cover_url: str | None = None
    date: str | None = None
    id: str | None = None
    source: str = "spotify"
    # добирается из полной метадаты ролика YouTube (info json)
    album: str | None = None
    genre: str | None = None
    composer: str | None = None
    lyricist: str | None = None
    label: str | None = None
    source_url: str | None = None

    def artists_line(self) -> str:
        return ", ".join(self.artists)

    def album_artist(self) -> str:
        return self.artists[0] if self.artists else ""


# --------------------------------------------------------------------------- #
#  HTTP
# --------------------------------------------------------------------------- #

def http_get(
    url: str, timeout: float = 20, retries: int = 2, backoff: float = 1.0
) -> tuple[bytes, str]:
    last: Exception | None = None
    for attempt in range(retries + 1):
        try:
            req = urllib.request.Request(
                url,
                headers={
                    "User-Agent": UA,
                    "Accept-Language": "en-US,en;q=0.9",
                    "Accept": "text/html,application/json,image/*,*/*;q=0.8",
                },
            )
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                return resp.read(), resp.headers.get("Content-Type", "")
        except urllib.error.HTTPError as exc:
            last = exc
            if exc.code in (400, 401, 403, 404):
                raise
        except Exception as exc:  # noqa: BLE001
            last = exc
        if attempt < retries:
            time.sleep(backoff * (attempt + 1))
    assert last is not None
    raise last


# --------------------------------------------------------------------------- #
#  Spotify
# --------------------------------------------------------------------------- #

def looks_like_spotify(value: str) -> bool:
    v = value.lower()
    return (
        "open.spotify.com" in v
        or v.startswith("spotify:")
        or "spotify.link/" in v
        or "spotify.app.link" in v
        or "spoti.fi/" in v
    )


def _resolve_redirect(url: str) -> str:
    try:
        req = urllib.request.Request(url, headers={"User-Agent": UA})
        with urllib.request.urlopen(req, timeout=20) as resp:
            return resp.geturl()
    except Exception:  # noqa: BLE001
        return ""


def extract_track_id(value: str) -> str | None:
    """Достаёт ID трека Spotify из ссылки/URI. None, если это не ссылка на трек."""
    v = value.strip()
    m = re.search(r"spotify:track:([A-Za-z0-9]{22})", v)
    if m:
        return m.group(1)
    if re.fullmatch(r"[A-Za-z0-9]{22}", v):
        return v
    m = re.search(r"/track/([A-Za-z0-9]{22})", v)
    if m and ("spotify.com" in v.lower() or v.startswith("/track/")):
        return m.group(1)
    low = v.lower()
    if any(short in low for short in ("spotify.link/", "spotify.app.link", "spoti.fi/")):
        final = _resolve_redirect(v)
        m = re.search(r"/track/([A-Za-z0-9]{22})", final) or re.search(
            r"spotify:track:([A-Za-z0-9]{22})", final
        )
        if m:
            return m.group(1)
    return None


# Таймауты для попыток достать embed-страницу Spotify. Она периодически отдаёт 504
# или просто висит, при этом нормальный ответ обычно приходит быстрее секунды -
# поэтому сначала быстро повторяем с коротким таймаутом, а в конце даём длинный.
EMBED_TIMEOUTS = (2.5, 2.5, 2.5, 2.5, 3.0, 4.0, 6.0, 15.0)


def _parse_embed_track(html: str, track_id: str) -> TrackMeta:
    m = re.search(
        r'<script id="__NEXT_DATA__" type="application/json">(.*?)</script>', html, re.S
    )
    if not m:
        raise ValueError("на странице нет __NEXT_DATA__")
    data = json.loads(m.group(1))
    entity = data["props"]["pageProps"]["state"]["data"]["entity"]
    if not isinstance(entity, dict) or entity.get("type") != "track":
        raise ValueError("Spotify не вернул трек (возможно, он недоступен)")
    title = entity.get("name") or entity.get("title")
    if not title:
        raise ValueError("пустое название")
    artists = [
        a.get("name")
        for a in (entity.get("artists") or [])
        if isinstance(a, dict) and a.get("name")
    ]
    duration = None
    if entity.get("duration"):
        duration = int(round(float(entity["duration"]) / 1000.0))
    cover_url = None
    images = (entity.get("visualIdentity") or {}).get("image") or []
    if images:
        best = max(images, key=lambda i: (i.get("maxWidth") or 0) * (i.get("maxHeight") or 0))
        cover_url = best.get("url")
    date = ((entity.get("releaseDate") or {}).get("isoString") or "")[:10] or None
    return TrackMeta(
        title=title,
        artists=artists,
        duration=duration,
        cover_url=cover_url,
        date=date,
        id=track_id,
        source="spotify",
    )


def _upgrade_cover_url(url: str | None) -> str | None:
    """oEmbed отдаёт обложку 300x300, но тот же файл у Spotify лежит в 640x640 -
    достаточно подменить префикс размера в URL (ab67616d00001e02 -> ab67616d0000b273)."""
    if not url:
        return url
    for size in ("ab67616d00001e02", "ab67616d00004851"):
        if size in url:
            return url.replace(size, "ab67616d0000b273")
    return url


def fetch_spotify_track(track_id: str) -> TrackMeta:
    """Тянет метаданные трека: сначала embed-страница (там есть исполнители, длительность, обложка),
    при неудаче - oEmbed (только название и обложка)."""
    embed_url = f"https://open.spotify.com/embed/track/{track_id}"
    embed_err: Exception | None = None
    for attempt, tmo in enumerate(EMBED_TIMEOUTS):
        try:
            body, _ = http_get(embed_url, timeout=tmo, retries=0)
            return _parse_embed_track(body.decode("utf-8", "replace"), track_id)
        except urllib.error.HTTPError as exc:
            embed_err = exc
            if exc.code in (400, 401, 403, 404, 410):
                break  # трека нет или доступ закрыт - повторять смысла нет
        except Exception as exc:  # noqa: BLE001
            embed_err = exc
        if attempt + 1 < len(EMBED_TIMEOUTS):
            time.sleep(0.25)

    # Запасной вариант: тот же Spotify, но oEmbed - только название и обложка
    try:
        oembed_url = "https://open.spotify.com/oembed?url=" + urllib.parse.quote(
            f"https://open.spotify.com/track/{track_id}", safe=""
        )
        raw, _ = http_get(oembed_url, timeout=10, retries=2, backoff=0.7)
        d = json.loads(raw.decode("utf-8", "replace"))
        title = d.get("title")
        if not title:
            raise ValueError("oEmbed не вернул название")
        return TrackMeta(
            title=title,
            artists=[],
            cover_url=_upgrade_cover_url(d.get("thumbnail_url")),
            id=track_id,
            source="spotify (oembed)",
        )
    except Exception as exc:  # noqa: BLE001
        raise UserError(
            f"не получил данные трека из Spotify ({track_id}): {exc} (embed: {embed_err})"
        ) from exc


# --------------------------------------------------------------------------- #
#  Нормализация текста и скоринг кандидатов
# --------------------------------------------------------------------------- #

def _norm(s: str) -> str:
    s = unicodedata.normalize("NFKC", s).lower().replace("ё", "е").replace("_", " ")
    s = s.replace("&", " and ")
    s = re.sub(r"['’`´]", "", s)
    s = re.sub(r"[^\w\s]", " ", s)
    return re.sub(r"\s+", " ", s).strip()


def _normal_title(s: str) -> str:
    """Убирает декоративные разделители в названиях вроде D>E>A>T>H."""
    old = None
    while old != s:
        old = s
        s = re.sub(r"([A-Za-zА-Яа-я])\s*[>ᐳ＞]\s*(?=[A-Za-zА-Яа-я])", r"\1", s)
    return s


def _tokens(s: str) -> list[str]:
    return _norm(s).split()


def _unique(seq: list[str]) -> list[str]:
    return list(dict.fromkeys(seq))


def _core_title(title: str) -> str:
    """Название без скобок и хвостов вида 'feat. X' / '- Radio Edit' - для сравнения с YouTube."""
    t = re.sub(r"[\(\[\{][^\)\]\}]*[\)\]\}]", " ", title)
    t = re.split(r"\s+(?:feat\.?|ft\.?|featuring|with)\s+", t, maxsplit=1, flags=re.IGNORECASE)[0]
    t = re.sub(r"\s+[-–—]\s+.*$", " ", t)
    t = re.sub(r"\s+", " ", t).strip(" -–—")
    return t if _tokens(t) else title


def _coverage(need: list[str], have: list[str]) -> float:
    """Доля токенов need, которые нашлись в have (с учётом однокоренных: give/gives)."""
    if not need:
        return 0.0
    have_set = set(have)
    hits = 0
    for t in need:
        if t in have_set:
            hits += 1
        elif len(t) >= 4 and any(
            len(h) >= 4 and (h.startswith(t) or t.startswith(h)) for h in have_set
        ):
            hits += 1
    return hits / len(need)


def _phrase_in(phrase: str, tokens: list[str], joined: str | None = None) -> bool:
    parts = phrase.split()
    if not parts:
        return False
    if len(parts) == 1:
        t = parts[0]
        return any(w == t or (len(t) >= 5 and w.startswith(t)) for w in tokens)
    if joined is None:
        joined = " " + " ".join(tokens) + " "
    return (" " + " ".join(parts) + " ") in joined


def score_candidate(cand: dict, meta: TrackMeta, prefer_video: bool = False) -> float:
    title_toks = _tokens(_normal_title(meta.title))
    title_joined = " " + " ".join(title_toks) + " "
    core_toks = _unique(_tokens(_normal_title(_core_title(meta.title))))
    c_toks = _tokens(_normal_title(cand["title"]))
    c_joined = " " + " ".join(c_toks) + " "
    ch_toks = _tokens(cand["channel"])

    title_cov = _coverage(core_toks, c_toks)

    # Исполнитель: ищем в названии видео и в названии канала
    if meta.artists:
        artist_cov = 0.0
        for artist in meta.artists:
            a_toks = _unique(_tokens(artist))
            if not a_toks:
                continue
            cov = max(_coverage(a_toks, c_toks), _coverage(a_toks, ch_toks))
            artist_cov = max(artist_cov, cov)
    else:
        artist_cov = 0.5  # текстовый запрос без исполнителя - нейтрально

    # Длительность
    dur_s = 0.5
    duration_mismatch = 0.0
    if meta.duration and cand.get("duration"):
        diff = abs(float(cand["duration"]) - float(meta.duration))
        if diff <= 3:
            dur_s = 1.0
        elif diff <= 8:
            dur_s = 0.85
        elif diff <= 15:
            dur_s = 0.55
        elif diff <= 30:
            dur_s = 0.2
        else:
            dur_s = 0.0
        # Spotify даёт точную длительность трека. Ролик в 2+ раза длиннее —
        # почти наверняка short film, альбом, mix или playlist, а не сам трек.
        if float(cand["duration"]) > max(float(meta.duration) * 2.0, float(meta.duration) + 90.0):
            duration_mismatch = min(0.55, 0.25 + diff / max(float(meta.duration), 1.0) * 0.10)

    # Доверие к источнику
    trust = 0.0
    ch_norm = _norm(cand["channel"])
    artist_chan = False
    for artist in meta.artists:
        an = _norm(artist)
        if an and (an in ch_norm or (len(ch_norm) >= 5 and ch_norm in an)):
            artist_chan = True
            break
    if artist_chan:
        trust += 0.5
    if "topic" in ch_toks:
        trust += 0.25
    if cand.get("verified"):
        trust += 0.15
    if "official" in c_toks or "official" in ch_toks:
        trust += 0.1
    trust = min(trust, 1.0)

    # Штраф за "не ту" версию (live, cover, karaoke, ...)
    penalty = 0.0
    for w in BAD_WORDS:
        if _phrase_in(w, title_toks, title_joined):
            continue
        if _phrase_in(w, c_toks, c_joined):
            penalty += 0.12
    penalty = min(penalty, 0.36)

    # Плюшки за официальные загрузки / нужный тип контента
    good = 0.0
    if "official" in c_toks:
        good += 0.03
    if prefer_video:
        # для режима video длительность - слабый признак (у клипов бывают интро/аутро),
        # а статичная "official audio" картинка нам не нужна
        if "video" in c_toks:
            good += 0.08
        elif "audio" in c_toks:
            good -= 0.06
        if "visualizer" in c_toks:
            good += 0.03
        good = min(good, 0.11)
    else:
        if "audio" in c_toks:
            good += 0.04
        if "video" in c_toks:
            good += 0.01
        if "lyrics" in c_toks or "lyric" in c_toks:
            good += 0.02
        if "visualizer" in c_toks:
            good += 0.03
        good = min(good, 0.08)

    views = cand.get("views") or 0
    view_bonus = 0.05 * min(1.0, math.log10(views + 1) / 8.0) if views > 0 else 0.0

    if prefer_video:
        w_title, w_artist, w_dur, w_trust = 0.40, 0.25, 0.05, 0.30
    else:
        w_title, w_artist, w_dur, w_trust = 0.45, 0.25, 0.20, 0.10

    score = (
        w_title * title_cov
        + w_artist * artist_cov
        + w_dur * dur_s
        + w_trust * trust
        + good
        + view_bonus
        - penalty
        - duration_mismatch
    )
    return max(score, 0.0)


def rank_candidates(
    cands: list[dict], meta: TrackMeta, prefer_video: bool = False
) -> list[tuple[float, dict]]:
    return sorted(
        ((score_candidate(c, meta, prefer_video), c) for c in cands),
        key=lambda pair: pair[0],
        reverse=True,
    )


# --------------------------------------------------------------------------- #
#  yt-dlp
# --------------------------------------------------------------------------- #

_YTDLP_BASE: list[str] | None = None


def ytdlp_base() -> list[str]:
    global _YTDLP_BASE
    if _YTDLP_BASE is None:
        exe = shutil.which("yt-dlp")
        if exe:
            _YTDLP_BASE = [exe]
        else:
            try:
                import yt_dlp  # type: ignore  # noqa: F401
            except Exception as exc:  # noqa: BLE001
                raise UserError("yt-dlp не найден. Поставь его: pip install -U yt-dlp") from exc
            _YTDLP_BASE = [sys.executable, "-m", "yt_dlp"]
    return list(_YTDLP_BASE)


@functools.lru_cache(maxsize=1)
def js_runtime_args() -> tuple[str, ...]:
    """YouTube сейчас требует JS-рантайм для нормального извлечения форматов (yt-dlp по умолчанию
    включает только deno). Подхватываем deno/node/bun, если они есть в PATH."""
    args: list[str] = []
    for rt in ("deno", "node", "bun"):
        if shutil.which(rt):
            args += ["--js-runtimes", rt]
    return tuple(args)


def _as_float(value) -> float | None:
    try:
        return float(value)
    except (TypeError, ValueError):
        return None


def search_youtube(query: str, limit: int, extra_args: list[str]) -> list[dict]:
    cmd = (
        ytdlp_base()
        + [
            "--ignore-config",
            *js_runtime_args(),
            "--flat-playlist",
            "--dump-json",
            "--no-warnings",
            "--ignore-errors",
            *extra_args,
            f"ytsearch{limit}:{query}",
        ]
    )
    proc = subprocess.run(
        cmd, capture_output=True, text=True, encoding="utf-8", errors="replace"
    )
    cands: list[dict] = []
    for line in proc.stdout.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            d = json.loads(line)
        except json.JSONDecodeError:
            continue
        vid = d.get("id")
        if not vid:
            continue
        cands.append(
            {
                "id": vid,
                "title": d.get("title") or "",
                "channel": d.get("channel") or d.get("uploader") or "",
                "duration": _as_float(d.get("duration")),
                "views": d.get("view_count") or 0,
                "verified": bool(d.get("channel_is_verified")),
                "url": d.get("webpage_url") or d.get("url") or f"https://www.youtube.com/watch?v={vid}",
            }
        )
    if not cands:
        tail = [ln for ln in (proc.stderr or "").strip().splitlines() if ln][-3:]
        hint = " | ".join(tail) if tail else f"код возврата {proc.returncode}"
        raise UserError(f"YouTube ничего не вернул: {hint}")
    return cands


# --------------------------------------------------------------------------- #
#  Полная метадата из info json YouTube (альбом, лейбл, композитор, ...)
# --------------------------------------------------------------------------- #

def parse_yt_music_description(desc: str) -> dict[str, str]:
    """Разбирает авто-описание YouTube Music ("Provided to YouTube by ...").
    Возвращает label / release_date / composer / lyricist - что нашлось."""
    out: dict[str, str] = {}
    if not desc or "Provided to YouTube by" not in desc:
        return out
    m = re.search(r"Provided to YouTube by\s+(.+)", desc)
    if m:
        out["label"] = m.group(1).strip()
    m = re.search(r"Released on:\s*(\d{4}-\d{2}-\d{2})", desc)
    if m:
        out["release_date"] = m.group(1)

    def collect(*names: str) -> str:
        vals: list[str] = []
        pattern = r"^\s*(?:" + "|".join(names) + r")\s*:\s*(.+?)\s*$"
        for line in desc.splitlines():
            mm = re.match(pattern, line, re.IGNORECASE)
            if not mm:
                continue
            for part in re.split(r"\s*[,;]\s*", mm.group(1)):
                part = part.strip()
                if part and part not in vals:
                    vals.append(part)
        return ", ".join(vals)

    composer = collect("Composer", "Composers")
    lyricist = collect("Lyricist", "Lyricists")
    if composer:
        out["composer"] = composer
    if lyricist:
        out["lyricist"] = lyricist
    return out


def _clean_meta_value(value) -> str | None:
    if not isinstance(value, str):
        return None
    v = value.strip()
    if not v or v.upper() in ("NA", "NONE", "N/A"):
        return None
    return v


def enrich_meta_from_info(meta: TrackMeta, info: dict) -> None:
    """Дополняет метаданные из полного info json выбранного ролика YouTube:
    альбом, дата релиза, жанр, композитор/лирик, лейбл; исполнитель - если Spotify его не дал."""
    auto = parse_yt_music_description(info.get("description") or "")

    if not meta.artists:
        yt_artist = _clean_meta_value(info.get("artist"))
        if yt_artist:
            meta.artists = [
                a.strip()
                for a in re.split(
                    r"\s*(?:,|;|&|\s+feat\.?\s+|\s+ft\.?\s+|\s+featuring\s+)\s*", yt_artist
                )
                if a.strip()
            ]
        elif info.get("channel"):
            meta.artists = [str(info["channel"]).strip()]

    if not meta.album:
        meta.album = _clean_meta_value(info.get("album"))

    if not meta.date:
        rd = str(info.get("release_date") or "").strip()
        if re.fullmatch(r"\d{8}", rd):
            meta.date = f"{rd[:4]}-{rd[4:6]}-{rd[6:]}"
        elif auto.get("release_date"):
            meta.date = auto["release_date"]
        elif info.get("release_year"):
            meta.date = str(info["release_year"])

    if not meta.genre:
        meta.genre = _clean_meta_value(info.get("genre"))

    meta.composer = meta.composer or auto.get("composer")
    meta.lyricist = meta.lyricist or auto.get("lyricist")
    meta.label = meta.label or auto.get("label")


# --------------------------------------------------------------------------- #
#  Теги и обложка из Spotify (mutagen, опционально)
# --------------------------------------------------------------------------- #

@functools.lru_cache(maxsize=1)
def have_mutagen() -> bool:
    try:
        import mutagen  # type: ignore  # noqa: F401
        return True
    except Exception:  # noqa: BLE001
        return False


def fetch_cover(meta: TrackMeta) -> tuple[bytes | None, str | None]:
    if not meta.cover_url:
        return None, None
    try:
        data, ctype = http_get(meta.cover_url, timeout=15, retries=1)
    except Exception:  # noqa: BLE001
        return None, None
    mime = (ctype or "").split(";")[0].strip().lower()
    if not mime.startswith("image/"):
        mime = "image/jpeg"
    return data, mime


def _flac_picture(data: bytes, mime: str | None):
    from mutagen.flac import Picture

    pic = Picture()
    pic.type = 3  # front cover
    pic.mime = mime or "image/jpeg"
    pic.desc = "Cover"
    pic.data = data
    return pic


def _mp4_freeform(tags, name: str, value: str) -> None:
    from mutagen.mp4 import MP4FreeForm

    tags[f"----:com.apple.iTunes:{name}"] = [MP4FreeForm(value.encode("utf-8"))]


def _set_vorbis_tags(f, meta: TrackMeta, artist: str, album_artist: str) -> None:
    pairs = [
        ("title", meta.title),
        ("artist", artist),
        ("albumartist", album_artist),
        ("album", meta.album),
        ("date", meta.date),
        ("genre", meta.genre),
        ("composer", meta.composer),
        ("lyricist", meta.lyricist),
        ("label", meta.label),
        ("comment", meta.source_url),
    ]
    for key, value in pairs:
        if value:
            f[key] = [value]


def apply_tags(path: Path, meta: TrackMeta, cover: bytes | None, cover_mime: str | None) -> bool:
    """Пишет полные теги (название, исполнитель, альбом, дата, жанр, композитор, лейбл, ссылку)
    и обложку в файл. Возвращает True при успехе."""
    if not have_mutagen():
        return False
    artist = meta.artists_line()
    album_artist = meta.album_artist()
    ext = path.suffix.lower()
    try:
        if ext == ".mp3":
            from mutagen.id3 import (
                APIC, COMM, ID3, ID3NoHeaderError, TALB, TCOM, TCON, TDRC, TEXT, TIT2, TPE1, TPE2, TPUB, WOAS,
            )

            try:
                tags = ID3(str(path))
            except ID3NoHeaderError:
                tags = ID3()
            if meta.title:
                tags.setall("TIT2", [TIT2(encoding=3, text=meta.title)])
            if artist:
                tags.setall("TPE1", [TPE1(encoding=3, text=artist)])
            if album_artist:
                tags.setall("TPE2", [TPE2(encoding=3, text=album_artist)])
            if meta.album:
                tags.setall("TALB", [TALB(encoding=3, text=meta.album)])
            if meta.date:
                tags.setall("TDRC", [TDRC(encoding=3, text=meta.date)])
            if meta.genre:
                tags.setall("TCON", [TCON(encoding=3, text=meta.genre)])
            if meta.composer:
                tags.setall("TCOM", [TCOM(encoding=3, text=meta.composer)])
            if meta.lyricist:
                tags.setall("TEXT", [TEXT(encoding=3, text=meta.lyricist)])
            if meta.label:
                tags.setall("TPUB", [TPUB(encoding=3, text=meta.label)])
            if meta.source_url:
                tags.setall("WOAS", [WOAS(url=meta.source_url)])
                tags.setall("COMM", [COMM(encoding=3, lang="eng", desc="Source", text=meta.source_url)])
            if cover:
                tags.setall(
                    "APIC",
                    [APIC(encoding=3, mime=cover_mime or "image/jpeg", type=3, desc="Cover", data=cover)],
                )
            tags.save(str(path))

        elif ext in (".m4a", ".mp4"):
            from mutagen.mp4 import MP4, MP4Cover

            f = MP4(str(path))
            if f.tags is None:
                f.add_tags()
            tags = f.tags
            if meta.title:
                tags["\xa9nam"] = [meta.title]
            if artist:
                tags["\xa9ART"] = [artist]
            if album_artist:
                tags["aART"] = [album_artist]
            if meta.album:
                tags["\xa9alb"] = [meta.album]
            if meta.date:
                tags["\xa9day"] = [meta.date]
            if meta.genre:
                tags["\xa9gen"] = [meta.genre]
            if meta.composer:
                tags["\xa9wrt"] = [meta.composer]
            if meta.source_url:
                tags["\xa9cmt"] = [meta.source_url]
            if meta.lyricist:
                _mp4_freeform(tags, "LYRICIST", meta.lyricist)
            if meta.label:
                _mp4_freeform(tags, "LABEL", meta.label)
            if cover and cover_mime in ("image/jpeg", "image/png"):
                fmt = MP4Cover.FORMAT_PNG if cover_mime == "image/png" else MP4Cover.FORMAT_JPEG
                tags["covr"] = [MP4Cover(cover, imageformat=fmt)]
            f.save()

        elif ext == ".flac":
            from mutagen.flac import FLAC

            f = FLAC(str(path))
            _set_vorbis_tags(f, meta, artist, album_artist)
            if cover:
                f.clear_pictures()
                f.add_picture(_flac_picture(cover, cover_mime))
            f.save()

        elif ext == ".opus":
            from mutagen.oggopus import OggOpus

            f = OggOpus(str(path))
            _set_vorbis_tags(f, meta, artist, album_artist)
            if cover:
                f["metadata_block_picture"] = [
                    base64.b64encode(_flac_picture(cover, cover_mime).write()).decode("ascii")
                ]
            f.save()

        else:
            return False
    except Exception as exc:  # noqa: BLE001
        print(f"  [!] Не смог записать теги/обложку: {exc}")
        return False
    return True


# --------------------------------------------------------------------------- #
#  Утилиты вывода и имён файлов
# --------------------------------------------------------------------------- #

def fmt_duration(sec) -> str:
    if not sec:
        return "?:??"
    total = int(round(float(sec)))
    h, rem = divmod(total, 3600)
    m, s = divmod(rem, 60)
    return f"{h}:{m:02d}:{s:02d}" if h else f"{m}:{s:02d}"


def fmt_views(n) -> str:
    try:
        n = int(n or 0)
    except (TypeError, ValueError):
        n = 0
    if n <= 0:
        return ""
    if n >= 1_000_000_000:
        return f"{n / 1_000_000_000:.1f} млрд"
    if n >= 1_000_000:
        return f"{n / 1_000_000:.1f} млн"
    if n >= 1_000:
        return f"{n / 1_000:.0f} тыс."
    return str(n)


def describe_candidate(c: dict) -> str:
    text = f"{c['title']} - {c['channel'] or '?'} [{fmt_duration(c['duration'])}]"
    views = fmt_views(c.get("views"))
    if views:
        text += f", {views} просм."
    return text


def safe_filename(name: str, max_len: int = 150) -> str:
    name = re.sub(r'[<>:"/\\|?*\x00-\x1f]', "_", name)
    name = re.sub(r"\s+", " ", name).strip(" .")
    if len(name) > max_len:
        name = name[:max_len].rstrip(" .")
    if not name:
        name = "track"
    if name.upper() in RESERVED_NAMES:
        name = "_" + name
    return name


def canonical_youtube_url(url: str) -> str:
    """Оставляет у YouTube-ссылки только ID видео, без list/start_radio и прочего."""
    m = re.search(r"(?:v=|youtu\.be/|youtube\.com/shorts/)([A-Za-z0-9_-]{11})", url)
    return f"https://www.youtube.com/watch?v={m.group(1)}" if m else url.split("?", 1)[0]


def youtube_video_id(url: str) -> str | None:
    m = re.search(r"(?:v=|youtu\.be/|youtube\.com/shorts/)([A-Za-z0-9_-]{11})", url)
    return m.group(1) if m else None


def fetch_youtube_input(url: str) -> tuple[TrackMeta, dict]:
    """Получает нормальное название из прямой YouTube-ссылки.
    URL не должен попадать в имя файла."""
    clean = canonical_youtube_url(url)
    proc = subprocess.run(
        ytdlp_base() + ["--ignore-config", "--no-playlist", *js_runtime_args(),
                        "--skip-download", "--dump-single-json", "--no-warnings", clean],
        capture_output=True, text=True, encoding="utf-8", errors="replace",
    )
    try:
        info = json.loads(proc.stdout)
    except (json.JSONDecodeError, TypeError) as exc:
        raise UserError("не смог получить название ролика YouTube") from exc
    title = info.get("track") or info.get("title") or youtube_video_id(clean) or "track"
    artist = info.get("artist") or info.get("uploader") or info.get("channel")
    meta = TrackMeta(
        title=str(title),
        artists=[str(artist)] if artist else [],
        duration=_as_float(info.get("duration")),
        id=info.get("id"),
        source="youtube",
        source_url=clean,
    )
    return meta, {"id": info.get("id"), "title": info.get("title") or title,
                 "channel": info.get("channel") or info.get("uploader") or "",
                 "duration": _as_float(info.get("duration")), "url": clean}


def build_query(meta: TrackMeta) -> str:
    if meta.artists:
        return f"{meta.artists[0]} - {_normal_title(meta.title)}"
    return _normal_title(meta.title)


def choose_candidate(pool: list[tuple[float, dict]]) -> dict | None:
    """Интерактивный выбор из показанных кандидатов. None - пропустить трек."""
    while True:
        try:
            ans = input(f"  Выбор [1-{len(pool)}], Enter = 1, q = пропустить: ").strip().lower()
        except EOFError:
            return pool[0][1]
        if ans in ("", "1"):
            return pool[0][1]
        if ans in ("q", "й", "quit", "exit"):
            return None
        if ans.isdigit() and 1 <= int(ans) <= len(pool):
            return pool[int(ans) - 1][1]
        print("  Не понял, ещё раз.")


def newest_matching(outdir: Path, base: str) -> Path | None:
    files = [p for p in outdir.iterdir() if p.is_file() and p.stem == base]
    return max(files, key=lambda p: p.stat().st_mtime) if files else None


# --------------------------------------------------------------------------- #
#  Основная логика по одному треку
# --------------------------------------------------------------------------- #

def process_target(
    raw: str, args, outdir: Path, cookie_args: list[str], chosen_url: str | None = None
) -> str:
    raw = raw.strip()
    chosen_url = (chosen_url or "").strip() or None
    if chosen_url and not youtube_video_id(chosen_url):
        raise UserError(f"это не ссылка на видео YouTube: {chosen_url}")
    track_id = extract_track_id(raw)
    meta: TrackMeta
    direct_candidate: dict | None = None
    if track_id:
        meta = fetch_spotify_track(track_id)
        print(f"  Spotify: {meta.artists_line() + ' - ' if meta.artists else ''}{meta.title} [{fmt_duration(meta.duration)}]")
    elif youtube_video_id(raw):
        meta, direct_candidate = fetch_youtube_input(raw)
        print(f"  YouTube: {meta.artists_line() + ' - ' if meta.artists else ''}{meta.title} [{fmt_duration(meta.duration)}]")
    else:
        if looks_like_spotify(raw):
            raise UserError(
                "это ссылка Spotify, но не на трек - поддерживаются только отдельные треки "
                "(open.spotify.com/track/..., spotify:track:..., spotify.link/...)"
            )
        meta = TrackMeta(title=raw, source="query")
        print(f"  Запрос : {meta.title}")

    query = build_query(meta)
    print(f"  Ищу    : {query}")
    if direct_candidate:
        cands = [direct_candidate]
    elif chosen_url:
        # Пользователь сам выбрал вариант на YouTube - поиск и скоринг не нужны.
        print(f"  Выбран : {chosen_url}")
        cands = [{
            "id": youtube_video_id(chosen_url),
            "title": f"{meta.artists_line()} - {meta.title}" if meta.artists else meta.title,
            "channel": meta.artists[0] if meta.artists else "",
            "duration": float(meta.duration) if meta.duration else None,
            "views": 0,
            "verified": False,
            "url": chosen_url,
        }]
    else:
        cands = search_youtube(query, args.limit, cookie_args)
    prefer_video = args.format in ("best", "video")
    ranked = rank_candidates(cands, meta, prefer_video)

    if args.show_candidates:
        print(f"  Кандидаты (найдено {len(ranked)}):")
        for i, (sc, c) in enumerate(ranked, 1):
            print(f"    {i:>2}) {sc:.2f}  {describe_candidate(c)}")

    if args.choose:
        pool = ranked if args.show_candidates else ranked[:5]
        if not args.show_candidates:
            print("  Кандидаты:")
            for i, (sc, c) in enumerate(pool, 1):
                print(f"    {i:>2}) {sc:.2f}  {describe_candidate(c)}")
        chosen = choose_candidate(pool)
        if chosen is None:
            print("  Пропускаю.")
            return "skipped"
    else:
        chosen = ranked[0][1]

    added_score = next(sc for sc, c in ranked if c is chosen)
    print(
        f"  Выбрано: {chosen['title']} - {chosen['channel']} [{fmt_duration(chosen['duration'])}] "
        f"(match {added_score:.2f})"
    )
    if added_score < 0.5:
        print("  [!] Совпадение слабое - проверь, тот ли это трек (--show-candidates / --choose).")
    chosen["url"] = canonical_youtube_url(chosen["url"])
    print(f"  YouTube: {chosen['url']}")
    if args.dry_run:
        return "done"

    outdir.mkdir(parents=True, exist_ok=True)
    base = safe_filename(
        f"{meta.artists_line()} - {_normal_title(meta.title)}" if meta.artists else _normal_title(meta.title)
    )
    preset = FORMATS[args.format]
    target = outdir / f"{base}.{preset['ext']}"
    if target.exists() and not args.force:
        print(f"  [=] Уже есть: {target}")
        return "skipped"

    # "%" в имени файла нужно экранировать, иначе yt-dlp примет его за плейсхолдер шаблона
    template = os.path.join(
        str(outdir).replace("%", "%%"), base.replace("%", "%%") + ".%(ext)s"
    )
    cmd_base = ytdlp_base() + [
        "--ignore-config",
        "--no-playlist",
        *js_runtime_args(),
        # info json нужен, чтобы добить теги альбомом/лейблом/композитором и т.д.; после чтения удаляем
        "--write-info-json",
    ]
    if not have_mutagen():
        # без mutagen теги и обложку (с YouTube) вшивает сам yt-dlp;
        # с mutagen теги пишем сами - чисто, без описания видео
        cmd_base += ["--embed-metadata"]
        if args.format not in ("opus", "best", "video"):
            cmd_base += ["--embed-thumbnail", "--convert-thumbnails", "jpg"]
    cmd_tail = ["-o", template, *cookie_args, chosen["url"]]

    # Бывает, что YouTube отдаёт 403 на конкретную ссылку потока (разовый глюк CDN) -
    # поэтому повторяем, а если не вышло - пробуем запасной вариант формата.
    primary = list(preset["args"])
    attempts: list[tuple[str, list[str]]] = [("основная попытка", primary), ("повтор", primary)]
    fb = preset.get("fallback_args")
    if fb and fb != primary:
        attempts.append(("запасной формат", list(fb)))

    final: Path | None = None
    print("  Качаю...")
    for i, (label, fmt_args) in enumerate(attempts):
        if i > 0:
            print(f"  [~] Не вышло, пробую ещё раз ({label})...")
            time.sleep(1.5 * i)
            # недокачанный огрызок от прошлой попытки может мешать - убираем
            for junk in outdir.glob(f"{glob.escape(base)}.*.part"):
                junk.unlink(missing_ok=True)
        rc = subprocess.run(cmd_base + fmt_args + cmd_tail).returncode
        if rc == 0:
            candidate = target if target.exists() else newest_matching(outdir, base)
            if candidate is not None:
                final = candidate
                break

    info_path = outdir / f"{base}.info.json"
    if final is None:
        info_path.unlink(missing_ok=True)
        raise UserError(
            "yt-dlp не смог скачать (пробовал несколько раз). Если YouTube просит войти "
            "или ругается на бота - попробуй --cookies-from-browser chrome (или firefox/edge/brave)."
        )

    # Полная метадата ролика YouTube: альбом, дата релиза, жанр, композитор/лирик, лейбл
    if info_path.exists():
        try:
            info = json.loads(info_path.read_text(encoding="utf-8"))
            enrich_meta_from_info(meta, info)
        except Exception as exc:  # noqa: BLE001
            print(f"  [!] Не смог разобрать метадату YouTube: {exc}")
        finally:
            info_path.unlink(missing_ok=True)

    meta.source_url = meta.source_url or (
        f"https://open.spotify.com/track/{meta.id}" if meta.id else chosen["url"]
    )

    if have_mutagen():
        cover, cover_mime = fetch_cover(meta)
        if apply_tags(final, meta, cover, cover_mime):
            extra = []
            if meta.album:
                extra.append(f"альбом: {meta.album}")
            if meta.label:
                extra.append(f"лейбл: {meta.label}")
            suffix = f" ({'; '.join(extra)})" if extra else ""
            print(f"  Теги и обложка записаны{suffix}.")

    print(f"  [ok] {final}")
    return "done"


# --------------------------------------------------------------------------- #
#  CLI
# --------------------------------------------------------------------------- #

def parse_args(argv=None):
    p = argparse.ArgumentParser(
        prog="spotidl",
        description=(
            "Качает трек по ссылке на Spotify: находит его на YouTube через yt-dlp "
            "и скачивает в максимальном качестве."
        ),
        epilog=(
            "Примеры:\n"
            '  python spotidl.py "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT"\n'
            '  python spotidl.py "https://open.spotify.com/track/..." -f opus\n'
            '  python spotidl.py "https://open.spotify.com/track/..." --choose\n'
            '  python spotidl.py "Rick Astley - Never Gonna Give You Up"\n'
        ),
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    p.add_argument(
        "targets",
        nargs="+",
        metavar="ССЫЛКА",
        help=(
            "ссылка на трек Spotify (open.spotify.com/track/..., spotify:track:..., spotify.link/...) "
            "или просто текстовый запрос для поиска на YouTube"
        ),
    )
    p.add_argument(
        "-f", "--format", choices=list(FORMATS), default="best",
        help=(
            "формат (по умолчанию: best - лучшее видео в максимальном разрешении + лучшее аудио, mp4; "
            "mp3/m4a/opus/flac - только звук)"
        ),
    )
    p.add_argument("-o", "--outdir", default="downloads", help="куда сохранять (по умолчанию: ./downloads)")
    p.add_argument("--choose", action="store_true", help="показать кандидатов с YouTube и выбрать вручную")
    p.add_argument("--show-candidates", action="store_true", help="показать всех найденных кандидатов с оценками")
    p.add_argument("--dry-run", action="store_true", help="только найти трек, ничего не скачивать")
    p.add_argument("--force", action="store_true", help="перекачать, даже если файл уже есть")
    p.add_argument("--limit", type=int, default=8, help="сколько результатов YouTube просматривать (по умолчанию: 8)")
    p.add_argument("--cookies", metavar="FILE", help="cookies.txt для yt-dlp (если YouTube просит войти)")
    p.add_argument(
        "--cookies-from-browser", metavar="BROWSER",
        help="взять cookies из браузера: chrome, firefox, edge, brave, ...",
    )
    p.add_argument("--version", action="version", version=f"%(prog)s {__version__}")
    return p.parse_args(argv)


def main(argv=None) -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(errors="replace")
        except Exception:  # noqa: BLE001
            pass

    args = parse_args(argv)
    args.limit = max(1, min(25, args.limit))

    try:
        ytdlp_base()
    except UserError as exc:
        print(f"[!] {exc}")
        return 1
    if not shutil.which("ffmpeg"):
        print("[!] ffmpeg не найден в PATH - конвертация в mp3/flac и склейка видео могут не сработать.")
    if not have_mutagen():
        print("[i] mutagen не установлен - теги и обложка из Spotify записаны не будут (pip install mutagen).")

    outdir = Path(args.outdir).expanduser()
    cookie_args: list[str] = []
    if args.cookies:
        cookie_args += ["--cookies", args.cookies]
    if args.cookies_from_browser:
        cookie_args += ["--cookies-from-browser", args.cookies_from_browser]

    stats = {"done": 0, "skipped": 0, "failed": 0}
    total = len(args.targets)
    for idx, raw in enumerate(args.targets, 1):
        print(f"\n[{idx}/{total}] {raw}")
        try:
            result = process_target(raw, args, outdir, cookie_args)
        except UserError as exc:
            print(f"  [!] {exc}")
            result = "failed"
        except KeyboardInterrupt:
            print("\nПрервано.")
            return 130
        except Exception as exc:  # noqa: BLE001
            print(f"  [!] Непредвиденная ошибка: {exc!r}")
            result = "failed"
        stats[result] += 1

    if total > 1:
        print(
            f"\nИтого: готово {stats['done']}, пропущено {stats['skipped']}, ошибок {stats['failed']}."
        )
    return 0 if stats["failed"] == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
