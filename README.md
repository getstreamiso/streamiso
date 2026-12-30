<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo-light.svg" alt="StreamISO" width="520">
  </picture>
</p>

<p align="center">
  <b>Your DVD ISO and audio CD collection, as a self-hosted streaming library.<br>
  Real DVD menus, in any browser or on your TV.</b>
</p>

<p align="center">
  <img alt="Docker Compose" src="https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white">
  <img alt="Vibe coded" src="https://img.shields.io/badge/vibe-coded-ff69b4">
  <img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-blue">
  <img alt="Status: early prototype" src="https://img.shields.io/badge/status-early%20prototype-orange">
</p>

# StreamISO

StreamISO scans folders of DVD `.iso` images and audio CD images (`.cue` + `.bin`), shows them as a poster grid,
and plays them with the original menus, extras, audio tracks and subtitles. Playback is **real disc navigation**
(VLC + libdvdnav) running on your server and streamed to the browser over WebRTC, so a TV or any device with a
modern browser can use your discs without decoding anything itself.

> **Status: early prototype (v0.7).** Built for a single viewer on a home network. See [Limitations and security](#limitations-and-security).

## Screenshots

<p align="center">
  <img src="assets/screenshots/catalog.jpg" alt="Catalog" width="640"><br>
  <sub>StreamISO user catalog</sub>
</p>

<p align="center">
  <img src="assets/screenshots/dvd-menu.gif" alt="Navigating a DVD's own menus in the browser" width="640"><br>
  <sub>Navigating a DVD's real menus in the browser (VLC + libdvdnav, streamed over WebRTC)</sub>
</p>

## About this project (read this first)

**StreamISO is a "vibe coded" project.** It was designed, written and debugged in a long conversation between its
author, who steered the idea and tested every build on a real home server, and an AI assistant
([Claude](https://claude.ai) by Anthropic), which wrote essentially all of the code and this documentation.

What that means in practice:

- It works for the author's setup, but it has had **no formal code review and no security audit**, and its automated
  tests cover only parts of it (the catalog's rules and API access in Go, the library's rules in the web page). Most
  pieces were exercised with a real VLC, real disc images and mock servers during development.
- The author tested the play button, DVD menus, audio CDs and resume on a Windows PC with Docker Desktop and on a phone browser (see [Running on Windows](#running-on-windows)).
  Other setups (Linux servers, TVs, other browsers) and the TMDB lookups have had less testing, and some pieces were only checked against simulated services while building.
  If something misbehaves, please open an issue with the details.
- Treat it as a home-lab tool. Read the code before you trust it, and do not expose it to the internet.

Bug reports, fixes and tests are very welcome. See [Contributing](#contributing).

## Why this exists

A shelf of DVDs and CDs you own is awkward to use: the discs are in a box, the TV has no drive, and ripping to
plain video files throws away the menus, extras, language and subtitle choices that make a DVD a DVD.

StreamISO keeps the disc **as it is** (an `.iso` or a BIN/CUE image) and gives it a modern front door: a poster library,
search and filters, covers and metadata, a streaming-style player with a seek bar, and "continue where you left off".
The server does the work that an old DVD player would do, and any screen with a browser becomes the TV.

## Features

**Library**
- A bar on top with a tab for your **Favorites** and one for each library, a search across all of them, and your user button (account, settings, refresh, log out)
- Poster grid per library, with "Continue watching" first, then "Up next" (the next disc of each series begun), and a sort button (title, year, recently added, series). The eye button next to it hides the discs marked watched (a search still finds them)
- "Watching now" above the tab: the discs you opened, and the ones others opened with watching together on, with who watches them. Click one to join it when watching together is on, else to open its page
- Each disc's options in one menu (**⋮**): play or continue, start over, mark watched, add to favorites, edit metadata
- Automatic covers, synopses, years and genres: **TMDB** for DVDs (free API key), **MusicBrainz + Cover Art Archive** for CDs (no key)
- Smart matching for long file names (falls back to shorter names, down to the series name), plus **Search online as** in the editor: it lists what TMDB or MusicBrainz finds, and asks before replacing the details with the one you pick
- Season discs get the poster of their own season (`Show S02 D1.iso`, or a season set in the editor)
- The discs of a season, or of a film on several discs (`Titanic Disc 2.iso`), form one card
- **Choose online poster** in the editor shows every poster TMDB has for the title, and the other titles the search finds
- Metadata you control: title, year, genres, synopsis, **season / disc number**, watched flag, custom cover
- Covers fill their space, or are shown whole (centered over a blurred copy of themselves) if you choose so in the editor; audio CD covers are square
- Edits are tied to a fingerprint of each image, so renaming or moving files loses nothing
- Navigable with arrow keys (TV remote)

**DVD playback**
- The actual disc: menus, buttons, chapters, extras, audio and subtitle selection (VLC + libdvdnav)
- Streaming-style control bar: play/pause, seek bar with times, chapter skip, ±10 s, volume, audio and subtitle menus, **Disc menu** button, fullscreen
- A big play button starts the disc, so the menu never starts half-played and the browser allows sound
- Remote-friendly: media keys and arrow keys work; the arrows go straight to the disc menu, and through the catalog when the stream page does not have the keyboard

**Audio CDs (BIN/CUE)**
- Cover, artist, track list, previous/next track, gapless playback
- Track titles and artists from the cue sheet

**Resume**
- Remembers where you stopped, for DVDs and CDs (track and time). Discs in progress are listed first, under **Continue watching**, with a progress bar on the poster: click to continue, **↺** to start over, **✕** to remove it from the list (it then starts over)
- A DVD played to its end is marked watched, and the next disc of its season opens by itself at its first episode (Settings > Playback > Play the next disc by itself)
- Playback speed from 0.5× to 2× (the player's speed button), the sound stretched to it

**Watching together**
- Off until whoever opened the disc turns it on: the player's people button (**Watch together**), or the TV bar's button. **Watch together** on a disc's page opens it with watching together already on
- Everyone in a session sees the same picture at the same moment: a session is one stream. Its player page is the invitation (**Copy the invitation link** in the player's people button, or a click in "Watching now"), for anyone with an account
- The people button lists who is watching, and has a chat and reactions (❤️ 😂 😮 😢 👏 🔥) that float over the picture for everyone; on the TVs, messages and reactions show over the picture and the color keys send reactions
- Whoever opened the disc chooses who controls it: everyone watching (the default), or the people they tick. The others see who controls it, and their controls are out of reach
- Leaving a session you joined leaves it playing for the others

**Phone remote**
- The phone as the remote of a disc playing elsewhere (a TV, a computer): the remote button beside a disc in "Watching now", or the QR code in the TV bar's people button. Play and pause, chapters and seeking, the arrows, OK and menus of a disc, the volume, the audio and subtitle tracks, a CD's tracks, and Stop
- It drives the session without watching it (it is not listed among the viewers); whoever may not control the session sees who does

**DLNA**
- TVs, phones and game consoles find the server in their own player (DLNA), and browse the films and the series as
  the account chosen in the settings sees them; a disc plays past its menus, at its first part or where it was left
  (see [DLNA](#dlna))

**Setup**
- Video encoded on the server's Intel graphics chip when there is one ([Graphics chip](#graphics-chip)), else on the CPU
- Docker Compose, no GPU required, nothing to install besides Docker (the web page is built inside the image)
- Libraries chosen in the app, as in Jellyfin: a name, a kind (DVDs and Blu-rays, or audio CDs) and folders picked in a folder browser

## How it works

```
Browser / TV ──> catalog (port 8080) ── writes ──> state/<n>/current ──> player's session n opens the disc
      │               │
      │               └── player controls ──> session n's remote-control port 4211+n (internal only)
      └───────── WebRTC (port 8081) <── player (libVLC, no window)
                   video, audio, menu keys
```

- **catalog**: a small Go service (standard library only), built in hexagonal layers (see [`catalog/README.md`](catalog/README.md)). Scans the images, serves the library UI and API, stores your edits and resume positions, looks up covers, and tells the player which disc to open.
- **player**: a .NET program around libVLC (its own repository, [streamiso-player](https://github.com/getstreamiso/streamiso-player)). libVLC opens the ISO with `dvdnav://`, so the disc menu is interpreted on the server exactly like a hardware player, and decodes it straight into memory: there is no window and no X server. The player encodes the picture (x264) and the sound (Opus) and streams them over WebRTC; the arrows and OK of your browser or remote go back to libVLC on a data channel. It watches the state file written by the catalog and opens the chosen disc.
- **library pages**: each has its own address, to keep as a bookmark or share: `/all`, `/favorites`, `/library/<name>`, `/disc/<id>`, `/genre/<tag>`, `/person/<id>`, with `?q=` for a search. `/` shows the tab chosen last. Leaving the player goes back to the page the disc was opened from.
- **player page** (`/player`): embeds the player's stream page and draws the control bar on top. The bar talks to the catalog, which relays commands to the player's remote-control port (the same text commands as VLC's rc interface), so seeking, volume, tracks and chapters are real libVLC operations.
- One viewing session at a time: opening another disc replaces the current one.

## How it was built

Some of the decisions behind the code, for anyone reading or contributing:

- **Do not re-implement a DVD player.** DVD menus are programs (a virtual machine on the disc). libVLC with libdvdnav already runs them, so StreamISO drives a real libVLC and streams its picture, instead of trying to play ISO files in the browser.
- **No desktop to capture.** StreamISO first ran VLC on a virtual X desktop in [Neko](https://github.com/m1k1o/neko) and streamed that screen. Now libVLC hands each picture (with the menu highlights and subtitles already drawn in) and the sound straight to the player, which encodes and streams them itself. That leaves out the X server, the window manager and the screen capture, and the picture keeps the disc's own size and shape (854x480 for a 16:9 DVD) instead of being scaled to a screen.
- **VLC's rc interface as the control channel.** Everything the control bar does (state, time, seek, volume, chapters, audio and subtitle tracks, DVD menu) goes through a text-based remote-control port, with the commands and replies of VLC's rc interface. `catalog/internal/adapters/vlc` is a small client for it, and the player's `src/Rc.cs` answers it.
- **Audio CDs as one continuous raw stream.** A BIN image is played with VLC's `rawaud` demuxer as a single 44.1 kHz stereo stream, and a track is just a time offset taken from the cue sheet (`catalog/internal/adapters/media/cue.go`). That gives gapless playback and cheap seeking.
- **Discs open paused.** The browser's audio and video connect a moment after VLC starts, so the first seconds used to be lost. VLC now starts paused and is released once the browser is connected (CDs) or the viewer clicks the big play button (DVDs).
- **Resume by position, not by file.** Positions are saved from the player's status poll and keyed by the image fingerprint, so they survive renames. A DVD is resumed by jumping to the saved title and time through rc while still paused.
- **SQLite for your data, files for the rest.** The catalog is rebuilt in memory from a folder scan. Your edits and saved positions live in `data/streamiso.db` (SQLite, through a driver written in Go, so the catalog still builds without a C compiler); covers and lookup results are files in `data/`, and the "what is playing" state is a single file shared with the launcher.
- **A small, typed front end.** The web page is TypeScript with [Preact](https://preactjs.com) (about 4 KB), bundled by Vite into static files that the catalog serves. It has its own repository, [streamiso-web](https://github.com/getstreamiso/streamiso-web), which the catalog's image fetches and bundles when it is built, so nothing needs to be installed, and it makes no external requests. It speaks English and Brazilian Portuguese, following the browser's language, and the API's errors carry a code it translates.
- **Ports and adapters.** The catalog's rules and use cases talk to files, the player, TMDB and MusicBrainz only through interfaces, so each of those can change on its own. It was first written in Python; the Go version gives the same answers, and kept the same files until the database came (the Python code is in the history).

## Technical overview

**Languages and sizes** (about 13,500 lines in total, without documentation)

| Language | Where | Lines |
|---|---|---|
| Go 1.27 | `catalog/cmd`, `catalog/internal`: HTTP API, use cases, rules, and the adapters for files, the player, TMDB and MusicBrainz (with ~690 lines of tests) | ~7,220 |
| C# (.NET 10) | `src` of [streamiso-player](https://github.com/getstreamiso/streamiso-player): the player (libVLC, encoding, WebRTC, the remote-control port, HLS) | ~2,010 |
| TypeScript + Preact | `src` of [streamiso-web](https://github.com/getstreamiso/streamiso-web): the library and the player pages | ~2,870 |
| HTML + JavaScript (ES5) | `www/index.html` of streamiso-player: the stream page the player page embeds | ~250 |
| CSS | streamiso-web's `src/library/library.css`, `src/player/player.css` | ~630 |
| Config | `docker-compose.yml`, the Dockerfiles, the CI workflow | ~220 |
| SVG | logo and icons in `assets/` and streamiso-web's `public/` | |

**Tools and components**

| Tool | Role |
|---|---|
| Go's standard library, and [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) | The whole catalog service: HTTP server, JSON, the clients for the player, TMDB and MusicBrainz; SQLite in pure Go for the database |
| libVLC 3 (Debian 13), through LibVLCSharp | Plays the discs with no window. `dvdnav://` for DVD menus, `bluray://` for Blu-ray, the `rawaud` demuxer for raw CD images |
| FFmpeg with x264, SIPSorcery, Concentus | Encode the picture (H.264) and the sound (Opus), stream them over WebRTC, and write the plain video (HLS) |
| Docker Compose | Two services, `player` and `catalog`, sharing a read-only media mount and a `state/` folder |

Used only while developing (not part of the repository): a real VLC, ffmpeg, dvdauthor and genisoimage to build test discs,
headless Chromium with Playwright for UI checks, and small mock servers standing in for TMDB, MusicBrainz and the Cover Art Archive.

**Ports**

| Port | Service | Published |
|---|---|---|
| 8080 | Catalog web UI and API | yes |
| 8081 | Player: stream page and WebRTC signalling | yes |
| 52000-52100/udp | WebRTC media (an even port per viewer) | yes |
| 7360/udp | Answers the apps that look for servers on the network ([`docs/API.md`](docs/API.md#finding-servers)) | yes |
| 1900/udp | DLNA's SSDP: TVs looking for media servers ([DLNA](#dlna); the `dlna` service, on the host's network) | host network |
| 4212, 4213... | Player remote control (VLC's rc commands), one per session, no authentication | **no**, internal network only |

**Files the app writes**

| Path | Content |
|---|---|
| `data/streamiso.db` | SQLite: the discs' edits (title, year, genres, season, ...), the accounts and their sessions, the settings, and each user's watched marks, favorites and positions, keyed by disc fingerprint. To bring in the `library.json` and `resume.json` of 0.7, see `catalog/tools/import-0.7.sh` |
| `data/meta/<id>.json` | Cached TMDB / MusicBrainz results (a `miss` flag records "nothing found") |
| `data/covers/<id>.jpg` | Covers downloaded from TMDB or the Cover Art Archive |
| `data/covers_custom/<fingerprint>.*` | Covers you uploaded |
| `state/<n>/current` (the `state` volume) | The disc being played in session `<n>`, read by the player (see below) |
| `state/<n>/command` | The last menu command the remote-control port cannot carry (`popup`, `menu-title`), read by the player |
| `state/settings.json` | The stream and DVD settings, written by the catalog whenever they change and read by the player before each disc |

**Identifiers.** A disc `id` is the first 12 characters of the SHA-1 of its relative path. Your edits and positions use a
separate **fingerprint** (volume label, creation date, size for ISOs), so they survive renames and moves.

**Player state file.** The catalog writes one line to a session's `state/<n>/current` and the player acts on it:
an ISO path (open as a DVD), `bluray:<iso>` (a Blu-ray image, with its menus), `cd-s16l:<bin>` or `cd-s16b:<bin>` (raw audio CD image, little or big endian), `file:<path>`
(an ordinary audio file referenced by a cue sheet), or an empty file (close the disc). A DVD's path may be followed by
lines of options: `menu-language=<code>`, `audio-language=<code>` and `sub-language=<code>` (`none`: no subtitles), the languages the user chose
for that disc. The player refuses any path outside `/media/` or containing `/../`.

**HTTP API** (used by the web UI and the apps; everything needs a login: a browser's cookie, or an app's token, see [`docs/API.md`](docs/API.md#accounts))

| Endpoint | Purpose |
|---|---|
| `POST /api/auth/token` | An app logs in, and gets the token it sends as `Authorization: Bearer` |
| `POST /api/quickconnect` | An app logs in without a password: it shows a code that a user types on the account page |
| `GET /api/discs` | The library |
| `GET /api/cover/<id>` | Cover image (custom, next to the disc, downloaded, or generated) |
| `PUT /api/disc/<id>/meta` | Save or clear your edits |
| `POST /api/disc/<id>/watched` | Toggle watched / listened |
| `GET /api/disc/<id>/matches`, `POST /api/disc/<id>/match` | What a search online finds for a name, and the one picked as the disc's details |
| `POST` and `DELETE /api/disc/<id>/cover` | Upload or remove a custom cover |
| `GET /api/sessions` | The player sessions (`1`, `2`...): the disc playing, who opened it and who is watching |
| `POST /api/play/<id>` | Open a disc (`{"resume": true}` to continue) in the session it picks, named in the answer; `POST /api/sessions/<n>/play/<id>` in that one |
| `POST /api/sessions/<n>/stop` | Stop and close the disc |
| `GET /api/sessions/<n>`, `GET /api/sessions/<n>/status` | The session and what is open, and state / time / volume / tracks (polled once per second) |
| `POST /api/sessions/<n>/command` | Control the player: `toggle`, `seek`, `volume`, `audio`, `subtitle`, `menu`, `nav`, `chapter_*`, `track*`, `start`, `resume_apply` |
| `POST /api/disc/<id>/resume/clear` | Forget where a disc was left |
| `GET /api/disc/<id>/posters`, `POST /api/disc/<id>/poster` | The posters TMDB has for a disc, and picking one |
| `GET /api/sessions/<n>/group`, `POST /api/sessions/<n>/chat`, `PUT /api/sessions/<n>/control` | Watching together: who watches and controls a session, its chat and reactions, and who may control it |
| `POST /api/sessions/<n>/hls`, `GET /api/sessions/<n>/hls/<file>` | The plain video (HLS) for TVs without WebRTC |
| `/dlna/...` | DLNA (see [DLNA](#dlna)): the device's description, ContentDirectory's Browse, a disc's cover and its live MPEG-TS; no login, home network only |
| `POST /api/rescan`, `GET /healthz` | Rescan the folders (also automatic every 30 s, in the background), health check |

**Other settings.** Stream quality and the DVD options are on the [settings screen](#settings-screen). Uploaded covers
are limited to 8 MB. Advanced overrides for development and tests: `TMDB_API_URL`, `TMDB_IMAGE_URL`,
`MUSICBRAINZ_URL`, `COVERART_URL`, `GITHUB_API_URL`, `VLC_RC_HOST`, `VLC_RC_PORT`.

**Quality per user or device.** Each user picks, in Profile, the most quality their discs play at: the server's
settings, or up to 1080p, 720p, 480p or 360p, for a slow network or a small screen. Each device (a browser, a TV,
a phone) can ask for its own in Devices, which wins over its user's; an administrator sets anyone's. When a disc
opens, the player's session takes the opener's: the picture no taller than those lines and the bit rate no higher
than 8000, 4000, 2000 or 1000 kbit/s. It only ever lowers Settings > Video quality.

**Quality that follows the network.** While a disc plays, the viewers' browsers and TVs report the packets they
lost. When a viewer loses 5% or more, the player lowers the session's bit rate to 70% (again every few seconds while
the losses go on, never below 500 kbit/s), and raises it 30% a step after 20 seconds without losses, up to the
settings' or the user's quality. Each change starts the encoder again: the picture hiccups for under a second. With
several viewers the worst network decides. The plain video (HLS, for old TVs) is not adapted.

**Scheduled tasks.** Settings > Scheduled tasks lists the work the server does on its own (scan the libraries,
refresh the metadata, make the chapter thumbnails, make the avatars' gallery, clean up images, back up and optimize the database, check for
updates, clean up the activity log), with each one's last run and next time; each can run now, and its times can be changed
([API](docs/API.md#scheduled-tasks)). The database's backups go to `DATA_DIR/backups` (the newest 7).

**Dashboard.** Settings > Dashboard shows the server at a glance, refreshed every 10 seconds: the version (and a
newer one, once the updates task found it), how long the server runs, the discs by kind, the plays of the last 7
days, who watches now, the tasks running or failed and the last scan, the room left on the data disk and on the
discs' disk (red below 10%), the database's size and the last backup, a library folder that cannot be read, the
recent warnings and errors of the catalog's log (since it started) and the last activity
([API](docs/API.md#dashboard)).

**Logs.** Settings > Logs shows the last 1000 lines of the catalog's log and of the player's, each since it
started, newest first: all of them or only the warnings and errors, with a search, a refresh every 5 seconds and a
download as text. The dashboard's recent problems lead there ([API](docs/API.md#logs)).

**Backups.** The backup task copies the database every night (the last 7 stay, in DATA_DIR/backups). Settings >
Backups lists them, to download, delete or restore, makes one now, and restores a database from a file (one
downloaded before, or from another machine). A restore first copies the database as it is now, then starts the
catalog again with the chosen one: what changed since that copy is lost, and whoever is watching stops. A file
that is not a StreamISO database, a damaged one or one from a newer StreamISO is refused; an older one is brought
up to date ([API](docs/API.md#backups)).

**Activity log.** Settings > Activity lists, newest first, who logged in (and the wrong passwords, with the name
tried), played a disc or a playlist, watched a DVD to its end, marked a disc watched or not, edited a disc's
details, cover, match or episodes, and what the administrators changed (the settings, the users, the invitations,
the API keys, the devices logged out, the tasks run), each with the time and the client's address. It filters by
user and by kind, and keeps 90 days unless set otherwise there (1 to 3650): the daily task **Clean up the
activity log** deletes the older lines ([API](docs/API.md#activity-log)).

**Statistics.** Settings > Statistics counts, over the last 7, 30 or 90 days, the discs and playlists played and
the DVDs watched to the end, how many people played something and how many discs: the plays by day (also as a
table) and by hour of the day, the most played discs and the plays by person. They come from the activity log, so
they reach as far back as it keeps ([API](docs/API.md#statistics)).

## Dependencies

**To run it**

| Dependency | Used for |
|---|---|
| Docker with Compose v2 | Runs both services |
| `debian:trixie-slim` with libVLC, FFmpeg and OpenJDK from Debian | The player's image, `ghcr.io/getstreamiso/streamiso-player`, built in [streamiso-player](https://github.com/getstreamiso/streamiso-player). Its program is built with .NET 10 (`mcr.microsoft.com/dotnet/sdk:10.0`), LibVLCSharp and SIPSorcery when the image is |
| Go 1.27 (build image `golang:1.27-alpine`, run on `alpine:3.25`) | The catalog service, built when the image is |
| FFmpeg 8.0 source (built in `alpine:3.25`, only MPEG decoding and JPEG encoding) | The chapters' thumbnails, in the catalog image |
| Node 22 (build image `node:22-alpine`), Preact, TypeScript, Vite | The web page, from [streamiso-web](https://github.com/getstreamiso/streamiso-web), built when the catalog image is |
| A modern browser with WebRTC | Viewing (desktop, phone, or a TV browser) |

**Optional online services** (the library works without them; you just get placeholder covers)

| Service | Used for | Key |
|---|---|---|
| [TMDB](https://www.themoviedb.org) | DVD covers, synopses, genres | Free API key (on the [settings screen](#settings-screen)) |
| [MusicBrainz](https://musicbrainz.org) and [Cover Art Archive](https://coverartarchive.org) | CD album data and covers | None (MusicBrainz asks for a contact, also on the settings screen) |
| [TheTVDB](https://thetvdb.com) | A series' synopsis and episodes (also in the DVD order), the characters of films and series for the avatars | API key (and a subscriber's PIN for a key that needs one) |
| [fanart.tv](https://fanart.tv) | Logos and backdrops, cartoon series' characters for the avatars | Free API key |
| [OMDb](https://www.omdbapi.com) | IMDb, Rotten Tomatoes and Metacritic ratings | Free API key (1,000 requests a day) |
| [AniList](https://anilist.co) | Anime characters for the avatars | None |

Running StreamISO needs only Docker: the catalog image is built with Go and Node, and holds neither.

## What is done and what is not

**Done**
- DVD ISO library, DVD playback with menus, audio CD (BIN/CUE) library and playback
- Unprotected Blu-ray images with their menus (see [Blu-ray](#blu-ray))
- TMDB and MusicBrainz lookups, manual "Search online as", custom covers, metadata editing
- Streaming-style player bar, menu pad, resume, start button, own loading screen
- Plain video (HLS) for TVs whose WebRTC cannot connect, and DLNA for the TVs' own players
- [Apps](#apps) for Android, Samsung (Tizen) and LG (webOS) TVs, and watching away from home through
  [Tailscale](#watching-from-another-network-tailscale)
- Docker Compose setup, project logo and icons

**Known gaps**
- One viewing session at a time
- Automated tests cover only parts of the server (CI runs them, with the web page's, on every change)
- Not yet verified against the real services in every case (see the note at the top)
- Protected Blu-ray images, CD images split into one file per track, and mixed-mode CDs are not
  supported

See the [Roadmap](#roadmap).

## Quick start

Requirements: Docker with Compose v2, and a folder of DVD ISO images and/or audio CD images.

1. In `docker-compose.yml`, change the lines marked `<-`:
   - `x-discs`: the folder that holds your disc images (DVD and Blu-ray `.iso`, audio CD `.cue` + `.bin`), in
     any subfolders, e.g. `/home/you/Media:/media:ro` or `D:/Media:/media:ro` on Windows. StreamISO sees it
     read-only, at `/media`; which folders inside it are libraries, and of which kind, you choose in the app.
   - `SERVER_IP`: the server's IP on your network (the address your browser or TV uses to reach it).
   - `TZ`: your time zone (e.g. `America/Sao_Paulo`), for the scheduled tasks' times of day (UTC if left).

   To keep these changes out of git, put them in a `docker-compose.override.yml` next to it instead (Compose reads
   it by itself), e.g.:

   ```yaml
   services:
     player:
       environment: { SERVER_IP: "192.168.0.10" }
       volumes: ["/home/you/Media:/media:ro"]
     catalog:
       environment: { TZ: "America/Sao_Paulo" }
       volumes: ["/home/you/Media:/media:ro"]
   ```
2. Start it:

   ```bash
   docker compose up -d --build
   ```
3. Open `http://SERVER_IP:8080`. The first time, a short setup asks for the interface's language and makes the
   administrator's account (name and password), lets you make the libraries (a name, a kind, and folders chosen
   in a folder browser), and asks for a TMDB key, a contact for MusicBrainz (when a library has audio CDs) and the
   DVD languages (all can wait). Add the other users (or
   send them an invitation's link, where they make their own password), and change the other settings, on the
   account page (the button with your initial, top right).
4. Pick a disc.

Test in a desktop browser first, then on the TV.

## Configuration (`docker-compose.yml`)

Only what Docker itself must know is there; the rest is on the [settings screen](#settings-screen).

| Where | Default | What it is |
|---|---|---|
| `x-discs` | `/path/to/your/discs` | The folder with your disc images, mounted read-only at `/media` in the catalog and the player. The libraries are folders inside it (see [Libraries](#libraries)) |
| `SERVER_IP` (player) | `192.168.0.10` | The server's IP on your network, for WebRTC. Several IPs are separated by commas, e.g. the LAN IP and the [Tailscale](#watching-from-another-network-tailscale) IP |
| `ports` | `8080`, `8081`, `7360/udp`, `52000-52100/udp` | The library, the player's stream page, the apps' search on the network, and WebRTC. To use another port than 8080 or 8081 on the host, change the number before the colon and tell the catalog: `PUBLIC_PORT` (the library's) or `PLAYER_PORT` (the player's) under its `environment:` |

The catalog and the player talk with passwords the player makes the first time it starts, and keeps in the
`player-info` volume: there is nothing to set. Apply changes with `docker compose up -d`.

## Settings screen

The rest is set in the browser, by an administrator: the account page (the button with your initial, top right),
**Settings**. Each option there says what it does.

**Data sources**

| Setting | Default | What it does |
|---|---|---|
| TMDB API key | empty | Enables automatic covers, synopses and genres for DVDs and Blu-rays |
| Language of titles and synopses | `en-US` | Language of TMDB results (e.g. `pt-BR`, `es-ES`). A title is found by its name in any language; its synopsis comes in this language, or in English when TMDB has no translation. After a change, the synopses and genres already found are fetched again in the new language (the match and the cover stay) |
| Contact for MusicBrainz | empty | E-mail or project URL sent in the User-Agent, as MusicBrainz asks |
| TVDB API key and PIN | empty | A series' synopsis and episodes, and the characters of films and series, for the avatars. The PIN is a TVDB subscriber's, for a key that needs one |
| Order of TVDB's episodes | As aired on TV | Or as on the DVDs, which box sets often follow when it differs (Firefly, for one) |
| fanart.tv API key | empty | The character art of cartoon series, for the avatars, and sharper logos (and the backdrops TMDB lacks) on the disc page |
| OMDb API key | empty | The IMDb, Rotten Tomatoes and Metacritic ratings on the disc page ([a free key](https://www.omdbapi.com/apikey.aspx) allows 1,000 requests a day) |

**Order of the sources.** As in Jellyfin's libraries, each kind of data has its list of sources, in the order they
are asked: the first checked source that has a value gives it, the next ones fill in what it lacks, and an unchecked
one is not asked. TMDB always finds the films and series (the other sources are asked by the ids it gives), so it
stays in the first list.

| Kind of data | Sources, in the default order |
|---|---|
| A series' synopsis and runtime | TMDB, TVDB (a synopsis in the TMDB language beats one in English, whatever the order) |
| A season's episodes | TMDB, TVDB |
| Logos | fanart.tv, TMDB |
| Backdrops | TMDB, fanart.tv |
| Avatars | AniList (anime only), TVDB, fanart.tv |

After a key, the TVDB order or the order of the sources changes, the details already found are fetched again in the
background.

**Accounts.** Each account logs in with a username, a code of 3 to 32 letters and digits with no spaces, accents
or symbols, and shows a name of any kind. It sees every library (the ones made later too) or the ones chosen for it.
A **Kids** account sees, of those, only the films and series rated for 12 years or younger (TMDB's age rating; one
with no rating is hidden) and the CDs.

**Avatars.** On the account page, each user picks an avatar, shown instead of their initial. The gallery is made by a
scheduled task from the films and series of the library (at most 8 each), from their main characters: TVDB's, and
for cartoons also fanart.tv's for a series (with their keys) and AniList's for an anime (no key needed). In a film or
series with actors, a character with no picture there is shown by its actor's photo (TMDB); a cartoon never gives its
voice actors.

**Server names**

| Setting | Default | What it does |
|---|---|---|
| This server's name | `StreamISO` | What the apps list this server as when they find it on the network |
| Address to share | empty | The address others open StreamISO at (e.g. `https://streamiso.example.com`, or the server's Tailscale address), used in the links of invitations and of watching together. It only changes the links: the server must already be reached at it. Empty: the address of whoever makes the link |
| The player's address | empty | Only behind a reverse proxy: the address the stream page is opened at (e.g. `https://player.example.com`). Empty: this server's address, port 8081 |
| Server names | empty | Public names the library is opened by (e.g. `streamiso.example.com` behind a reverse proxy). IP addresses, `localhost`, names without dots and home or Tailscale names (`.local`, `.lan`, `.home.arpa`, `.ts.net`) always work; any other name is refused, against DNS rebinding. See [`docs/API.md`](docs/API.md#who-may-call-the-api) |

**Jellyfin accounts**

If you also run [Jellyfin](https://jellyfin.org), its users can log in to StreamISO with their Jellyfin name and
password, so nobody keeps a second password:

| Setting | Default | What it does |
|---|---|---|
| Jellyfin server | empty | The Jellyfin server's address as the catalog reaches it, such as `http://192.168.0.10:8096` (**Test** checks it) |
| Jellyfin users may log in | off | A username that is not a StreamISO account's is checked with Jellyfin. The first time a user logs in, an account is made for them here, with their Jellyfin name and a username made from it, which sees every library; an administrator can change that like any account's. Their password is never stored here: each login asks Jellyfin, and it is changed in Jellyfin |
| Jellyfin administrators are StreamISO administrators | off | Each login takes the user's administrator rights from Jellyfin (the last administrator here keeps them) |

A StreamISO account always logs in with its own password, even when a Jellyfin user has the same name.

### Stream quality

libVLC decodes the disc into memory and the player encodes each picture live as H.264 for WebRTC, at the disc's own
size with square pixels: a 16:9 NTSC DVD goes out as 854x480, a 4:3 one as 640x480. These settings set the rest:

| Setting | Default | What it does |
|---|---|---|
| Largest picture | `1024x576` | The largest picture sent for DVDs and CDs. A picture is never scaled up, so at `1024x576` or more a DVD (720x480 NTSC, 720x576 PAL) keeps all its detail |
| Frames per second | `30` | `30` suits NTSC discs, `25` suits PAL discs |
| Bit rate | `4000` | Video bit rate in kbit/s. Raise it if fast scenes show blocks or blur |
| Largest picture for Blu-rays | by CPU | The catalog sets it when a Blu-ray opens, and goes back to the other size for any other disc, through the player's admin calls. The first start picks `1920x1080` with 8 CPU threads or more, `1280x720` with 4, else the size of the other discs. `1280x720` costs far less CPU |
| Bit rate above 720 lines | `8000` | Video bit rate in kbit/s whenever the picture is taller than 720 lines (a Blu-ray at 1920x1080) |
| Video encoding | Automatic | **Automatic**: the server's graphics chip when it works, else the CPU. **Graphics chip**: the same, and the screen shows in red when the chip is not used. **CPU**: always the CPU. The screen shows what was used last; see [Graphics chip](#graphics-chip) |
| Encoder threads | 4, or fewer CPU threads | Threads of the video encoder on the CPU (x264), split between the discs playing |
| Sessions | 2 | How many sessions the player offers, each playing one disc with its own player and encoder (1 to 8). More takes effect at once; fewer leaves the sessions playing past the new number until they are stopped |
| Play the next disc by itself | on | When a DVD is played to its end, it is marked watched and the next disc of its season (or of the film) opens in the same session, at its first episode |
| Frames between keyframes | `0` | `0` is one a second. Twice that saves bit rate for the same picture, but a viewer who connects (or a stream that reconnects) waits longer for the picture |
| H.264 profile | constrained baseline | Constrained baseline is what every WebRTC client takes. Main or high compress better (about 10% at the same bit rate), but some TVs and browsers then show no picture |

The catalog hands these to the player in `state/settings.json`; the player takes them when it opens the next disc.

**Codec and CPU.** The stream is H.264, which TVs, phones and browsers decode in hardware. Nothing is encoded while
nobody watches. With a DVD playing, the player used about one core of an 8-thread laptop (decoding, deinterlacing and
encoding); with a disc open and nobody watching, under a tenth of one.

### Graphics chip

An Intel graphics chip (the one inside most Intel processors) can encode the video in the CPU's place, which matters
most for Blu-rays on a small server. On a Pentium J5040 with a Blu-ray sent at 576 lines, the pictures that came late
fell from about 50 to 4 in 15 seconds. Decoding the disc stays on the CPU.

**With this repository's `docker-compose.yml` there is nothing to do.** The driver is in the player's image, the
compose file hands it the chip, and the player tests it when it starts. A server without a chip starts all the same
and encodes on the CPU.

What it needs:

- An Intel processor with graphics of the 8th generation (Broadwell, 2014) or later. It was tested on one chip only, a
  UHD Graphics 605 (Gemini Lake). Chips of AMD and NVIDIA are not supported: the CPU encodes.
- Docker on Linux. Docker Desktop on Windows and macOS does not give containers the chip.
- The chip's device on the server: `ls /dev/dri` must list a `renderD128` (or another `renderD…`). If it does not, the
  graphics may be off in the BIOS, or the server is a virtual machine that was not given the chip.

**A compose file from before this** needs these lines in the `player` service, then `docker compose up -d`:

```yaml
    volumes:
      # ...the ones already there, and:
      - "/dev/dri:/dev/dri"
    device_cgroup_rules:
      - "c 226:* rw"
```

Both parts are needed: the first shows the chip to the player, the second lets the player open it. (`devices: ["/dev/dri"]`
does the same as the two, but then the player does not start on a server without a chip.)

The player opens the chip as a member of the group that owns the device. Where only root may open it (`ls -l /dev/dri`
shows `crw-------`), the CPU encodes.

**To check it,** open a disc, then Settings > Video quality: under **Video encoding** it says what was used last. If the
chip does not work, the reason is in Settings > Logs, on the player's line that starts with `graphics chip:`

| Line in the log | What it means |
|---|---|
| `/dev/dri/renderD128 encodes the video` | It works |
| `no /dev/dri in the container` | The compose file does not hand over the chip, or the server has none |
| `cannot encode, the CPU does: …` | The player sees the chip and cannot use it: `device_cgroup_rules` is missing, or the chip is too old or not Intel's |
| `failed while encoding` | It stopped during a disc, which went on with the CPU. The next disc tries the chip again |

**Plain video (HLS) for old TVs.** Some TVs cannot use WebRTC at all: LG's webOS 3 TVs (2016–2017, and monitor TVs
such as the 24TL520S) only have DTLS 1.0, and the player requires DTLS 1.2. For them the server also offers the same
picture and sound as an ordinary HLS stream, which the TV app asks for on its own. It carries the very H.264 of the
WebRTC stream (only the sound is encoded again, as AAC), runs only while such a TV plays a disc, and is ready in about
5 seconds. The picture arrives a few seconds late, so DVD menus answer slowly. Nothing needs to be set up; the catalog
starts and stops it. See "Plain video" in [docs/API.md](docs/API.md).

### DVD language

Like the settings of a DVD player, these take two-letter codes such as `pt`, `es` or `fr`. Empty leaves the choice to
the disc. They are in the DVD part of the settings screen (and a step of the first setup), with the deinterlacing:

| Setting | What it does |
|---|---|
| Menus | Language of the disc's menus. Many discs have a single set of menus and pick their text from this setting, so without it they open in English even when they have your language |
| Audio | Audio track the disc starts with |
| Subtitles | Turns subtitles on in that language |
| Deinterlacing | How libVLC removes the combing of interlaced DVDs: Yadif (the default), Yadif double rate (smoother, twice the frames, more CPU), blend, bob, others, or off. Discs flagged as progressive are left alone |

A disc's own **Languages** menu still works, and the audio and subtitle buttons of the player bar can change them during
playback.

## Library

### Covers

Looked up in this order:

1. A cover uploaded in the edit dialog (stored in `data/covers_custom`)
2. An image next to the ISO with the same name (`Matrix.iso` + `Matrix.jpg`; `.png` and `.webp` work too)
3. `cover`, `folder`, `poster` or `front` (`.jpg` / `.png` / `.webp`) in the ISO's folder, **only if the folder contains a single ISO**
4. TMDB, if a TMDB key is set (on the [settings screen](#settings-screen)). The file name is used for the search; `Title (1999).iso` improves matches. A disc of a TV season (a **Season** set in the editor, or `S02` / `Season 2` / `T2` in the file name) gets that season's poster instead of the series poster
5. A generated cover with the title

Covers fill their space, cropped at the edges if they are not 2:3. To show a cover whole instead, untick **Fill the space** under it in the editor: a cover that is not 2:3 (a CD-sized or landscape image, say) is then centered on a blurred, desaturated copy of itself.

To use another poster than the one picked automatically, open the editor (✎) and click **Choose online poster**. It shows the posters TMDB has for the matched title (a season's own posters first) and, below, the other titles the search finds; type another name in its search box to look further. Picking a poster from another title also takes that title's synopsis, genres and year. For a season or a film on several discs, the poster can go to all of its discs at once. A cover you uploaded, or an image next to the ISO, is still shown first.

If a disc gets no cover or the wrong one, open the editor (**Edit metadata** in its ⋮ menu), type the name of the series, film or album in **Search online as** and click **Search** (or leave it empty to search for the disc's own name). It needs a TMDB API key for DVDs and a contact for MusicBrainz for CDs (Settings › Data sources); without them it is off, and the editor says what to set. The results are listed with their posters and synopses; nothing changes until you pick one and confirm. Then its title, year, genres, synopsis and (unless you untick it) cover replace the current ones, your edits of those fields included; the sort title, season and disc number stay, and the background lookups leave a match picked this way alone. Add the year in parentheses to pick between titles with the same name, e.g. `Will & Grace (2017)` for the revival instead of the 1998 series (for a series, the year it first aired). A season works there too: `Will & Grace (2017) S01` gets the poster of the revival's first season. Long file names such as `Show Name Special Episode Title` are also retried automatically with shorter names (down to the series name), and a result must contain every word of a shortened name to be accepted.

Audio CD covers are shown square. The Cover Art Archive often has art only for a specific release of an album, so when the album itself has none, the releases inside it are tried too.

For audio CDs the lookup uses MusicBrainz: it tries the title with the artist from the cue sheet, then the title alone, then shorter forms (at least three words), and a shortened title must be contained in the album name.

### Libraries

A library is a name, a kind and folders, as in Jellyfin. **DVDs and Blu-rays** libraries are scanned for `.iso`
images (a DVD and a Blu-ray are told apart by their content), **Audio CDs** libraries for `.cue` sheets with
their `.bin`. Subfolders are scanned too. Make them at the setup, or later in Account > Settings > Libraries: the
folder browser lists what is inside `/media` (the `x-discs` folder of `docker-compose.yml`), and the new folders
are scanned as soon as you save. A folder outside it cannot be chosen: to use another disk, point `x-discs` at a
folder that holds both, or at the disk itself, and run `docker compose up -d`.

### New files

A disc copied, moved or deleted in a library's folder shows up (or goes) by itself: once the folders stay still
for 5 seconds after the change, the scan task runs (Account > Settings > Scheduled tasks shows it). A file is
seen once its copy ends; hidden files (a copy or rsync in progress, `.name.partial`) are not. Besides this, the
folders are scanned every 30 seconds while someone uses StreamISO, and by the scan task's schedule.

This uses Linux's inotify, which sees only the changes made through the machine that runs Docker: a disc copied
straight into the folder of a Linux server or NAS is seen; one copied from another computer into a network share
(SMB, NFS) mounted there is not, nor, with Docker Desktop on Windows or macOS, one copied into the folder from
Windows or macOS. Those wait for the next scan (30 seconds once someone opens the library). A library with very
many folders may need a higher `fs.inotify.max_user_watches` on the host: the log says so. A folder away when the
server starts (a share mounted later, a disk turned off) is watched once a scan finds it back.

### Titles

The title comes from the file name. If the name is generic (`VIDEO_TS.iso`, `dvd.iso`, `disc1.iso`), StreamISO uses
the folder name (when the folder holds a single ISO) and finally the volume label stored inside the ISO.

A "one folder per DVD" layout works well:

```
Movies/                 (a folder of a DVDs and Blu-rays library)
├── The Matrix (1999)/
│   ├── VIDEO_TS.iso
│   └── cover.jpg
└── Concert Night.iso
```

### Editing details

Hover a disc (or focus it) to see its **⋮** button: its menu marks it watched (listened, for audio CDs), adds it to your
favorites and opens the editor (**Edit metadata**). Keyboard: **M** (or the menu key) opens the menu, **E** edits,
**W** toggles watched, **F** toggles favorite.

Editable fields: title, sort title, year, genres, synopsis, season, disc number, watched, cover (and whether it fills its space).
Your edits override TMDB; an empty field falls back to the automatic value. **Clear edits** resets a disc.

**Sort as** puts a disc somewhere else in the A–Z order without changing the title shown: `Little Star, The` or
`Turma da Mônica 03` sorts by that, while the card still shows its title. Left empty, the disc sorts by its title.

For a TV series spread over several discs, give each disc the series name as its **Title** and fill in **Season** and
**Disc** (or name the files `Show S02 D1.iso`, which needs no editing), then sort by "Series & season". A season or disc
written in the title, the file name or the volume label (`S02 D1`, `Season 2 Disc 3`, `T1 Disco 4`, `Disc 2`) fills in
**Season** and **Disc** by itself, and the title shows the name alone (`Show`); the player shows `Show – Season 2, Disc 1`.
What you type in the editor still wins. Discs matched to
the same TV series on TMDB form one season even if their titles differ, and a revival with the same name as the
original (`Will & Grace`, 2017: set **Year** 2017) stays apart from it.

A film on several discs works the same way without a season: name the files `Titanic Disc 1.iso` and
`Titanic Disc 2.iso` (also `DVD 2`, `D2`, `CD 2` or `Disco 2 de 2`), or give each disc the same **Title** and fill in
**Disc**. The discs form one card, and TMDB is searched for the film's name without the disc number.

Edits are stored in `data/streamiso.db` and `data/covers_custom/`. **Back up the `data/` folder**, with the catalog
stopped (`docker compose stop catalog`), so the copy of the database is not taken in the middle of a write. Edits are tied to a
fingerprint of the ISO (volume label, creation date, size), not its path, so renaming or moving a file keeps them.
A re-ripped image of the same disc counts as a different disc.

Tip: edit from a desktop or phone. Typing with a TV remote is painful; on the TV, just browse.

## Controls

- **Library**: arrow keys move focus, OK / Enter opens the disc.
- **Player**: arrows navigate the DVD menu and Enter selects (they go straight to the player). Clicking or tapping a menu button does not work: use the arrows, the remote or the menu pad. A DVD plays with the control bar collapsed, so it never covers the disc's own menu: the small handle at the bottom of the screen opens it (playback shortcuts such as Space or ±10 s open it too), and collapses it again. While playing, the bar also collapses by itself after a few seconds without activity.
- **Loading screen**: while the disc opens and the stream connects, StreamISO shows its own spinner. If the stream has not started after 25 seconds the cover is lifted, so connection errors stay visible.
- **Control bar**: play/pause, previous/next chapter, back/forward 10 s, volume, menu pad, Return, **Disc menu**, audio track, subtitles, fullscreen (left out where the page cannot go fullscreen: the Android app, iPhones). The icon buttons say what they do on hover, on keyboard focus, or while a finger holds them (letting go after a hold does not press them). Click or drag the seek bar to jump. The seek bar is disabled whenever the player reports no duration (typically in DVD menus).
- **Menu pad**: a floating pad with arrows, OK and Menu that moves in the disc's menu, as a remote does. It shows by itself for DVDs and Blu-ray discs (a Blu-ray's menus are Java programs that ignore the mouse and touch). The pad button in the bar turns it on or off (remembered in the browser), and its top edge drags it out of the way of the disc's buttons (double-click there: back to its corner). On a phone, where the bar has no room for Return and Disc menu, the pad's Menu key is the way to the disc's menu.
- **Disc menus** (DVD): StreamISO reads the disc's IFO files to learn which menus it has: the main menu, and the menus of the part playing (its own menu, chapters, audio, subtitles, angles), which many discs leave out. With more than the main menu, the **Disc menu** button lists them. The main menu is the disc's Title menu, else the menu of the part playing. During a film only that part's menus are listed, and only when it has a menu of its own: VLC calls that one first, and without it would jump inside the film instead. For a Blu-ray the list has its main menu and its pop-up menu, which both open during the film too; its program draws every other menu itself.
- **Remote / keyboard media keys**: play/pause, rewind, fast-forward, next/previous and stop work while the video has focus. Stop and the remote's Back key return to the library.
- **Back arrow** (top left) stops the disc and returns to the library; the browser's Back button does the same.
- With the page itself focused (not the video): Space or K play/pause, arrows seek and change volume, M mute, F fullscreen.

## Skipping the opening and the credits

The scheduled task **Find openings and credits** (after each scan, and from **Run now**) looks for them in every DVD and Blu-ray:

- **Series**: the episodes of a season share their opening and often their closing music. The task takes the sound
  of the first 10 minutes and the last 5 of each episode (ffmpeg, mono at 8 kHz), turns it into a fingerprint (a
  32-bit word every eighth of a second, as Chromaprint and Jellyfin's Intro Skipper plugin do), and compares each
  episode with up to 8 others of the same series, on its discs and its other seasons' discs, for the longest stretch
  of the same sound: 15 seconds to 3 minutes for an opening. Episodes are of one series when TMDB says so, or, without
  TMDB, when they are on the same disc. A Blu-ray's sound comes from the player, which must be running, and takes
  longer: it reads a good part of each episode, a few GB, from the disc's image.
- **Credits**: the closing music found the same way; else the last chapter, when it is short (20 seconds to 3
  minutes, and no more than a sixth of the episode). For a film (40 minutes or more), the last chapter of 30 seconds
  to 10 minutes.

An opening that ends near a chapter mark ends at the mark, and skipping it jumps to that chapter, which VLC finds
more reliably than a time. While the opening or the credits play, the web player shows **Skip opening** or **Skip
credits** above the bar, and the TVs show it with OK to press. At the credits of an episode with another after it
on the disc, the button says **Next episode** and starts it. Only who controls the session sees the button. A disc
added later is searched by the next run.

## Playlists

Each user keeps their own playlists, which nobody else sees: whole discs, a DVD's episodes or extras (from one of
their chapters, if you like), a CD's tracks, from any disc, played one after the other. Add to one from the disc
page (**Add to playlist** on the disc, or the **+** of a title, episode, chapter or track), and find them in the
library's **Playlists** tab, where they play from any item, and are renamed, reordered and emptied. Within a disc the
player jumps to the next item; another disc opens in its place and starts by itself. The player shows the playlist
and its item, with buttons for the previous and next ones. A disc that leaves the library stays in the playlist,
greyed out, and is skipped. The TV apps list and play them too.

## Rows by genre

A library's tab with a dozen DVDs or more shows, after Continue and Next up, a row for each of its four most common
genres that have five discs or more (a season or a collection counts once): the discs not yet watched first, then the
best rated. On the web page a row runs off the side of the page, with **See all** for the genre's page, and the sort
menu turns the rows off (**Rows by genre**); on the TVs a row is one line of cards.

## Because you watched

After the rows of Continue and Next up, the library's first tab shows up to two rows **Because you watched X**, each
from one of the last DVDs played (started, finished or marked watched): the discs not yet played that share the most
with it, a person in common (cast, director, creator) counting as much as two genres, and at least two genres or one
person in common. A season shows once (its first disc), and a row needs four discs. It all comes from the library's
own TMDB details: nothing is sent anywhere.

## Browsing by letter

Sorted by title, a library with a dozen cards or more has an A to Z bar (above the cards on the web page, right of
them on the TVs): a letter goes to the first DVD or CD under it, its accents left out ("Édith" under E, "1917" under
#); a letter with no card is dimmed.

## Collections

The collections show above everything else in a library, as wide cards over a picture of one of their films, with the
covers of the first ones ("Harry Potter · 2001–2011 · 8 films"). A card opens the collection's page, its films in the
order they came out; **See all** opens the page of every collection. The films also keep their own cards in the
library. With a TMDB key, a film's collection comes from TMDB once two of its films are in the library (one film on
two discs is not a collection). The pencil on a collection's page renames it, and takes films out or puts others in, all at once, DVDs, Blu-rays and CDs alike (a film with its soundtrack) (**As TMDB says** undoes
that). A disc's editor does the same for one disc: its **Collection** field puts a disc in a collection of your own (the discs
with the same name are together), or in none with **In no collection**. A disc's page lists the other films of its
collection. The TV apps show them too.

## Starting and resuming

Discs open paused. Audio CDs start by themselves as soon as the browser's audio is connected (or after 8 seconds at most). DVDs show a big **play button**: clicking it starts the disc, allows sound in the browser and hands the keyboard focus to the video, so the arrow keys and Enter of a remote go to the DVD menu.

StreamISO remembers where you stopped, for DVDs and for audio CDs (for CDs, the track and the time in it). Discs with a saved position show a thin progress bar and a line like *Continue at 1:23:10*; clicking the disc continues from there (5 seconds earlier). The **↺** button on a disc starts it over. Positions are saved while the player page is open, in `data/streamiso.db`, and cleared when a disc reaches its end. DVDs shorter than 5 minutes and the first 30 seconds (10 for CDs) are not saved.

## Audio CDs (BIN/CUE)

Put the `.cue` sheet and its `.bin` image anywhere in a folder of an Audio CDs library, for example:

```
Music/Some Album/
├── Some Album.cue
├── Some Album.bin
└── cover.jpg
```

- They show up in the library with a **CD** tag, the artist and the track count. Use the **All types** filter to show only DVDs or only CDs.
- The title, artist, year and genre come from the cue sheet (`TITLE`, `PERFORMER`, `REM DATE`, `REM GENRE`) and can be edited like any other disc. Covers follow the same rules as DVDs (an image next to the `.cue`, a cover in the folder, or one you upload). Missing covers, years and genres are looked up automatically (see below).
- **Automatic lookup**: for each CD, StreamISO searches MusicBrainz by album title and artist (an exact title match is required, so a wrong album is rarer than a missing one) and takes the year, up to three genres and the front cover from the Cover Art Archive. This runs in the background after a scan, once per album, at most one request per second, and never replaces a cover you provided or a genre written in the cue sheet. Delete the album's file in `data/meta` to look it up again.
- The player shows the cover, the track list (click a track to jump to it) and the usual control bar. **Previous** restarts the current track, and goes to the previous one if pressed within the first 3 seconds, like a CD player.
- The whole image is one continuous stream, so playback between tracks is gapless.
- **Lyrics**: the CD player's **Lyrics** button shows the words of the track playing, from LRCLIB (free, no key), found by the artist, title, album and length; when someone timed them, the line being sung lights up and stays in the middle. Each track's lyrics are kept, so they show also offline.
- **Mixes and radio**: the pages of an artist, of a genre and of a decade (a CD's year opens it) have **Mix**, their tracks shuffled, and **Radio**, their tracks with, between them, those of the CDs alike: the genres MusicBrainz gave the albums (and the artist), the closer in years the likelier. A CD's page starts its artist's radio. They play as a playlist, with the previous and next buttons.
- **Artist and album pages**: on a CD's page the artist's name opens their page: who they are (from MusicBrainz: a group or a solo artist, where from, their active years or life, their genres), the start of their Wikipedia article with its picture (in the details' language, else English), and their albums in the library. A CD's page adds the album's own article when Wikipedia has one, and the artist's other albums below. Both are kept for 30 days, so they show also offline.

Supported: one image file with all tracks, every track `AUDIO` (raw 16-bit 44.1 kHz stereo, `BINARY` or `MOTOROLA`). A cue sheet that points to a single WAV, FLAC, MP3 or AIFF file also works.
Not supported yet: images split into one file per track, and mixed-mode CDs with data tracks. Skipped sheets are listed in the catalog log (`docker logs streamiso-catalog`).

The first time, the browser may block sound until you click once: StreamISO then brings the stream's play button forward, so click it.

## Blu-ray

Unprotected Blu-ray images (`.iso`, decrypted when they were made) play with their menus. Put them in a DVDs and
Blu-rays library, with the DVDs or in folders of their own: an image is recognized as a Blu-ray by its content (UDF 2.x), and its card says **Blu-ray**.

Most Blu-ray menus are Java programs on the disc (BD-J). The player image (streamiso-player's `Dockerfile`) adds what libVLC needs
to run them: libbluray's BD-J module and a Java 11 runtime (Eclipse Temurin). Java 11 on purpose: with Debian's Java 21
or 25 the disc's program starts but stops before the menu.

What to expect:

- **Like a Blu-ray player, the disc opens with its logos and trailers,** and its menu shows after them, often a
  minute or more. Many discs do not let these be skipped. Before the first logo the disc's program takes about
  20 seconds to start on a still picture, so the player keeps its loading screen up ("Opening the Blu-ray…") until then.
- **Arrows and OK work in the menu,** from the keyboard or the remote, as in a DVD menu.
- **During the film, the bar's Disc menu button opens the disc's pop-up menu,** like the Pop-up key of a Blu-ray remote.
  Discs refuse their main menu while the film plays, but the pop-up menu usually offers the way back to it (on the
  disc tested: Main menu, Languages, Scene selections, Special features). Arrows and OK move in it; it closes by itself
  after a few seconds without a key. The remote-control port has no command for it, so the catalog passes it in
  `state/command`. libVLC has no call for the disc's main (top) menu, so the main-menu entry opens the pop-up menu
  too. The bar has no Return button for Blu-ray.
- **The disc's page works as a DVD's:** the film's chapters with their pictures, a series disc's episodes, and the extras. The
  player reads the disc's titles (libbluray) and makes the pictures; the catalog asks it for them, so they come while
  the player runs. A title in far fewer languages than the others is taken as an extra, even the longest one.
- **With or without menus.** Opened as it is, the disc starts with its menus. Opened at the film, an episode, a chapter
  or an extra from its page, or where it was left, it plays that title straight, without the disc's menus.
- **Resume** works for what was opened that way. With its menus, the disc's own program picks what plays and libVLC
  does not say which title it is, so no position is kept.
- **Each viewer's audio and subtitle languages,** chosen on the disc's page or by switching the track while watching, as a
  DVD's. The settings' DVD languages apply to a Blu-ray too when none was chosen. With its menus, what is
  switched is kept only when the length of what plays tells which title it is.
- **Skip opening and Skip credits** show without the menus (see
  [Skipping the opening and the credits](#skipping-the-opening-and-the-credits)); with them, the player does not know the title.
- **Not yet:** going on by itself: at the end of a title the disc stops, unless a playlist goes on.
- **Seeking, chapters, audio and subtitle tracks** work during the film. With menus, VLC names every track after the
  disc's first clip (often English only), so the player reads the languages of the disc's main title with
  `bd_list_titles` when it opens the disc, and the catalog names the tracks with them (the `player-info` volume).
- **BD-Live (internet extras) is off,** and the menu's BD-Live item does nothing.
- **Protected images do not play.** VLC would need the disc's AACS keys.
- **Menus vary by disc.** BD-J support in VLC 3 is incomplete, so a disc may still open without its menu or stop on a
  black screen. Checked with a Sony Pictures 3D disc (menus by Ensequence): menu, submenus, 2D/3D choice and film.

## Running on Windows

StreamISO was tested by its author on **Windows 11 with Docker Desktop (WSL 2 backend)**, using a PC browser and a phone
browser on the same Wi-Fi (WSL 3.0.3, Docker 29.9.2). The catalog is plain HTTP, but the video is WebRTC over UDP, so
`SERVER_IP` must be an address the *viewing device* can reach.

**Same PC only**

1. In `docker-compose.yml` set `SERVER_IP: "127.0.0.1"` (and your discs' folder with forward slashes, e.g. `D:/Media:/media:ro`).
2. `docker compose up -d --build`, then open `http://localhost:8080`.

**Other devices (phone, TV) on your network**

On current Windows/WSL/Docker Desktop versions, published ports may be forwarded to `localhost` only, so the PC's LAN IP
refuses connections (a sign of it: `netstat -ano | findstr LISTENING` shows nothing on port 8080, yet `localhost:8080` works).
What worked:

1. In `%UserProfile%\.wslconfig` (create it if missing) set:

   ```ini
   [wsl2]
   networkingMode=mirrored
   ```

2. In PowerShell **as administrator**, allow inbound traffic to WSL in the Hyper-V firewall (`{40E0AC32-...}` is the fixed
   ID of WSL, see [Microsoft's documentation](https://learn.microsoft.com/windows/security/operating-system-security/network-security/windows-firewall/hyper-v-firewall)),
   and open the StreamISO ports in the Windows firewall (the network must be marked **Private**):

   ```powershell
   Set-NetFirewallHyperVVMSetting -Name '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -DefaultInboundAction Allow
   New-NetFirewallRule -DisplayName "StreamISO TCP" -Direction Inbound -Protocol TCP -LocalPort 8080,8081 -Action Allow -Profile Private
   New-NetFirewallRule -DisplayName "StreamISO UDP" -Direction Inbound -Protocol UDP -LocalPort 52000-52100 -Action Allow -Profile Private
   ```

3. Run `wsl --shutdown`, quit Docker Desktop from the tray icon and start it again.
4. In `docker-compose.yml` set `SERVER_IP` to the PC's IPv4 address on your network (`ipconfig`, the adapter with a default gateway),
   then `docker compose up -d --force-recreate`.
5. Open `http://<that-ip>:8080` on the phone. A guest Wi-Fi with client isolation will not work.

Give the PC a fixed IP in your router, otherwise `SERVER_IP` goes stale when the address changes.

**Docker inside WSL (without Docker Desktop)**: the same mirrored-networking steps apply; media folders then live under
`/mnt/d/...`. In the default NAT mode this setup only works from the same PC, using the WSL IP (`hostname -I`) as `SERVER_IP`.

## Apps

Any browser works, but these apps add what a browser tab cannot (the remote's keys, full screen, a screen that stays on):

| App | Repository |
|---|---|
| Android phones | [streamiso-android](https://github.com/getstreamiso/streamiso-android) |
| Samsung TVs (Tizen) | [streamiso-tizen](https://github.com/getstreamiso/streamiso-tizen) |
| LG TVs (webOS) | [streamiso-webos](https://github.com/getstreamiso/streamiso-webos) |

Each app logs in with a StreamISO account and keeps its login, so nobody types a key. On a TV, **Quick Connect**
saves typing the password with the remote: the TV shows a 6-digit code, and someone already logged in types it on
the account page, on a phone or a computer; the TV is then logged in to that account. The account page lists the
logged-in devices (browsers and apps), and logs any of them out; an administrator sees everyone's. Each app asks for the server the first time it
starts (it searches the network, or takes an address), and keeps one address per server, changed in the app's
servers screen (**Edit**). A device that uses [Tailscale](#watching-from-another-network-tailscale) keeps the
server's Tailscale address.

For scripts and integrations (Home Assistant, a backup), an administrator makes an **API key** on the account page;
see [`docs/API.md`](docs/API.md#accounts).

## Watching from another network (Tailscale)

To watch away from home, put StreamISO behind [Tailscale](https://tailscale.com) (a private VPN between your own
devices) instead of opening ports on the router: it has a login now, but the player's port still trusts
whoever has a stream's address.

1. Install Tailscale on the server and on the device you will watch on, and sign both into the same account. On a
   Windows server use the Tailscale app for Windows: with the [mirrored networking](#running-on-windows) set up above,
   the ports Docker publishes are reachable on the Tailscale address too.
2. Find the server's Tailscale IP: `tailscale ip -4` (it starts with `100.` and does not change).
3. In `docker-compose.yml`, add it to `SERVER_IP` after the LAN IP, separated by a **comma**, so devices at home keep working:

   ```yaml
   SERVER_IP: "192.168.0.10,100.101.102.103"
   ```

   The player offers the video on every address listed and each viewer uses the one it can reach. Then
   `docker compose up -d --force-recreate`.
4. On Windows, allow the StreamISO ports on the Tailscale adapter too (PowerShell as administrator), since the rules
   above only cover the **Private** profile:

   ```powershell
   New-NetFirewallRule -DisplayName "StreamISO TCP (Tailscale)" -Direction Inbound -Protocol TCP -LocalPort 8080,8081 -InterfaceAlias Tailscale -Action Allow
   New-NetFirewallRule -DisplayName "StreamISO UDP (Tailscale)" -Direction Inbound -Protocol UDP -LocalPort 52000-52100 -InterfaceAlias Tailscale -Action Allow
   ```

5. On the remote device, open `http://<tailscale-ip>:8080`. The player link follows the address you opened.
6. In the [apps](#apps), on a device that leaves home, type the Tailscale address (`100.101.102.103:8080`) as the
   server's address (**Edit**). With Tailscale on, it answers at home and away, so the app needs no other. A TV that
   stays at home keeps the home address.

The phone or TV needs the Tailscale app turned on. At home, Tailscale usually finds the direct path on the home
network; `tailscale status` shows it as `direct`.

Away from home, the server's upload speed is the limit: a Blu-ray uses the bit rate above 720 lines (8000 kbit/s by
default) and a DVD the other one (4000). Lower them on the [settings screen](#settings-screen) if the picture stalls. `tailscale status` shows whether the connection is
`direct` or goes through a relay, which is slower.

## DLNA

TVs (Samsung, LG, Sony...), game consoles and phone apps such as VLC or BubbleUPnP have a player of their own that
finds media servers on the home network (DLNA, or UPnP). StreamISO can be one: they list it by its name, with a
**Movies** folder and a **Series** folder (named in the account's language; a folder per series, its discs by season and disc), and play a disc
without the StreamISO app.

1. In **Account > Settings > Access**, choose the account DLNA uses under **DLNA**. The TVs see the library as that
   account does (its libraries, a Kids account's ratings), and a disc picks up where that account left it. **Off**
   (the default) turns DLNA off.
2. On Linux, start the `dlna` service too: `docker compose --profile dlna up -d`. It answers the TVs' searches
   (SSDP, UDP port 1900) on the host's network, since Docker's own network does not get them, and tells them the
   address in `SERVER_IP`. A catalog that runs without Docker answers them itself.

A DLNA player only plays, pauses and seeks: it cannot send the arrows and OK that a disc's menus need. So a disc
opens past them: where the account left it, else at the title that plays every episode, else at the first episode,
else at the film (a DVD's longest title; a Blu-ray plays its main title, without its menus). It plays in a session
of the player, like a disc opened in the app, and goes out as the plain video (HLS's H.264 and AAC) made one
continuous MPEG-TS stream. Pausing on the TV pauses the disc. Seeking asks for a time (DLNA's time seek), so the
TV's progress bar works where its player offers it. A minute and a half after the TV stops fetching the stream, the
session closes. The audio CDs are not listed.

There is no password: DLNA answers only addresses of the home network (private, Tailscale's) that ask by the
server's IP address and not through a reverse proxy, and only while an account is chosen.

**On Windows, Docker Desktop does not let the TVs' searches in** (multicast does not reach its containers, even
with host networking), so the TVs do not find the server. Docker inside WSL with mirrored networking (see
[Running on Windows](#running-on-windows)) may: its host network is the PC's.

## Troubleshooting

**The player page opens but there is no video ("video connection failed").** WebRTC UDP is not getting through.
Check `SERVER_IP` (it must be the address you use in the browser) and that UDP 52000-52100 is reachable. See the WSL2 notes above.
From another network, the server's Tailscale IP must be in `SERVER_IP` (see [Tailscale](#watching-from-another-network-tailscale)).

**A CD does not appear in the library.** The cue sheet was skipped: `docker logs streamiso-catalog` says why (missing image file, data tracks, one file per track).

**Black screen / disc does not open.** The player's log says what it opened and what libVLC complained about:

```bash
docker logs streamiso-player
```

For more, add `VLC_LOG: debug` (libVLC's debug log) or `HLS_LOG: info` (the plain video's ffmpeg) to the player's
`environment` in `docker-compose.yml` and run `docker compose up -d`.

**The control bar shows but nothing responds / "Player not ready".** The catalog could not reach the player's
remote-control port, which only answers while a disc is open. Check that the player runs (`docker ps`) and that its log
shows the disc opening.

**Clicking a button of the DVD menu does nothing.** libVLC has no call for a click in a disc menu. Use the arrows and
Enter, the remote, or the menu pad.

**Media keys do nothing, or the open control bar collapses while the mouse moves over the video.** The stream page
(streamiso-player's `www/index.html`) reports keys and mouse activity to the player page; the handle at the bottom of the page
always opens the bar.

**The screen went black during a disc.** If libVLC gives up on the disc, the player opens it again (paused: press
play), up to three times in a row. `docker logs streamiso-player` says why.
**Commercial DVD has no menu or fails to read.** Discs protected with CSS need `libdvdcss`, which is **not** included in the
image. Whether you may use it depends on your country. Unprotected images work out of the box.

## Limitations and security

- Everyone logs in, and each account sees only the libraries it was given (a Kids account, only what is rated for 12 years or younger) and edits only if allowed (see [`docs/API.md`](docs/API.md#accounts)). But a stream's address opens it, for 12 hours, to whoever has it. **Use it only on a trusted local network or behind a VPN such as Tailscale. Do not expose it to the internet.**
- The player's remote-control port (4212) has no authentication. It is not published by the compose file; keep it that way.
- Other websites cannot use the API with a user's session (the cookie is `SameSite=Strict`), and the API
  refuses requests from pages on other origins unless they carry an app's login token, and requests that name the server by a
  public name it was not given in the server names of the settings, which a website could point at it (DNS rebinding). See
  [`docs/API.md`](docs/API.md#who-may-call-the-api).
- Port 8081 (the player) is reachable by anyone on the network, and asks for a token, which the
  catalog signs for one session and 12 hours and puts in the stream page's address.
- Two sessions (discs playing at once) unless the settings say otherwise (Settings > Playback > Sessions, up to 8). The
  server encodes video live, so CPU use grows with resolution and with each session playing: the encoder threads of
  the settings are split between the sessions playing.

## Roadmap

What is left, by phase, to come close to Jellyfin. Each phase builds on the ones before it. Done so far: the SQLite
database, the first-run setup, accounts with logins, Jellyfin logins and Quick Connect, access per library, the
settings screen, sessions in the API, English and Brazilian Portuguese, the apps' server screens with discovery, the
disc page (IFO details, chapters with thumbnails, episodes, extras, cast and genres), the libraries in the
app, each viewer's DVD languages, the scheduled tasks, the backups, the users' avatars, the invitations, the TV
apps with the web page's library tabs and disc page, one address per server in every app, the ratings of OMDb
(IMDb, Rotten Tomatoes, Metacritic), the logos and backdrops of fanart.tv, and TVDB's series details and episodes
(also in the DVD order), with the data sources' order set on their own settings screen, several discs at once,
each in a session of its own, who is watching now and the next episode on the home page, the next disc played by
itself, the playback speed, and watching together (SyncPlay: invitation, who watches and controls, chat and reactions,
also on the TVs), the phone as a remote, playlists, collections, browsing by letter, rows by genre, "Because you watched", the scan as soon as a file is added, the activity log, the statistics, the dashboard, restoring a backup, the logs on screen, the quality per user or device, the quality that follows the network, skipping the opening and the credits, the artist and album pages, the lyrics, the mixes and radio, DLNA, and a Blu-ray's languages, opening and credits as a DVD's.

**Administration**

- More automated tests (playback, the VLC client)

**Clients and extensions**

- A desktop app (Windows, macOS, Linux), with Tauri or Electron around the web page
- iOS: the web page in a WebView (WebRTC since iOS 14.3)
- tvOS: costlier, since the Apple TV has no WebView: a native WebRTC library and screens of its own in Swift
- Plugins: what they cover (metadata, actions, screens) decided when it is their turn

**Not planned:** Chromecast, several qualities of the video at once, parental control, LDAP and SSO, tags and studios as filters, books and photos, NFO files, trickplay,
subtitle downloads, external subtitles, offline viewing, notifications and webhooks, HTTPS of its own, Roku, Kodi,
Live TV.

## Project layout

```
streamiso/
├── docker-compose.yml     the two services (catalog, player)
├── catalog/               the library service (Go, see catalog/README.md)
│   ├── cmd/catalog/       start-up: puts the pieces together
│   ├── internal/domain/   the rules: titles, seasons, genres, edits, CD tracks
│   ├── internal/app/      the use cases: catalog, library, metadata, playback
│   ├── internal/ports/    the interfaces the use cases need
│   ├── internal/adapters/ files, ISO/CUE scanning, the player, TMDB, MusicBrainz
│   └── internal/httpapi/  the HTTP API, which also serves the web page
├── docs/API.md            the HTTP API, and who may call it
├── .github/workflows/     CI: the catalog's checks, the compose file and the catalog image
└── assets/                logo files and screenshots
```

The other parts have their own repositories, each publishing its image or app:

| Repository | What it is |
|---|---|
| [streamiso-web](https://github.com/getstreamiso/streamiso-web) | The web page (TypeScript + Preact), which the catalog image fetches and bundles (and the image `ghcr.io/getstreamiso/streamiso-web`) |
| [streamiso-player](https://github.com/getstreamiso/streamiso-player) | The player service (C#), as the image `ghcr.io/getstreamiso/streamiso-player` |
| [streamiso-packaging](https://github.com/getstreamiso/streamiso-packaging) | Installs StreamISO from the published images, with nothing to build |
| [streamiso-android](https://github.com/getstreamiso/streamiso-android), [streamiso-tizen](https://github.com/getstreamiso/streamiso-tizen), [streamiso-webos](https://github.com/getstreamiso/streamiso-webos) | The apps for Android, Samsung TVs and LG TVs |

A change to the API that the web page or the player also needs is made in each repository; the catalog image is built
with the web page's `master` (`WEB_REF` in `catalog/Dockerfile`).

## Contributing

Contributions are welcome, from typo fixes to new features. Since the code was written by an AI assistant, careful
review, bug reports and tests are especially valuable.

- Open an issue first for anything big, so the direction can be agreed.
- By contributing you agree that your work is released under the Apache License 2.0.
- Keep it simple: one SQLite file and plain files in the data folder, and nothing to install besides Docker.
- Describe how you tested the change (which disc type, which browser or TV).

## License

StreamISO is released under the [Apache License 2.0](LICENSE). You may use, modify and distribute it, including commercially,
as long as you keep the copyright notice and the [`NOTICE`](NOTICE) file and state any changes you made. Contributions you
submit are licensed under the same terms (section 5 of the license).

Third-party components keep their own licenses (see [`NOTICE`](NOTICE)). The player image installs libVLC, libdvdnav and
libbluray (LGPL), FFmpeg and x264 (GPL, run as separate programs) and Java from their distributions; the player
links LibVLCSharp (LGPL) and SIPSorcery (BSD) from NuGet. The catalog image builds a small FFmpeg (LGPL) from its
source and runs it as a separate program for the chapters' thumbnails.

## Credits

- Built by Rubens ([@rubinhos](https://github.com/rubinhos)) in conversation with [Claude](https://claude.ai) (Anthropic), which wrote the code.
- The StreamISO icon is original artwork released with this project.
- [VLC](https://www.videolan.org/vlc/) (libVLC, libdvdnav, libbluray) and [LibVLCSharp](https://code.videolan.org/videolan/LibVLCSharp) play the discs; [SIPSorcery](https://github.com/sipsorcery-org/sipsorcery) streams them over WebRTC; [FFmpeg](https://ffmpeg.org) with x264 encodes them
- [Neko](https://github.com/m1k1o/neko), which StreamISO streamed through before it had its own player
- Album data from [MusicBrainz](https://musicbrainz.org) and covers from the [Cover Art Archive](https://coverartarchive.org).
- This product uses the [TMDB](https://www.themoviedb.org) API but is not endorsed or certified by TMDB.
- Avatars of characters: Metadata provided by [TheTVDB](https://thetvdb.com). Please consider adding missing information or [subscribing](https://thetvdb.com/subscribe). Character art from [fanart.tv](https://fanart.tv).
- Anime characters from [AniList](https://anilist.co).
- Logos and backdrops from [fanart.tv](https://fanart.tv); ratings from the [OMDb API](https://www.omdbapi.com).
- Each source is credited again under the avatar gallery, when the gallery shows its pictures. TheTVDB, fanart.tv and OMDb need a key of the server's own admin; StreamISO ships none.

"StreamISO" is not affiliated with Stremio.
