# StreamISO catalog

The catalog service: it scans the media folders, serves the web page and the HTTP API
([`../docs/API.md`](../docs/API.md)), keeps the user's edits and resume positions in a database (`data/streamiso.db`)
and the covers in `data/`, looks discs up on TMDB and MusicBrainz, and drives the player (libVLC in the player
container). It is written in Go with the standard library and one package, [modernc.org/sqlite](https://gitlab.com/cznic/sqlite)
(SQLite in pure Go, so it builds without cgo), and runs as the `catalog` service of
[`../docker-compose.yml`](../docker-compose.yml). Its image also holds the web page, built from [`../web`](../web),
which it serves at `/` and `/player` and under `/static/`.

The first version was written in Python. This one gives the same answers, so nothing changed for the web page, the TV
apps or the Android app. It read and wrote the same files too, until the edits and resume positions moved into the
database. The catalog does not read those files (`library.json`, `resume.json`); `tools/import-0.7.sh` brings them in
from outside. The Python code is in the repository's history.

## Architecture

Hexagonal ("ports and adapters"): the rules and the use cases in the middle know nothing about files, HTTP, VLC or
TMDB; they talk to the outside world through interfaces (the ports), and the adapters implement them. Dependencies
only point inwards.

```
                         ┌──────────────────────── internal/httpapi ───────────────────────┐
  web page, TV apps ───▶ │  routes, JSON in and out, who may call (Origin, tokens), errors  │
                         └──────────────────────────────┬──────────────────────────────────┘
                                                        ▼
                         ┌────────────────────────── internal/app ─────────────────────────┐
                         │  Catalog     the last scan of the media folders                  │
                         │  Library     the discs as the user sees them, edits, covers      │
                         │  Metadata    TMDB and MusicBrainz lookups, posters, genre names  │
                         │  Playback    open, stop, status, commands, resume, plain video   │
                         └───────────────┬──────────────────────────────┬──────────────────┘
                                         ▼                              ▼
                         ┌── internal/domain ──┐        ┌──────── internal/ports ────────┐
                         │  Disc, titles,      │        │  MediaScanner, Library,        │
                         │  seasons, genres,   │        │  Metadata, Resume, Covers,     │
                         │  edits, CD tracks,  │        │  PlayerState, Player, MovieDB, │
                         │  placeholder cover  │        │  MusicDB, PlainVideo           │
                         └─────────────────────┘        └───────────────▲────────────────┘
                                                                        │ implemented by
                         ┌──────────────────────── internal/adapters ───┴──────────────────┐
                         │  sqlitestore  streamiso.db: the edits and the resume positions    │
                         │  fsstore      meta/, covers, the state file the player watches    │
                         │  media        reads the libraries' folders (ISO, BIN/CUE)         │
                         │  vlc          the player's remote-control port (VLC's commands)   │
                         │  tmdb         The Movie Database's API                            │
                         │  musicbrainz  MusicBrainz and the Cover Art Archive               │
                         │  jellyfin     a Jellyfin server's logins (Jellyfin accounts)      │
                         │  playerapi    the player's plain video (HLS) and picture size     │
                         │  discovery    answers the apps that look for servers (UDP)        │
                         └──────────────────────────────────────────────────────────────────┘
```

| Folder | What is in it |
|---|---|
| `cmd/catalog` | `main.go`, the only place that knows every piece: it builds the adapters and hands them to the use cases |
| `internal/config` | What is read once from the environment (`docker-compose.yml`), the player's passwords, and the first settings of a new install |
| `internal/domain` | The rules, with no I/O: titles from file names, seasons and discs, genre tags, valid edits, CD tracks, the placeholder cover |
| `internal/compat` | Text and JSON rules the API's answers and the stored files depend on (strip, title case, truthiness, rounding half to even, text wrapping), kept from the first version |
| `internal/ports` | The interfaces the use cases need |
| `internal/app` | The use cases. Their errors carry the API's status and message (`app.Failure`) |
| `internal/adapters` | The outside world, one package per thing |
| `internal/httpapi` | The routes: each handler reads the request, calls a use case and writes its answer |

A new outside service (another metadata source, another player) is a new adapter behind an existing port, or a new
port; the use cases and the API stay as they are.

## Building and running

It builds and runs with the rest of StreamISO, from the repository root (the image fetches the web page from
[streamiso-web](https://github.com/getstreamiso/streamiso-web) and bundles it):

```sh
docker compose up -d --build
```

## Tests

Everything runs in Docker, with nothing to install. From this folder:

```sh
docker run --rm -v "$PWD:/src" -w /src golang:1.26-alpine sh tools/check.sh
```

It formats the imports, then runs `go vet` and `go test`. [`internal/golden`](internal/golden) checks the rules
(titles, seasons, search queries, placeholder covers, edits, rounding, text wrapping) against
[`testdata/golden.json`](testdata/golden.json): the answers the first version gave for the same inputs, which the
service must keep giving. [`internal/httpapi`](internal/httpapi) checks which callers may use the API (same
origin, no origin, bearer tokens) and the accounts (setup, login, app tokens, devices, API keys, media tokens, rights, the login throttle),
[`internal/adapters/sqlitestore`](internal/adapters/sqlitestore) checks the database (accounts and sessions, saving
and reopening, a schema from a newer version), and the media and player API
adapters check Blu-ray detection, disc labels and screen sizes.

## Tools

| Script | What it does |
|---|---|
| [`tools/check.sh`](tools/check.sh) | The checks above |
| [`tools/import-0.7.sh`](tools/import-0.7.sh) | Brings the data of StreamISO 0.7 (`library.json`, `resume.json`) into the database: the discs' edits for everyone, and the watched marks and positions for one account. The catalog never reads those files: a new install starts empty. Run it once, after the setup, with the catalog stopped: `docker compose stop catalog`, then `catalog/tools/import-0.7.sh "<name>"` from the repository's folder, then `docker compose start catalog` |
