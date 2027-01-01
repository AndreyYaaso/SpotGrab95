"""Local metadata lookup and audio export for SpotiDL."""
import asyncio
import json
from pathlib import Path
import re
import shutil
import threading
import uvicorn
import subprocess
import tempfile
from types import SimpleNamespace
from fastapi import FastAPI, Request, HTTPException
from fastapi.responses import FileResponse, JSONResponse, Response
from pydantic import BaseModel, Field
from zipfile import ZipFile, ZIP_STORED

import spotidl as s

FORMATS = {
    "flac": ("flac", "audio/flac", ["-c:a", "flac"]),
    "wav": ("wav", "audio/wav", ["-c:a", "pcm_s16le"]),
    "wav24": ("wav", "audio/wav", ["-c:a", "pcm_s24le"]),
    "ogg": ("ogg", "audio/ogg", ["-c:a", "libvorbis", "-q:a", "6"]),
    **{("mp3" if rate == 320 else f"mp3-{rate}"):
       ("mp3", "audio/mpeg", ["-c:a", "libmp3lame", "-b:a", f"{rate}k"])
       for rate in (128, 192, 256, 320)},
}


def playlist(key):
    """Public embed fallback. Spotify can truncate this list at 100."""
    body = s.http_get("https://open.spotify.com/embed/playlist/" + key,
                      timeout=12, retries=1)[0]
    data = json.loads(re.search(rb'__NEXT_DATA__[^>]*>(.*?)</script>', body, re.S)[1])
    rows = data["props"]["pageProps"]["state"]["data"]["entity"]["trackList"]
    return [dict(title=t["title"], artist=t.get("subtitle") or "",
                 seconds=round((t.get("duration") or 0) / 1000)) for t in rows]


def metadata(kind, key):
    if kind == "track":
        track = s.fetch_spotify_track(key)
        return [dict(title=track.title, artist=", ".join(track.artists),
                     seconds=track.duration or 0, id=key)], ""
    rows = playlist(key)
    notice = "Spotify preview: the first 100 entries are shown." if len(rows) >= 100 else ""
    return rows, notice


class DownloadCancelled(Exception):
    """Raised when the browser cancelled the request (fetch abort)."""


_local = threading.local()
_orig_subprocess_run = subprocess.run


def _cancellable_run(cmd, **kwargs):
    """Replacement for subprocess.run inside download worker threads.

    While a request is being processed, child processes (yt-dlp, ffmpeg) are
    registered in the thread and killed as soon as the client disconnects.
    Other threads behave exactly like the original subprocess.run.
    """
    procs = getattr(_local, "procs", None)
    if procs is None or kwargs.get("shell"):
        return _orig_subprocess_run(cmd, **kwargs)
    kw = dict(kwargs)
    capture = kw.pop("capture_output", False)
    text = kw.pop("text", None)
    encoding = kw.pop("encoding", None)
    errors = kw.pop("errors", None)
    check = kw.pop("check", False)
    timeout = kw.pop("timeout", None)
    if capture:
        kw["stdout"] = subprocess.PIPE
        kw["stderr"] = subprocess.PIPE
    if text is not None:
        kw["text"] = text
    if encoding:
        kw["encoding"] = encoding
    if errors:
        kw["errors"] = errors
    proc = subprocess.Popen(cmd, **kw)
    procs.add(proc)
    cancel = _local.cancel_event
    try:
        while True:
            try:
                out, err = proc.communicate(timeout=0.3)
                break
            except subprocess.TimeoutExpired:
                if cancel.is_set():
                    proc.kill()
                    proc.communicate()
                    raise DownloadCancelled()
            except BaseException:
                if proc.poll() is None:
                    proc.kill()
                    proc.communicate()
                raise
        result = subprocess.CompletedProcess(cmd, proc.returncode, out, err)
        if check and proc.returncode:
            raise subprocess.CalledProcessError(proc.returncode, cmd, out, err)
        return result
    finally:
        procs.discard(proc)


subprocess.run = _cancellable_run


def convert(path, dest, args):
    subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file",
                    "-i", str(path), "-map", "0:a:0", "-map_metadata", "-1",
                    *args, str(dest)], stdin=subprocess.DEVNULL, timeout=180, check=True,
                   stderr=subprocess.DEVNULL)



app = FastAPI(title="SpotiDL", docs_url=None, redoc_url=None)


