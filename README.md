# SpotGrab95

> **Note:** this project is fully vibe-coded. It works and has been tested, but it comes
> with no guarantees — review the code before relying on it.

<p align="center">
  <img width="861" height="436" alt="image" src="https://github.com/user-attachments/assets/04032634-8236-4bd1-b5dc-43d4f86c1cd7" />
</p>

<p align="center">
  <img width="791" height="722" alt="image" src="https://github.com/user-attachments/assets/08880b55-396e-4851-87f3-d6399086c3cb" />
</p>


Paste a Spotify track (or playlist) link, get the audio in the format you choose.
Everything runs locally: a small FastAPI server and a TypeScript UI, with `yt-dlp` and
`ffmpeg` doing the actual search and download. No third-party APIs or API keys are
required — only the public Spotify pages (embed / oEmbed) and YouTube.

**Local address:** Whether you use Docker Compose or `npm start`, SpotGrab95 runs on your computer at **[http://127.0.0.1:8765/](http://127.0.0.1:8765/)**.

## Running with Docker Compose

Start Docker Desktop and run `docker compose up --build` in the project folder.
Open http://127.0.0.1:8765/ exactly as shown. The server checks the host and origin.
Stop any local server on port 8765 first. Files are saved by the browser.
Run `docker compose down` from the same folder to remove the container.

## Running the web app

Requirements (Windows, Linux and macOS are all supported):

- Python 3.9+
- Node.js 20+ (22.6+ to run `test.ts` directly)
- `ffmpeg` in `PATH`
- `yt-dlp` (installed via pip or as an executable)

First go to the project directory — the folder that contains this `README.md`.
All commands below are run from there; no absolute paths are needed.

**Windows (PowerShell / cmd):**

```powershell
npm.cmd ci
python -m pip install -r requirements.txt
npm.cmd start
```

**Linux / macOS (bash):**

```bash
npm ci
python3 -m pip install -r requirements.txt
npm start
```

If `python` is not available on Linux, either use `python3` or create a virtual
environment and run everything from it (`python3 -m venv .venv && . .venv/bin/activate`).
Note that `npm start` calls `python webapp.py`, so on distros without a `python` alias
activate a venv first or run `npm run build && python3 webapp.py`.

System packages on Debian/Ubuntu:

```bash
sudo apt install ffmpeg python3 python3-pip nodejs npm
```

Then open **http://127.0.0.1:8765/**.

`npm start` runs `webapp.py` on `127.0.0.1:8765`; the server compiles `app.ts` to
JavaScript in memory with esbuild (via Node.js) on startup, so there are no `.js` files
in the project. `npm run build` performs the same compilation and reports the bundle size.
To restart, stop the process listening on port 8765 and run the command again. Do not
keep another server (for example `python -m http.server`) on the same port: it will serve
the page without the API and the app will look broken.

## Using the web app

1. Paste a Spotify link into the field at the top. Supported formats:
   - `https://open.spotify.com/track/<id>` (with `?si=...`, `intl-ru`, etc. — all fine)
   - `https://open.spotify.com/playlist/<id>`
   - `spotify:track:<id>` / `spotify:playlist:<id>`
   - short links `https://spotify.link/...` / `https://spoti.fi/...`
   - a bare 22-character track ID
2. The track list appears with title, artist and duration. A single track is selected
   automatically; for a playlist tick the tracks you want (or use **Select available**).
   For a pasted track the app shows 4 YouTube variants (title as a blue link that opens
   YouTube in a new tab, channel, duration, views, match score); the best match is
   preselected and the chosen variant is downloaded. In a playlist press
   **Choose YouTube variant…** under a track to pick its source the same way.
3. Pick a format at the bottom: FLAC, WAV 16-bit, WAV 24-bit, MP3 320/256/192/128 kbps,
   or OGG Vorbis.
4. Click **Download** (or **Save ZIP** for several tracks). A Windows 95-style dialog
   appears:
   - *Wait please, we are downloading…* with a progress bar while YouTube is searched
     and the audio is fetched;
   - **Cancel** (or the close button / Esc) aborts the request, kills the running
     `yt-dlp`/`ffmpeg` processes and deletes the temporary files immediately;
   - *Download ready: filename* — **Save** hands the file to the browser, **Cancel**
     discards it.
5. A single track is saved as `<Artist> - <Title>.<ext>`; multiple tracks go into
   `SpotiDL.zip`.

Temporary files live in the OS temp directory (e.g. `%TEMP%\spotidl-*` on Windows,
`/tmp/spotidl-*` on Linux) and are removed after the file is sent or the request is
cancelled. Leftovers from crashed runs are cleaned up on server start.

No accounts, tokens, cookies or environment variables are needed — the web app only uses
public Spotify pages and plain yt-dlp requests.

## Project layout

| File | Description |
|---|---|
| `webapp.py` | FastAPI server: serves the page, fetches Spotify metadata, handles `POST /save` (download via yt-dlp, convert with ffmpeg), cleans up temp files |
| `index.html` | Page markup and styles (Windows 95 look), including the download dialog |
| `app.ts` | Client logic (TypeScript): link parsing, track list, selection, dialog, download. Compiled in memory by `webapp.py` with esbuild — no `.js` sources or build artifacts in the project |
| `spotidl.py` | Core engine: Spotify metadata, YouTube search and candidate scoring, download, tags/cover via mutagen. Also usable as a CLI |
| `test.ts` | Live Playwright smoke test of the web app (TypeScript, run with Node.js 22.6+) |
| `test_web.py` | Unit tests: metadata notices and match scoring on a playlist sample |
| `downloads/` | Output folder for the CLI (not used by the web app) |
| `PLAN.md` | Task notes and current state |
| `package.json` | `build` / `start` / `test` / `test:live` scripts and dev dependencies |
| `requirements.txt` | Python dependencies (fastapi, uvicorn, yt-dlp, mutagen) |

### Server routes

| Route | Description |
|---|---|
| `GET /` | `index.html` |
| `GET /app.js` | client bundle, compiled from `app.ts` in memory on request |
| `GET /resolve?url=...` | normalises any Spotify link/URI/ID to `{kind, key}` (including short links) |
| `GET /track/<id>` | track metadata: `{rows: [{title, artist, seconds, id}], notice}` |
| `GET /playlist/<id>` | playlist tracks from the public Spotify embed page (up to 100 entries) |
| `GET /candidates?title=&artist=&seconds=&limit=` | top YouTube variants for a track (`url`, `title`, `channel`, `seconds`, `views`, `score`) |
| `POST /save` | body `{format, tracks: [{id, title, artist, url?}]}` → file or ZIP; `url` is an optional chosen YouTube variant; aborts the download and removes temp files if the client disconnects |

The server listens on `127.0.0.1` only, validates `Host`/`Origin`, and sends no-store
cache headers.

## CLI

The original command-line tool uses the same engine. Run it from the project
directory; on Linux use `python3` instead of `python` if needed.

```bash
# default: best video (max resolution) + best audio, mp4
python spotidl.py "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT"

# audio only
python spotidl.py "https://open.spotify.com/track/..." -f mp3
python spotidl.py "https://open.spotify.com/track/..." -f opus

# pick manually from the top 5 candidates
python spotidl.py "https://open.spotify.com/track/..." --choose

# multiple tracks and a custom output folder
python spotidl.py "spotify:track:..." "https://open.spotify.com/intl-ru/track/..." -o ~/Music

# see what matches without downloading
python spotidl.py "https://open.spotify.com/track/..." --dry-run --show-candidates

# a plain text query also works
python spotidl.py "Rick Astley - Never Gonna Give You Up"
```

Files are saved to `./downloads/<Artist> - <Title>.<ext>` (`-o` or `--outdir` changes the
folder; any path works, e.g. `-o ~/Music`).

### CLI formats

| `-f` | File | Contents |
|---|---|---|
| `best` (default) | `.mp4` | best video at the highest resolution (up to 4K/8K) + best audio |
| `video` | `.mp4` | alias for `best` |
| `mp3` | `.mp3` | LAME VBR V0 (~245 kbps) |
| `m4a` | `.m4a` | original YouTube AAC stream, no re-encode |
| `opus` | `.opus` | original YouTube Opus stream |
| `flac` | `.flac` | lossless container (the source is still lossy) |

### CLI flags

| Flag | Description |
|---|---|
| `-f, --format {best,mp3,m4a,opus,flac,video}` | output format (default `best`) |
| `-o, --outdir DIR` | output folder (default `./downloads`) |
| `--choose` | show the top 5 candidates and pick manually |
| `--show-candidates` | show all candidates with scores |
| `--dry-run` | find and print the selection without downloading |
| `--force` | re-download even if the file already exists |
| `--limit N` | number of YouTube results to inspect (default 8) |
| `--cookies FILE` | `cookies.txt` for yt-dlp |
| `--cookies-from-browser BROWSER` | take cookies from a browser: `chrome`, `firefox`, `edge`, `brave`, ... |

## How it works

1. A track ID is extracted from the link. Supported: `open.spotify.com/track/<id>`,
   `intl-xx` and `embed` variants, `spotify:track:`, short `spotify.link`/`spoti.fi`
   links, and a bare 22-character ID.
2. Metadata (title, artists, duration, release date, 640×640 cover) is taken from the
   Spotify embed page (`__NEXT_DATA__`), with oEmbed as a fallback. The embed endpoint
   occasionally returns 504, so the code retries with short timeouts before falling back.
3. `yt-dlp` searches YouTube (`ytsearch8:<artist> - <title>`).
4. Candidates are scored by: title match, artist in the title or channel, duration
   match, channel trust (`- Topic`, verified, `official`), penalties for
   `live/cover/karaoke/remix/slowed/...`, and a small view-count bonus. Video mode uses
   different weights.
5. Download: via `yt-dlp` (CLI `best` uses `bv*+ba/b` sorted by `res,fps,br`, merged to
   mp4). The web app always fetches the best audio stream (`opus`) and converts it with
   `ffmpeg` to the selected format.
6. Tags and cover (CLI, when `mutagen` is installed): title, artist, album, release date,
   genre, composer, lyricist, label, Spotify cover, source link; album/label/composer are
   enriched from the YouTube Music auto-description (`Provided to YouTube by ...`).
   The web app converts without metadata (`-map_metadata -1`).

## Tests

```bash
npm test                # check that app.ts compiles + unit tests for webapp metadata
python3 -X utf8 -m unittest test_web.Notice
node test.ts            # live smoke test (server must be running, needs Chrome and network)
```

On Windows use `npm.cmd` and `python` instead of `npm` and `python3`.

## Limitations and tips

- Tracks and playlists are supported; albums are not.
- Playlists are read from the public Spotify embed page and may be truncated at the first
  100 tracks.
- The web app works without cookies or tokens. If YouTube asks to sign in or complains
  about a bot, update `yt-dlp`; the CLI additionally accepts `--cookies` /
  `--cookies-from-browser` flags.
- If the log says `No supported JavaScript runtime could be found`, install Node.js, Deno
  or Bun.
- Only download content you have the right to download, and only for personal use.
