# SpotGrab95

[![CI](https://github.com/AndreyYaaso/SpotGrab95/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/AndreyYaaso/SpotGrab95/actions/workflows/ci.yml)
[![CodeQL](https://github.com/AndreyYaaso/SpotGrab95/actions/workflows/codeql.yml/badge.svg?branch=main)](https://github.com/AndreyYaaso/SpotGrab95/actions/workflows/codeql.yml)

> **Note:** this project is fully vibe-coded. It works and has been tested, but it comes
> with no guarantees — review the code before relying on it.

<p align="center">
  <img width="861" height="436" alt="image" src="https://github.com/user-attachments/assets/04032634-8236-4bd1-b5dc-43d4f86c1cd7" />
</p>

<p align="center">
  <img width="791" height="722" alt="image" src="https://github.com/user-attachments/assets/08880b55-396e-4851-87f3-d6399086c3cb" />
</p>


SpotGrab95 is a local Go server and TypeScript interface for working with Spotify
track and playlist links. It reads metadata from Spotify, finds matching sources
with `yt-dlp` and converts audio with FFmpeg. Public previews work without an API key.
See [Playlist pages](#playlist-pages) for lists longer than 100 tracks.

With Docker or `npm start`, SpotGrab95 runs locally at **[http://127.0.0.1:8765/](http://127.0.0.1:8765/)**.

Prefer the terminal? [Install the CLI](#install-the-spotgrab-command) to run `spotgrab` from any folder.

## Tech stack

| Layer | Tools and responsibilities |
|---|---|
| Backend and CLI | Go 1.24+ (1.26 in Docker and CI), standard library HTTP server, goroutines, cancellation via contexts and ZIP archives |
| Browser | HTML, CSS and TypeScript in strict mode, native DOM and Fetch APIs |
| Frontend build | Node.js 24 in Docker and CI, npm, esbuild and the TypeScript compiler |
| Spotify metadata | Public embed and oEmbed pages, optional Web API access with OAuth 2.0 and PKCE, local JSON import |
| Media | yt-dlp for source search and retrieval, FFmpeg for conversion and tags. The Docker image includes Python 3.11 for yt-dlp. |
| Packaging | Multi-stage Dockerfile |
| Testing and automation | Go tests and race detector, Playwright browser test, GitHub Actions and CodeQL |

## Running with Docker

Start Docker and run these commands from the project folder with port 8765 free.

```bash
docker build -t spotgrab95 .
docker run -d --init --name spotgrab95 -p 127.0.0.1:8765:8765 spotgrab95
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Your browser saves the files.
Use `docker stop spotgrab95` to stop the container, `docker start spotgrab95` to
start it again and `docker logs -f spotgrab95` to follow logs. After code changes,
stop the container, run `docker rm spotgrab95` and repeat the build and run commands.

## Running the web app locally

Install Go 1.24+, Node.js 22.6+ with npm, FFmpeg and yt-dlp with its default
dependencies. Make sure both executables are on PATH.

```bash
npm ci
npm start
```

Open [http://127.0.0.1:8765/](http://127.0.0.1:8765/). Use Ctrl+C to stop.
The start script builds the TypeScript client into `dist/` and runs `go run ./cmd/spotgrab serve`.
Run it from the project folder with the SpotGrab95 container stopped.

Run `go build ./cmd/spotgrab` to build the CLI. Web mode also requires `dist/` in the working
directory. Docker builds both parts and includes Python for yt-dlp.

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
   `SpotGrab95.zip`.

Temporary files live in the OS temp directory (e.g. `%TEMP%\spotgrab-*` on Windows,
`/tmp/spotgrab-*` on Linux) and are removed after the file is sent or the request is
cancelled.

### Playlist pages

**The public Spotify embed used by SpotGrab95 only shows the first 100 playlist
entries.** This is a preview limit. A playlist can contain more tracks.
Album links are currently unsupported. To see entries 101 and beyond, choose
**Next** below the list and connect Spotify or open a Spotify playlist export
(`Playlist1.json`).
For the live API, register http://127.0.0.1:8765/ as an exact redirect URI in
the Spotify developer dashboard, enter the public Client ID and choose Connect
Spotify. The browser uses PKCE and keeps the access token in memory. Do not enter
a client secret. API access depends on the app and playlist permissions.

Previous and Next move through 100 entries at a time. Selections and ZIP exports
are per page. Imported JSON stays in the browser while browsing.

## Project layout

| File | Description |
|---|---|
| `cmd/spotgrab/main.go` | CLI entry point and server startup |
| `internal/server/` | HTTP handlers, validation, concurrent exports and ordered ZIP archives |
| `internal/model/` | Track data shared across packages |
| `internal/spotify/` | Spotify link resolution and track and playlist metadata |
| `internal/youtube/` | Search, candidate ranking and URL validation |
| `internal/media/` | Format presets, conversion and metadata tags |
| `internal/process/` | External processes and cancellation on Windows and Unix |
| `internal/install/` | `spotgrab install` / `uninstall`: builds the CLI, installs it and updates PATH |
| `web/index.html` and `web/css/style.css` | Markup and styles |
| `web/src/` | TypeScript entry point, API calls, playlist pages, authentication and UI helpers |
| `tests/` | All Go tests, the playlist benchmark and the Playwright browser test (`test.ts`) |
| `dist/` | Generated web assets served by Go |
| `.github/workflows/` | CI and CodeQL workflows |
| `downloads/` | Default CLI output folder |

### Server routes

| Route | Description |
|---|---|
| `GET /` | `web/index.html` |
| `GET /style.css` | Web interface styles |
| `GET /app.js` | client bundle, compiled from `web/src/app.ts` by esbuild before startup |
| `GET /resolve?url=...` | normalises any Spotify link/URI/ID to `{kind, key}` (including short links) |
| `GET /track/<id>` | track metadata: `{rows: [{title, artist, seconds, id}], notice}` |
| `GET /playlist/<id>` | playlist tracks from the public Spotify embed page (up to 100 entries) |
| `GET /candidates?title=&artist=&seconds=&limit=` | top YouTube variants for a track (`url`, `title`, `channel`, `seconds`, `views`, `score`) |
| `POST /save` | body `{format, tracks: [{id, title, artist, url?}]}` → file or ZIP; `url` is an optional chosen YouTube variant; aborts the download and removes temp files if the client disconnects |

The server listens on `127.0.0.1` only, validates `Host`/`Origin`, and sends no-store
cache headers.

## CLI

The CLI shares the Go engine with the web server and downloads one track per target.
Playlist links are rejected in the terminal; use the web UI (`spotgrab serve`) for playlists.

### Install the `spotgrab` command

You need Go 1.24+ to build the CLI. For media processing, install `yt-dlp` and
`ffmpeg` separately and make sure both are on your `PATH`. The installer checks
for them. The standalone CLI works without Node.js, Docker or a running web server.

If you already have the repository, run only the last command from its root.

```bash
git clone https://github.com/AndreyYaaso/SpotGrab95.git
cd SpotGrab95
go run ./cmd/spotgrab install
```

The installer adds the executable's folder to your user `PATH`.

| Platform | Default executable |
|---|---|
| Windows | `%LOCALAPPDATA%\Programs\SpotGrab95\spotgrab.exe` |
| Linux and macOS | `~/.local/bin/spotgrab` |

Open a new terminal in any folder and verify the installation.

```bash
spotgrab --version
spotgrab --help
```

If PowerShell can't find `spotgrab`, restart the terminal app and run
`Get-Command spotgrab`. To check the default installation directly, run
`& "$env:LOCALAPPDATA\Programs\SpotGrab95\spotgrab.exe" --version`.

### Use the installed CLI

By default, `downloads` is created in the folder where you run the command.
Use `-o` with an absolute path to save files in the same place every time.

```bash
# pick one of the 4 suggested YouTube variants
spotgrab "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT" -f mp3

# skip the question and take the best match
spotgrab "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT" -f mp3 --best

# choose an output folder
spotgrab "https://open.spotify.com/track/..." -f flac -o ~/Music
```

### Update or uninstall

After updating your local source tree, run `go run ./cmd/spotgrab install`
again from the repository root to rebuild and replace the installed command.

To remove the CLI, run `spotgrab uninstall`. On Windows, if the executable
is in use, close it and run `go run ./cmd/spotgrab uninstall` from the repository root.

| Installer option | Purpose |
|---|---|
| `--bin-dir DIR` | Choose a custom install folder. Pass the same folder when uninstalling. |
| `--src DIR` | Build from a different source directory. |
| `--no-path` | Leave your user `PATH` unchanged during installation. |

### Run from the source tree

```bash
# default: best video (max resolution) + best audio, mp4
go run ./cmd/spotgrab "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT"

# audio only, then choose one of the 4 suggested variants
go run ./cmd/spotgrab "https://open.spotify.com/track/..." -f mp3
go run ./cmd/spotgrab "https://open.spotify.com/track/..." -f opus

# multiple single tracks and a custom output folder
go run ./cmd/spotgrab "spotify:track:..." "https://open.spotify.com/intl-ru/track/..." -o ~/Music

# see what matches without downloading
go run ./cmd/spotgrab "https://open.spotify.com/track/..." --dry-run --show-candidates

# a plain text query also works
go run ./cmd/spotgrab "Rick Astley - Never Gonna Give You Up"
```

When a track is found, the CLI prints the top 4 YouTube variants and asks which one to
download: press `1`–`4`, Enter for the best match, or `q` to cancel. `--best` picks the
top match without asking. Without input (for example in a pipe) the top match is used.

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
| `--choose` | pick one of the 4 variants interactively (default) |
| `--best` | take the top match without asking |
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
2. Metadata (title, artists, duration, release date, cover URL) is taken from the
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
6. The CLI uses yt-dlp metadata and thumbnails. FFmpeg adds available track tags and Spotify artwork where supported. Opus uses the source thumbnail. Web exports strip metadata.

## Tests and CI

After `npm ci`, run `npm test` to build the client and run the Go tests.
The tests use local fixtures. Install FFmpeg to include audio conversion.

| Test | What it checks |
|---|---|
| `TestMetadata` | Spotify IDs, links, URIs and parsing of track and playlist metadata |
| `TestRanking` | Match ranking and rejection of unrelated video hosts |
| `TestSave` | Request validation, error responses, file cleanup and ZIP entries |
| `TestConversion` | Encoding and decoding a synthetic tone with all eight web presets |
| `TestParallelOrder` | Worker limit and ZIP order when tracks finish out of order |
| `TestParallelFailure` | Cancellation and cleanup of running workers after an export fails |
| `TestEnvPath`, `TestFindSourceRoot`, `TestBanner` | `spotgrab install` helpers: PATH list editing, source tree lookup and the install banner |

### Additional checks

```bash
npm run typecheck
go vet ./...
go test -v -race -cover "-coverpkg=./..." ./tests
go test -run '^$' -bench BenchmarkPlaylist -benchtime=1x ./tests
```

The race detector requires a supported architecture and cgo. The benchmark
simulates nine tracks with 100 ms of latency each. It measures scheduling and
archive creation, independent of network speed.

The optional `npm run test:live` exercises the download dialog in Chrome.
It requires a running server and network access. CI skips this test.

### GitHub Actions

Pushes to `main` and pull requests start two workflows. Both support manual runs.

| Workflow | Checks |
|---|---|
| [CI](.github/workflows/ci.yml) | Three parallel jobs check Go, type-check and bundle the UI, and start a Docker container to verify the HTML, JavaScript and CSS responses. |
| [CodeQL](.github/workflows/codeql.yml) | Scans Go and JavaScript/TypeScript with extended security queries. Also runs every Monday at 04:27 UTC. |

The badges show workflow status on `main`. Review individual findings in the repository’s code scanning alerts.

## Limitations and tips

- The web app accepts track and playlist links. See [Playlist pages](#playlist-pages)
  for the 100-entry preview limit and options for longer playlists.
- Each web export accepts up to 100 selected tracks. The server processes up to
  three tracks concurrently across browser tabs. These limits apply to batches
  and concurrent work. SpotGrab95 has no daily per-IP counter for individual tracks.
- External services can still throttle requests. The [Spotify Web API](https://developer.spotify.com/personal/documentation/web-api/concepts/rate-limits-personal)
  applies quotas and short-term rate limits. Public embed requests are separate
  from Web API calls. [YouTube](https://github.com/yt-dlp/yt-dlp/wiki/Extractors)
  may limit a guest session or account, and [IP-based restrictions](https://github.com/yt-dlp/yt-dlp/wiki/FAQ#http-error-429-too-many-requests-or-402-payment-required)
  can affect users sharing a connection. If you get HTTP 429, pause requests and
  respect the server's `Retry-After` header when present.
- Public previews work without signing in. If YouTube asks to sign in or complains
  about a bot, update `yt-dlp`; the CLI additionally accepts `--cookies` /
  `--cookies-from-browser` flags.
- If the log says `No supported JavaScript runtime could be found`, install Node.js, Deno
  or Bun.
- Only download content you have the right to download, and only for personal use.