class LocalOnlyMiddleware:
    """Pure ASGI middleware: local-only checks and security headers.

    Unlike BaseHTTPMiddleware it passes `receive` straight through, so
    `request.is_disconnected()` works and cancelled downloads are detected.
    """

    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return
        headers = {k.decode("latin-1").lower(): v.decode("latin-1")
                   for k, v in scope.get("headers", [])}
        host = f"127.0.0.1:{scope['server'][1]}"
        if headers.get("host") != host:
            await JSONResponse({"detail": "Invalid host"}, 403)(scope, receive, send)
            return
        if scope["method"] == "POST":
            if headers.get("origin") != "http://" + host:
                await JSONResponse({"detail": "Invalid origin"}, 403)(scope, receive, send)
                return
            size = headers.get("content-length", "")
            if not size.isdecimal() or not 0 < int(size) <= 1024 * 1024:
                await JSONResponse({"detail": "Invalid size"}, 413)(scope, receive, send)
                return

        async def send_with_headers(message):
            if message["type"] == "http.response.start":
                extra = [(b"cache-control", b"no-store"),
                         (b"x-content-type-options", b"nosniff")]
                message = {**message, "headers": list(message.get("headers", [])) + extra}
            await send(message)

        await self.app(scope, receive, send_with_headers)


app.add_middleware(LocalOnlyMiddleware)


@app.get("/")
def index():
    return FileResponse(Path(__file__).with_name("index.html"))


_BUNDLE: bytes | None = None
_BASE_DIR = Path(__file__).resolve().parent
_ESBUILD_SCRIPT = (
    "const esbuild=require('esbuild');"
    "const r=esbuild.buildSync({entryPoints:[process.argv[1]],bundle:true,"
    "write:false,format:'iife',target:'es2020',logLevel:'silent'});"
    "process.stdout.write(r.outputFiles[0].text);"
)


def bundle_js() -> bytes:
    """Compile app.ts to JavaScript in memory with esbuild (no .js files on disk)."""
    global _BUNDLE
    if _BUNDLE is None:
        node = shutil.which("node")
        if not node:
            raise HTTPException(500, "Node.js is required to compile app.ts")
        proc = subprocess.run(
            [node, "-e", _ESBUILD_SCRIPT, str(_BASE_DIR / "app.ts")],
            cwd=str(_BASE_DIR), capture_output=True, check=False)
        if proc.returncode != 0:
            detail = proc.stderr.decode("utf-8", "replace").strip()[-400:]
            raise HTTPException(500, "Could not compile app.ts: " + detail)
        _BUNDLE = proc.stdout
    return _BUNDLE


@app.get("/app.js")
def javascript():
    # The browser needs JavaScript, but it is compiled from app.ts on the fly
    # and never stored as a .js file in the project.
    return Response(content=bundle_js(), media_type="text/javascript")


@app.get("/resolve")
def resolve(url: str):
    """Accepts any Spotify link/URI/ID, including short spotify.link links."""
    u = url.strip()
    kind = key = None
    m = re.search(r"/(track|playlist)/([A-Za-z0-9]{22})", u)
    if m:
        kind, key = m.group(1), m.group(2)
    elif re.fullmatch(r"[A-Za-z0-9]{22}", u):
        kind, key = "track", u
    elif s.looks_like_spotify(u):
        tid = s.extract_track_id(u)
        if tid:
            kind, key = "track", tid
        else:
            final = s._resolve_redirect(u) or ""
            m = re.search(r"/(track|playlist)/([A-Za-z0-9]{22})", final)
            if m:
                kind, key = m.group(1), m.group(2)
    if not kind:
        raise HTTPException(404, "Not a Spotify track or playlist link")
    return {"kind": kind, "key": key}


@app.get("/{kind}/{key}")
def lookup(kind: str, key: str):
    if kind not in ("track", "playlist") or not re.fullmatch("[a-zA-Z0-9]{22}", key):
        raise HTTPException(404)
    try:
        rows, notice = metadata(kind, key)
        return {"rows": rows, "notice": notice}
    except (OSError, ValueError, TypeError, KeyError, IndexError, s.UserError) as exc:
        raise HTTPException(502, "Metadata unavailable") from exc


class TempFileResponse(FileResponse):
    """FileResponse that always removes its temporary folder, even if the client disconnects."""

    def __init__(self, path, folder, **kwargs):
        super().__init__(path, **kwargs)
        self._folder = folder

    async def __call__(self, scope, receive, send):
        try:
            await super().__call__(scope, receive, send)
        finally:
            self._folder.cleanup()


class TrackRequest(BaseModel):
    title: str = Field(default="", max_length=500)
    artist: str = Field(default="", max_length=500)
    id: str | None = Field(default=None, max_length=40)
    # Optional YouTube URL picked by the user from the candidate list.
    url: str | None = Field(default=None, max_length=500)


@app.get("/candidates")
def candidates(title: str = "", artist: str = "", seconds: int = 0, limit: int = 4):
    """Top YouTube matches for a track so the user can pick the right version."""
    title = title.strip()[:500]
    artist = artist.strip()[:500]
    if not title:
        raise HTTPException(400, "Track title is required")
    artists = [a.strip() for a in artist.split(",") if a.strip()]
    meta = s.TrackMeta(
        title=title,
        artists=artists,
        duration=max(0, min(seconds, 3600)) or None,
    )
    try:
        found = s.search_youtube(s.build_query(meta), 8, [])
    except s.UserError as exc:
        raise HTTPException(502, "YouTube search failed: " + str(exc)[:200]) from exc
    ranked = s.rank_candidates(found, meta, prefer_video=False)
    return {"rows": [
        dict(
            id=c.get("id") or "",
            title=c.get("title") or "",
            channel=c.get("channel") or "",
            seconds=round(float(c.get("duration") or 0)),
            views=int(c.get("views") or 0),
            url=c["url"],
            score=round(float(sc), 3),
        )
        for sc, c in ranked[:max(1, min(8, limit))]
    ]}


class Export(BaseModel):
    format: str
    tracks: list[TrackRequest] = Field(default_factory=list, max_length=100)
    # backwards compatibility with the old client
    sources: list[str] = Field(default_factory=list)


def download_source(track: TrackRequest, folder: Path) -> Path:
    """Find the track on YouTube with yt-dlp and download the best audio stream."""
    if track.id and re.fullmatch(r"[A-Za-z0-9]{22}", track.id):
        raw = "https://open.spotify.com/track/" + track.id
    else:
        raw = " - ".join(p for p in (track.artist.strip(), track.title.strip()) if p)
    if not raw:
        raise s.UserError("empty track query")
    args = SimpleNamespace(format="opus", limit=8, dry_run=False, choose=False,
                           show_candidates=False, force=True)
    chosen_url = track.url.strip() if track.url and s.youtube_video_id(track.url) else None
    result = s.process_target(raw, args, folder, [], chosen_url=chosen_url)
    files = [p for p in folder.iterdir()
             if p.is_file() and p.suffix.lower() == ".opus" and not p.name.endswith(".part")]
    if result != "done" or not files:
        raise s.UserError("download failed: " + raw)
    return max(files, key=lambda p: p.stat().st_size)


@app.post("/save")
async def save(payload: Export, request: Request):
    if payload.format not in FORMATS or not 1 <= len(payload.tracks) <= 100:
        raise HTTPException(400, "Invalid format or selection")
    ext, mime, args = FORMATS[payload.format]

    folder = tempfile.TemporaryDirectory(prefix="spotidl-", ignore_cleanup_errors=True)
    root = Path(folder.name)
    audio = root / ("audio." + ext)
    cancel_event = threading.Event()

    def build():
        _local.procs = set()
        _local.cancel_event = cancel_event
        try:
            if len(payload.tracks) == 1:
                work = root / "src"
                work.mkdir()
                src = download_source(payload.tracks[0], work)
                convert(src, audio, args)
                return audio, mime, s.safe_filename(src.stem) + "." + ext
            dest = root / "tracks.zip"
            with ZipFile(dest, "w", compression=ZIP_STORED) as archive:
                for i, track in enumerate(payload.tracks, 1):
                    work = root / f"src{i}"
                    work.mkdir()
                    src = download_source(track, work)
                    convert(src, audio, args)
                    archive.write(audio, f"{i:03d} - {s.safe_filename(src.stem)}.{ext}")
                    audio.unlink()
            return dest, "application/zip", "SpotiDL.zip"
        finally:
            _local.procs = None

    task = asyncio.create_task(asyncio.to_thread(build))
    ok = False
    try:
        while not task.done():
            if await request.is_disconnected():
                # The browser cancelled (fetch abort): kill yt-dlp/ffmpeg and drop temp files.
                cancel_event.set()
                try:
                    await task
                except BaseException:
                    pass
                raise HTTPException(499, "Cancelled")
            await asyncio.sleep(0.25)
        dest, mime, name = await task
        ok = True
        # The temp folder is removed by TempFileResponse once the file is sent or the client aborts.
        return TempFileResponse(dest, folder, media_type=mime, filename=name)
    except HTTPException:
        raise
    except DownloadCancelled as exc:
        raise HTTPException(499, "Cancelled") from exc
    except s.UserError as exc:
        raise HTTPException(502, "Could not download track: " + str(exc)[:300]) from exc
    except (OSError, subprocess.SubprocessError) as exc:
        raise HTTPException(422, "Conversion failed") from exc
    finally:
        if not ok:
            cancel_event.set()
            folder.cleanup()


def cleanup_stale_temps():
    """Remove temporary folders left over from an interrupted previous run."""
    base = Path(tempfile.gettempdir())
    for path in base.glob("spotidl-*"):
        if path.is_dir() and not path.is_symlink():
            shutil.rmtree(path, ignore_errors=True)


if __name__ == "__main__":
    cleanup_stale_temps()
    bundle_js()  # fail fast if app.ts cannot be compiled
    uvicorn.run(app, host="127.0.0.1", port=8765)
