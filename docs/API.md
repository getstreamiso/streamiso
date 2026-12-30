# StreamISO HTTP API

The catalog service (`catalog/`, port 8080 by default) serves both the web page and
a small JSON API. The web page uses nothing else, so any other client (a TV app, a phone remote, a script)
can do the same. Everything below is relative to `http://<server>:8080`.

**Everything needs a login.** The first time, the server has no account, and every page leads to `/setup`, which
makes the administrator. After that, a browser logs in at `/login`, and an app with `POST /api/auth/token`. See
[Accounts](#accounts) and [Apps](#apps).

## Accounts

A browser logs in with `POST /api/auth/login`, and is then known by a session cookie (`HttpOnly`,
`SameSite=Strict`) that lasts 90 days after its last use. An app logs in with `POST /api/auth/token` and sends the
token it gets as `Authorization: Bearer <token>`; it lasts a year after its last use. An administrator's **API
key**, for scripts, is sent the same way and never lapses. Every route below needs a user, except: `/api/setup`,
`/api/auth/*`, `/api/info`, the two Quick Connect routes an app calls, the invitation's two routes a guest calls and `/healthz`. Without a user, the API answers `401` with the code
`login_required`, or `setup_required` while there is no account; a page leads to `/login?next=...` or `/setup`.

**Usernames and names.** An account logs in with its **username**: a code of 3 to 32 letters (`a` to `z`) and
digits, with no spaces, accents or symbols, kept in lower case and typed in any case (`400 bad_username`
otherwise). The **name** (`name`) is the one shown, up to 64 characters of any kind; without one, the username
shows.

What each account may do: an **administrator** does everything. Anyone else sees the discs of every library
(`all_libraries`, the ones made later too) or of the libraries in `libraries` (their ids, see the settings'
`libraries`); a disc they may not see answers `404`. A **Kids** account (`kids`) sees, of those, only the films
and series whose age rating (TMDB's, in the country of the TMDB language, else the United States') is for 12 years
or younger (`L`, `10`, `12`, `G`, `PG`, `TV-Y7`, `TV-PG`...), and the CDs; a film or series with no rating is not
seen. An administrator is never a Kids account. Anyone else edits the discs' details, covers and posters only
with `can_edit` (else `403`, `not_allowed`). Each user has their own **watched** marks, their own
**favorites** and their own **positions** (`resume`); the edits are everyone's. The positions saved while a disc plays are those of the
user who opened it. A new account starts with none.

**Jellyfin accounts.** When the settings allow it (`jellyfin_url`, `jellyfin_login`), a username that is not
a StreamISO account's logs in with a Jellyfin server's user: the catalog checks the name and password with
`POST /Users/AuthenticateByName` (and closes the session Jellyfin opens for it). The first login makes the account
here, linked to the Jellyfin user by its id; `jellyfin` is true in it. Its name is the Jellyfin user's, and its
username is made from it (letters and digits, without accents; `joaosilva` for João Silva, with a number after it
when taken). It logs in with the Jellyfin name, as Jellyfin does. Its password is never stored: it cannot be
changed here (`409 jellyfin_account`). With `jellyfin_admins`, each login takes the administrator rights from
Jellyfin. A StreamISO account's username always goes to its own password.

A user, as these routes give it:

```json
{"id": 1, "username": "ana", "name": "Ana Lima", "admin": false, "can_edit": false, "all_libraries": false, "libraries": ["3f9a1c07"], "kids": true, "lang": "pt-BR", "created": 1798026620, "jellyfin": false, "avatar": "/api/avatars/tvdb-7240/image"}
```

`lang` is the interface's language (`en`, `pt-BR`), or `""` for the browser's. `avatar` is the address of the picture
of the avatar the user chose (below), or `null` for none.

| Route | Who | What |
|---|---|---|
| `GET /api/setup` | anyone | `{"needed": true}` while there is no account, else `{"needed": false}` |
| `POST /api/setup` | anyone, once | `{"username", "name"?, "password", "lang"}`: makes the administrator and logs in (`409 setup_done` afterwards) |
| `POST /api/auth/login` | anyone | `{"username", "password"}` (the username in any case): the user, and the cookie. `401 wrong_login`; after 5 wrong passwords in 10 minutes from one address, `429 too_many_attempts` |
| `POST /api/auth/token` | anyone, any origin | `{"username", "password", "device"?}`: logs an app in. `{"token", "user", "media_token"}`; `device` names it in the list of devices ("Living room TV"). Throttled like the login |
| `POST /api/auth/logout` | anyone | Ends the session: the cookie's, or the bearer token's |
| `GET /api/info` | anyone, any origin | `{"product": "StreamISO", "version", "id", "name", "setup_needed", "jellyfin_login"}`, for an app to recognise the server (and to say that Jellyfin accounts work too). `id` is the same at every address the server is reached by, and across restarts; `name` is the settings' `server_name` |
| `POST /api/quickconnect` | anyone, any origin | `{"device"?}`: a Quick Connect code for an app to show, `{"code", "secret", "expires"}` (below) |
| `GET /api/quickconnect/<secret>` | anyone, any origin | `{"authorized": false}` while the code waits; once it is used, `{"authorized": true, "token", "user", "media_token"}`, only this once. `404 no_such_request` when it expired |
| `POST /api/quickconnect/device` | a user | `{"code"}`: what the app showing it is, `{"name", "agent", "address"}`, for the user to say it is theirs before `authorize`. Errors as `authorize`, whose count of wrong codes it shares |
| `POST /api/quickconnect/authorize` | a user | `{"code"}`: logs in, as oneself, the app showing it; `{"device"}`, its name. `404 bad_code`; after 5 wrong codes in 10 minutes, `429 too_many_attempts` |
| `GET /api/me` | a user | The user, and a `media_token` |
| `PUT /api/me` | a user | `{"name"?, "lang"?, "quality"?}`: changes one's own name shown, language or quality (the username is the administrator's to change). `quality` is the most one's discs play at: `""` (the server's settings), `"1080"`, `"720"`, `"480"` or `"360"` (`400 bad_quality`) |
| `PUT /api/me/avatar` | a user | `{"avatar": "<id>"}`: takes an avatar of the gallery as one's own (`404 unknown_avatar` for one it does not have); `""` for none. Answers the user |
| `GET /api/avatars` | a user | The avatars' gallery (below) |
| `GET /api/avatars/<id>/image` | a user (or `?t=<media_token>`) | An avatar's picture |
| `POST /api/me/password` | a user | `{"current", "new"}`: changes one's own password and ends one's other sessions (browsers and apps; API keys stay) and invitations |
| `GET /api/me/devices` | a user | `{"devices": [...]}`: one's browsers and apps, last used first (below) |
| `DELETE /api/me/devices/<id>` | a user | Logs one of them out (`404 no_such_device` for anyone else's) |
| `PUT /api/me/devices/<id>` | a user | `{"quality"}`: the most a disc opened from it plays at, as `PUT /api/me`'s; `""` for its user's. Answers the device |
| `GET /api/devices` | administrator | Everyone's, each with its `user` (`{"id", "name"}`) |
| `DELETE /api/devices/<id>` | administrator | Logs anyone's device out |
| `PUT /api/devices/<id>` | administrator | Sets anyone's device's quality |
| `GET /api/keys` | administrator | `{"keys": [...]}`: the API keys, as devices of kind `key` |
| `POST /api/keys` | administrator | `{"name"}`: a new key, `{"key", "token"}`. The token is shown only this once; the key acts as the administrator who made it (`400 bad_key_name` without a name) |
| `DELETE /api/keys/<id>` | administrator | Deletes a key |
| `GET /api/users` | administrator | `{"users": [...]}`, by name |
| `POST /api/users` | administrator | `{"username", "name"?, "password", "admin"?, "can_edit"?, "all_libraries"?, "libraries"?, "kids"?}`: a new user (by default not an administrator, not an editor, not Kids, seeing every library). `libraries` keeps the ids of libraries there are |
| `PUT /api/users/<id>` | administrator | The same fields, each optional; a new `password` ends that user's sessions, API keys and invitations, and losing the administrator's rights ends the keys and invitations. One cannot take away one's own administrator rights (`409 own_admin`) |
| `DELETE /api/users/<id>` | administrator | Deletes the user, with their watched marks, favorites and positions; not oneself (`409 own_account`) |
| `GET /api/invites` | administrator | `{"invites": [...]}`, the invitations that can still be used, newest first: `id`, `username` (`""`: the guest picks it), `name`, `admin`, `can_edit`, `all_libraries`, `libraries`, `kids`, `by` (who made it), `created`, `expires` |
| `POST /api/invites` | administrator | `{"username"?, "name"?, "admin"?, "can_edit"?, "all_libraries"?, "libraries"?, "kids"?}`: a new invitation, with the same defaults as a new user. Answers it with its `token` and the `path` of its link (`/invite/<token>`), shown only now, and with the settings' `public_url` the whole link, `url`. A username taken answers `409 user_exists` |
| `DELETE /api/invites/<id>` | administrator | Removes an invitation: its link no longer works (`404 no_such_invite` for none) |
| `GET /api/invite/<token>` | anyone | The invitation of a link, without its `id`, for the sign-up page (`404 invalid_invite` when it was used, removed or lapsed) |
| `POST /api/invite/<token>` | anyone | `{"username", "name"?, "password", "lang"?}`: makes the invitation's account, with its rights and its username (the `username` sent counts only when it has none) and the `name` sent, or else the invitation's, logs the browser in as it, and answers the user. The invitation is spent |
| `GET /api/settings` | administrator | `{"settings": {...}, "choices": {"h264_profile": [...], "deinterlace": [...], "library_kind": ["video", "music"], "library_icon": ["movie", ...]}}`: the server's settings (below) |
| `PUT /api/settings` | administrator | Any of the settings' fields: changes them and answers like `GET`. Values are checked first; nothing changes on an error |
| `GET /api/folders?path=` | administrator | The folders inside `path` (the media root when it is missing), to choose a library's: `{"root": "/media", "path", "parent", "folders": [{"name", "path"}], "more"}`. `parent` is empty at the root; hidden folders are left out, and `more` says the list stopped at 2000. Only folders inside the media root, also through links (`400 folder_outside_media`, `404 folder_not_found`) |
| `POST /api/settings/jellyfin/test` | administrator | `{"url"}`: checks a Jellyfin server's address before it is saved, `{"name", "version"}` (`502 jellyfin_unreachable`) |

Names have 1 to 64 characters, passwords 8 to 256 (one set when 4 were enough still logs in). Passwords are stored as PBKDF2-SHA256 (600,000 rounds, a
random salt); sessions and keys as the SHA-256 of their token.

A device, as these routes give it:

```json
{"id": 12, "kind": "app", "name": "Living room TV", "agent": "Mozilla/5.0 (SMART-TV; Tizen 6.0) ...", "addr": "192.168.0.31", "created": 1798026620, "seen": 1798113020, "current": false}
```

`kind` is `web` (a browser), `app` or `key`; `name` is what the app called its device (empty for a browser:
the page names it from `agent`); `addr` and `seen` are where and when it was last used (`seen` is kept to
the minute); `current` marks the device that asked.

### Invitations

An administrator invites someone who has no account yet with a link, `/invite/<token>`, sent however they like
(a message, an e-mail). The link opens the sign-up: the rights are those the administrator chose, and so is the name,
if they gave one; the guest makes the password, and picks the name when there is none. It works once, for 7 days,
and an administrator can remove it before. The server stores only the token's hash, and the page sends no referrer,
so the link does not leak to the sites it loads from.

### Avatars

The gallery a user picks an avatar from, made by the `avatars` task from the films and series of the library that
TMDB matched, at most 8 a title: its main characters. They are TVDB's regular characters (featured first; needs
`tvdb_key`) and, for a cartoon (TMDB's genre Animation), fanart.tv's character art of a series (the most liked 4, with
no names; needs `fanart_key`) and AniList's main characters of an anime (original language Japanese), in the order of
`source_order.characters`. In a film or series with actors, the characters with no picture there are filled in from
the first of the cast with a photo (TMDB); `name` is the actor and `role` the character (empty when they are themselves),
whichever the picture is. A cartoon never gives its voice actors. Pictures are downloaded once. An
actor of several titles is under each of them, with the same `id` and the role in that title. A
title that leaves the library takes its avatars with it, but for those a user chose.

```json
{"avatars": [
  {"id": "tmdb-6384", "name": "Keanu Reeves", "role": "Neo", "title": "Matrix", "image": "/api/avatars/tmdb-6384/image"},
  {"id": "tvdb-7240", "name": "Homer Simpson", "role": "", "title": "Os Simpsons", "image": "/api/avatars/tvdb-7240/image"}
]}
```

By title, then in each title's order. `role` is the character an actor plays; `name` is `""` for a picture with no
name.

## Apps

An app (a TV, a phone) talks to the API as a browser page of another origin, or as no page at all:

1. Find the server on the network ([below](#finding-servers)) or ask the user for its address, and `GET /api/info`
   to check it is a StreamISO server. Keep its `id`: two addresses with the same one (the home network's and
   Tailscale's, say) are one server.
2. `POST /api/auth/token` with the user's name and password, and a name for the device. Keep the `token`: it is
   the login, until the user logs the device out (from the account page) or it goes unused for a year.
3. Send it on every call as `Authorization: Bearer <token>`. A `401` means the login ended: ask for the password
   again. `POST /api/auth/logout` with it ends it.
4. Covers (`/api/cover/<id>`) and the plain video (`/api/sessions/<id>/hls/...`) are loaded by `<img>` and `<video>`, which
   cannot send the header: add `t=<media_token>` to their URLs. A media token is good for at least 24 hours and opens only
   those; a new one comes with every `GET /api/discs` and `GET /api/me`. The URL `POST /api/sessions/<id>/hls` answers
   carries one already, and the playlist it names passes it on to its segments.

### Finding servers

An app finds the servers on its network without asking for an address: it sends `who is StreamISO?` by UDP to
port 7360, to the network's broadcast address (`255.255.255.255` or one like `192.168.0.255`), and listens for a
second or two. Every server there answers, to the address and port the question came from:

```json
{ "product": "StreamISO", "version": "0.9.6", "id": "4f1c…", "name": "StreamISO", "port": 8080,
  "hosts": ["streamiso.example.com"] }
```

The server is at the address the answer came from, on `port` (the web page's and the API's).
`hosts` are the other names it is reached by (the settings' `allowed_hosts`). The server answers only addresses of a
home network: private ones, loopback, link-local and Tailscale's (`100.64.0.0/10`).

Broadcasts do not cross Tailscale or routers, and some Docker setups do not pass them to the container: an app
should also let the user type an address.

### Quick Connect

Typing a password with a TV remote is slow. Instead of step 2, an app can:

1. `POST /api/quickconnect` with a name for the device. Show the `code` (6 digits) and tell the user to type it in
   StreamISO on a phone or a computer: Account, Quick Connect (the link `/account?code=<code>` opens there with it).
   Keep the `secret`, and show nobody.
2. Every few seconds, `GET /api/quickconnect/<secret>`. When `authorized` is true, the answer is the same as the
   token login's, and the device is logged in to the account of whoever typed the code.
3. A code works for 5 minutes (`expires`, Unix seconds). On `404 no_such_request`, ask for a new one.

The codes live in the server's memory: a restart forgets them. At most 50 wait at once (`429 quick_connect_busy`).

### Settings

The settings live in the database, and change only from the settings screen or this API.

| Field | Meaning |
|---|---|
| `tmdb_key`, `tmdb_language` | TMDB API key (DVD lookups) and the language of titles, synopses and genres |
| `tvdb_key`, `tvdb_pin` | TVDB API key, and a subscriber's PIN for a key that needs one: a series' synopsis and episodes, and the characters of films and series, for the avatars |
| `fanart_key` | fanart.tv API key: the character art of cartoon series, for the avatars, and the disc page's logos and backdrops |
| `omdb_key` | OMDb API key: the disc page's IMDb, Rotten Tomatoes and Metacritic ratings |
| `source_order` | The order the data sources are asked in, a list for each kind of data: `details` (a series' synopsis and runtime: `tmdb`, `tvdb`; `tmdb` must stay), `episodes` (`tmdb`, `tvdb`), `logos` (`fanart`, `tmdb`), `backdrops` (`tmdb`, `fanart`), `characters` (`anilist`, `tvdb`, `fanart`). The first that has a value gives it; one left out is not asked. `choices.source_order` lists each list's sources in their default order |
| `tvdb_episode_order` | The order of TVDB's episodes: `aired` (as on TV) or `dvd` |
| `musicbrainz_contact` | Contact sent to MusicBrainz in the `User-Agent` (CD lookups). MusicBrainz refuses most searches without one, so "Search as" for CDs needs it |
| `stream_resolution`, `bluray_resolution` | Largest picture for a DVD and for a Blu-ray, `WxH` (even, 160x120 to 7680x4320); an empty Blu-ray size uses the DVD one |
| `stream_fps` | The most frames per second, 10 to 60; 0 (the default) for as many as the disc has |
| `stream_bitrate`, `bluray_bitrate` | Video bit rate in kbit/s, 300 to 100000 (the second above 720 lines) |
| `video_encoder` | What encodes the video, one of `choices.video_encoder`: `auto` (the default) and `gpu` use the server's graphics chip when it works, else the CPU; `cpu` is always the CPU. Beside `settings`, the answer has `encoder`: `gpu` is what the player found of the chip (`ok`, `failed`, `none`: the container has no device, `off`: not looked for) and `in_use` what encoded last (`gpu`, `cpu`); both are empty while the player has not said |
| `encoder_threads`, `stream_keyint` | Encoder threads on the CPU (1 to 64) and frames between key frames (0 to 600, 0 = one a second) |
| `player_sessions` | How many sessions the player offers (1 to 8), each playing one disc; the encoder threads are split between the sessions playing |
| `autoplay_next` | `true` (the default): a DVD played to its end is marked watched for whoever opened it, and the next disc of its season (else the next season's first, or a film's next disc) opens in the same session, at its first episode (or where it was left) |
| `h264_profile` | One of `choices.h264_profile` |
| `deinterlace` | One of `choices.deinterlace` (`off` for none) |
| `dvd_menu_language`, `dvd_audio_language`, `dvd_subtitle_language` | Languages a DVD prefers; empty for the disc's own |
| `server_name` | What apps list the server as, up to 60 characters (`StreamISO` when empty) |
| `allowed_hosts` | Names the server may be reached by beyond the built-in ones (see below), a list |
| `public_url` | The address others open the library at (`http://` or `https://`, with no path), for the links to share; its name is also one the server answers by. Empty: the links use the address of whoever makes them |
| `player_url` | The player's address behind a reverse proxy (`http://` or `https://`), for the stream page's `url`; empty for the server's own address, port 8081 |
| `jellyfin_url` | A Jellyfin server's address (`http://` or `https://`), or empty |
| `jellyfin_login`, `jellyfin_admins` | Jellyfin's users may log in; and its administrators are StreamISO's ([Accounts](#accounts)). `jellyfin_login` needs `jellyfin_url` |
| `dlna_user` | The id of the account [DLNA](#dlna) browses and plays as; `0` (the default) turns DLNA off |
| `libraries` | The libraries, a list (at most 50) of `{"id", "name", "kind", "folders", "icon"}`: `id` is the server's (8 hexadecimal digits, made for a new library and kept when it is renamed: send it back), a name of its own (up to 60 characters, unique in any case), a kind (`video`: DVD and Blu-ray `.iso` images; `music`: audio CD `.cue` + `.bin`) and 1 to 50 absolute folders inside the media root (`/media`, where Docker mounts `MEDIA_ROOT`); `icon`, the icon of its tab, one of `library_icon`, or `""` for the one its name suggests. None at first |

A change applies to the next disc that opens; a new TMDB key, language or MusicBrainz contact also looks up the
library again. Other library folders are scanned at once.

### Scheduled tasks

Work the server does on its own, as Jellyfin's scheduled tasks (administrators only):

| Task | Does | Its own triggers |
|---|---|---|
| `scan` | Scans the libraries and reads each DVD's IFO files (titles, chapters, extras, languages) | every 6 hours |
| `metadata` | Fetches again what TMDB says of every DVD (keeping its match and poster), looks up the ones not looked up, downloads the cast's photos | every 168 hours |
| `thumbs` | Makes the chapters' stills still missing | after a scan with changes |
| `segments` | Finds the DVDs' and Blu-rays' openings and end credits (series by their sound, films by their last chapter), for the player's Skip buttons; skipped without ffmpeg | after a scan with changes |
| `avatars` | Makes the avatars' gallery (below); skipped without a TMDB key | every 24 hours |
| `cleanup` | Deletes downloaded images nothing uses (discs no longer in a library, people on no disc, stills no longer made, avatars no longer in the gallery); skipped while a library folder is away | every 168 hours |
| `backup` | Copies the database to `DATA_DIR/backups`, keeping the newest 7 | daily at 03:00 |
| `optimize` | `ANALYZE` and `VACUUM` of the database | every 168 hours |
| `updates` | Asks GitHub for the newest release | at start, every 24 hours |
| `activity` | Deletes the activity log's lines older than the settings' `activity_days` | every 24 hours |

A trigger is `{"kind": "interval", "hours": 1..720}` (from the end of the last run; a task never run waits from
the server's start), `{"kind": "daily", "at": "HH:MM"}` (the server's time; a time missed while the server
was off runs at once), `{"kind": "startup"}` or `{"kind": "after_scan"}` (after a scan that found a disc added,
removed or changed). A task runs once at a time; tasks run side by side.

| Route | Body | |
|---|---|---|
| `GET /api/tasks` | | `{"tasks": [...]}`, below |
| `POST /api/tasks/<id>/run` | | Runs it now (nothing if it runs). Answers the list |
| `POST /api/tasks/<id>/cancel` | | Stops it. Answers the list |
| `PUT /api/tasks/<id>/triggers` | `{"triggers": [...]}` | Its triggers (`[]`: by hand only; at most 10, none twice; `400 bad_setting`). Answers the list |
| `DELETE /api/tasks/<id>/triggers` | | Back to its own triggers. Answers the list |

An unknown id is `404 unknown_task`. Each task:

```json
{ "id": "backup", "running": false, "triggers": [ { "kind": "daily", "at": "03:00" } ], "custom": false,
  "defaults": [ { "kind": "daily", "at": "03:00" } ], "next": 1766718000,
  "last": { "start": 1766631600, "end": 1766631601, "result": "ok", "details": { "file": "streamiso-20261225-030000.db", "kept": 7 } } }
```

`last` is null for a task never run; its `result` is `ok`, `failed` (with `error`) or `cancelled`, and its
`details` are the task's own: `scan` `{discs, dvds, unreadable}`, `metadata` `{refreshed, found, photos,
failed}`, `thumbs` `{made, failed}`, `segments` `{discs, openings, credits}`, `cleanup` `{files, bytes}`, `backup` `{file, kept}`, `optimize`
`{bytes}`, `updates` `{current, latest, newer, url}`, `activity` `{deleted, days}`; or `{skipped}` when there was nothing it could do
(`no_tmdb_key`, `no_ffmpeg`, `libraries_unavailable`, `no_discs`). A running task has `progress` (0 to
100) and `started`; `next` (Unix seconds, 0 for none) is when its triggers run it next.

### Dashboard

`GET /api/dashboard` (administrators only) is the server's state; the dashboard also reads `/api/sessions`,
`/api/tasks`, `/api/activity` and `/api/stats`.

```json
{ "version": "0.9.6", "started": 1798330579, "uptime": 3600,
  "discs": { "dvd": 3, "bluray": 0, "cd": 1 }, "libraries": 2, "missing_folders": [],
  "db_bytes": 131072, "backups": { "count": 7, "latest": 1798300800, "file": "streamiso-20261226-030000.db" },
  "disk": { "data": { "free": 7671738368, "total": 254904627200 }, "media": null },
  "problems": [ { "at": 1798330600, "level": "warning", "text": "WARNING: The task updates failed: HTTP Error 403" } ],
  "problems_total": 1 }
```

`missing_folders` are the libraries' folders that cannot be read now. `disk` is the room of the disk that holds
`DATA_DIR` and of the one that holds the discs (null where the system does not tell). `problems` are the newest
20 warnings and errors of the catalog's log since it started (it keeps its last 500 lines), `problems_total` how
many of them it keeps.

### Logs

`GET /api/logs?source=catalog|player&min=warning` (administrators only) is the last lines of the catalog's log or
of the player's (each keeps 1000 since it started), newest first: `{"source", "lines": [{"at", "level", "text"}]}`,
`level` one of `info`, `warning`, `error`. Without `min` every line; with `min=warning` only the warnings and the
errors. The player's lines come from its `GET /api/log`, with the admin's session; when it cannot be read the answer
is `502 player_log_unavailable` (`reason`). `400 bad_log`: another source or level.

### Backups

Administrators only.

| Route | |
|---|---|
| `GET /api/backups` | `{"backups": [{"name", "size", "at"}], "restoring": bool}`, newest first |
| `GET /api/backups/{name}` | the file, to download |
| `DELETE /api/backups/{name}` | deletes it; answers the list |
| `POST /api/backups/{name}/restore` | restores it |
| `POST /api/backups/restore` | restores the database the body is (`application/octet-stream`, at most 4 GiB) |

A restore answers `202 {"restarting": true, "backup": "<the copy of the database before the restore>"}` and the
catalog starts again about a second later (on Linux in the same process; elsewhere it ends with code 3 for its
service to start it). The page then waits for `/api/dashboard` to show a new `started`, or a 401 when its session
is not in the restored database. Errors: `not_a_backup` and `newer_backup` (400), `restoring` (409), `backup_too_large`
(413). The logins, API keys and invitations of the backup end: everyone logs in again. The activity log keeps `backup_restored` (the file's name, "" for an upload) and `backup_deleted`.

### Activity log

`GET /api/activity` (administrators only) reads the activity log, newest first: `?limit=` lines (at most 200,
the default), `?before=<id>` for the lines older than one, `?user=<id>` and `?kind=` to filter (an unknown
kind is `400 bad_kind`).

```json
{ "lines": [ { "id": 42, "at": 1798325000, "user_id": 2, "user": "Bia", "kind": "play", "disc": "3dca5f54c298",
  "title": "Heat", "detail": "", "device": "", "addr": "192.168.1.20" } ],
  "more": true, "kinds": ["login", "login_failed", "play", "..."] }
```

`user` is the name at the time (for `login_failed`, the name tried, with `user_id` 0); `title` is the disc's
title now, or the one it had while it is no longer in a library. The kinds: `login` (`detail`: `web` or
`app`, with the app's `device`), `login_failed`, `play` (no `disc` for a playlist), `finished` (a DVD played
to its end), `watched`, `unwatched`, `edit`, `match`, `episodes`, `cover` (`detail`: `poster`, `upload` or
`removed`), `settings`, `user_created`, `user_changed`, `user_deleted` (`detail`: the account's name),
`invite_created`, `invite_deleted`, `invite_accepted` (`detail`: who invited), `key_created` (`detail`: its
name), `key_deleted`, `device_removed` and `task_run` (`detail`: the task's id). The settings'
`activity_days` (1 to 3650, 90 by default) is how long a line is kept.

### Statistics

`GET /api/stats?days=30&tz=180` (administrators only) counts the activity log's `play` and `finished` lines of
the last `days` (7, 30 or 90; another is `400 bad_period`), by the viewer's days and hours: `tz` is their offset
from UTC in minutes, as JavaScript's `getTimezoneOffset()` (180 in Brasília).

```json
{ "periods": [7, 30, 90],
  "stats": { "days": 30, "kept": 90, "plays": 144, "finished": 65, "viewers": 3, "titles": 12,
    "by_day": [ { "day": "2026-11-27", "plays": 10, "finished": 5 } ],
    "by_hour": [2, 2, 0, "... 24 counts of plays"],
    "users": [ { "user_id": 1, "user": "Ana", "plays": 61, "finished": 30 } ],
    "discs": [ { "disc": "3dca5f54c298", "title": "Heat", "plays": 18, "finished": 6, "viewers": 2 } ] } }
```

`by_day` has every day of the period, oldest first; `users` and `discs` (the 10 most played) are by plays.
`viewers` counts the users who played something, `titles` the discs played; a playlist counts as a play with no
disc. `kept` is the settings' `activity_days`: the statistics reach no further back.

## Who may call the API

Browsers name the page behind a request in its `Origin` header, and the API uses it so that another website,
opened on the same network, cannot use it. A request under `/api/` is accepted when:

- it has **no `Origin`**: a native app or a script (`curl`), or a same-origin `GET`;
- its `Origin` is **this server**, as the browser reached it (`Host`, or `X-Forwarded-Host` behind a reverse proxy);
- it carries a token in **`Authorization: Bearer`** (an app's login or an API key). This is the way for apps that
  run from a `file://` URL (the TV apps), which send the origin `null`. Any website can send `null` too, from a
  sandboxed frame, so the origin alone proves nothing: the token does;
- it is `POST /api/auth/token`, `GET /api/info` or Quick Connect (`POST /api/quickconnect`,
  `GET /api/quickconnect/<secret>`), which an app calls before it has a token.

Anything else gets `403` (`foreign_origin`). Every other origin gets the CORS headers, without credentials, so
an app can read the answers. The browser's cookie counts only for this server's own pages: a page of another
origin, even another port of the same address (the player's page), is never taken for the user.

`<img>` and `<video>` send no `Origin` and no header: covers and the plain video need the browser's cookie (the
server's own pages) or a media token in their URL (`?t=`, see [Apps](#apps)).

**The name the server is reached by.** Every request, pages included, must name the server in its `Host` header by
an IP address, `localhost`, a name without dots (`nas`), a home-network name (`.local`, `.lan`, `.home`, `.internal`,
`.home.arpa`) or a Tailscale MagicDNS name (`.ts.net`). Any other name gets `403` unless it is listed in
the settings' `allowed_hosts` (e.g. `streamiso.example.com` behind a reverse proxy that keeps the `Host`). This
stops DNS rebinding, where a website points its own name at the server's address, so that its pages pass for the
server's own origin.

## Errors

An error answer is JSON with the message in English, a `code` that stays the same, and `params` when the message
names values:

```json
{"error": "Year: use a value between 1888 and 2100", "code": "out_of_range", "params": {"field": "year", "min": 1888, "max": 2100}}
```

Apps can show `error` as it is, or translate by `code` (the web page does, in `src/shared/locales` of [streamiso-web](https://github.com/getstreamiso/streamiso-web)). A code an
app does not know may come from a newer server: it shows `error` then. A 404, 405 or 413 is an HTML page, as before.

| Code | Status | Params | When |
|---|---|---|---|
| `invalid_json` | 400 | | The body is not a JSON object |
| `invalid_value` | 400 | | A bad value, with no code of its own |
| `not_a_number` | 400 | `field` | A number field holds something else (`year`, `season`, `disc`, `value`) |
| `out_of_range` | 400 | `field`, `min`, `max` | A number outside its range |
| `missing_cover` | 400 | | `POST /api/disc/<id>/cover` without a `cover` file |
| `image_too_large` | 413 | | A cover over 8 MB |
| `unsupported_image` | 400 | | A cover that is not JPG, PNG or WebP |
| `invalid_title` | 400 | | Bad `tmdb_kind` / `tmdb_id` in the posters query |
| `invalid_poster` | 400 | | Bad poster in `POST /api/disc/<id>/poster` |
| `tmdb_not_set` | 400 | | DVD lookups need a TMDB key in the settings |
| `musicbrainz_contact_not_set` | 400 | | "Search as" for a CD needs a contact for MusicBrainz in the settings |
| `posters_need_video` | 400 | | Posters asked for an audio CD |
| `lookup_busy` | 503 | | A background lookup is still running |
| `search_failed` | 502 | `detail` | The search (TMDB, MusicBrainz) failed |
| `invalid_match` | 400 | | Bad choice in `POST /api/disc/<id>/match` |
| `match_not_found` | 404 | | TMDB or MusicBrainz has no such title or album |
| `match_failed` | 502 | `detail` | The chosen title's details could not be fetched |
| `poster_failed` | 502 | `detail` | The poster could not be fetched |
| `poster_unavailable` | 502 | | TMDB did not send the poster |
| `nothing_playing` | 409 | | A player command with nothing open |
| `player_not_ready` | 503 | | The player does not answer yet |
| `unknown_action` | 400 | | A player command it does not know |
| `bad_command` | 400 | | A command the player cannot take (a bad `nav` direction) |
| `unknown_menu` | 400 | | A menu id it does not know |
| `not_in_control` | 403 | | A command, stop or disc in a session the caller may not control ([Watching together](#watching-together)) |
| `not_session_opener` | 403 | | A change to who controls a session, by someone who did not open its disc |
| `not_session_owner` | 403 | | Turning watching together on or off, by someone who did not open the disc |
| `volume_per_device` | 409 | | The `volume` command while watching together is on: each device sets its own |
| `together_off` | 409 | | A chat message or reaction while watching together is off |
| `unknown_reaction` | 400 | | A reaction that is not one of the group's `reactions` |
| `empty_message` | 400 | | A chat message with no text |
| `message_too_long` | 400 | | A chat message over 500 characters |
| `unknown_task` | 404 | | A scheduled task id it does not know |
| `unknown_avatar` | 404 | | An avatar id the gallery does not have |
| `invalid_invite` | 404 | | An invitation's link that was used already, removed, or lapsed |
| `no_such_invite` | 404 | | No invitation with that id |
| `bluray_use_menu` | 400 | | `return` on a Blu-ray, which has only the pop-up menu |
| `last_track` | 400 | | `track_next` on a CD's last track |
| `hls_not_set` | 501 | | Plain video is not set up |
| `hls_failed` | 502 | | Plain video could not start |
| `hls_timeout` | 504 | | Plain video did not start in time |
| `unknown_host` | 403 | `host` | The server is reached by a name it does not know (above) |
| `foreign_origin` | 403 | | Another origin's call without a token |
| `setup_required` | 401 | | No account yet: open `/setup` |
| `login_required` | 401 | | No session (or it ended) |
| `setup_done` | 409 | | `POST /api/setup` once there is an account |
| `wrong_login` | 401 | | Wrong name or password |
| `too_many_attempts` | 429 | | Too many wrong passwords from this address, or wrong Quick Connect codes from this user |
| `wrong_password` | 403 | | The current password given to change it is wrong |
| `not_allowed` | 403 | | The account may not do this |
| `user_exists` | 409 | | Another user has that username (in any case) |
| `no_such_user` | 404 | | No user with that id |
| `own_admin` | 409 | | Taking away one's own administrator rights |
| `own_account` | 409 | | Deleting one's own account |
| `bad_username` | 400 | | A username that is not 3 to 32 letters (`a` to `z`) and digits |
| `bad_display_name` | 400 | | A name that is empty or over 64 characters |
| `bad_password` | 400 | | A new password under 8 or over 256 characters |
| `bad_setting` | 400 | `field` | A setting that is not one of its choices, or a malformed size or language |
| `bad_host` | 400 | `host` | A name in `allowed_hosts` that is not a host name |
| `bad_library` | 400 | `field`, `library` | A library of an unknown kind, too many libraries, or too many folders in one |
| `bad_library_folder` | 400 | `field`, `library` | A library's folder that is not an absolute path |
| `library_name` | 400 | `field`, `library` | A library with no name, or a name over 60 characters |
| `library_twice` | 400 | `field`, `library` | Two libraries with the same name |
| `library_no_folder` | 400 | `field`, `library` | A library with no folder |
| `folder_outside_media` | 400 | `folder`, `root` (and `library` from `PUT /api/settings`) | A folder that is not inside the media root |
| `folder_not_found` | 404 | `folder` | `GET /api/folders` for a folder that does not exist |
| `no_such_backup` | 404 | | No backup with that name |
| `bad_log` | 400 | | `GET /api/logs` with another source or level |
| `player_log_unavailable` | 502 | `reason` | The player's log cannot be read |
| `not_a_backup` | 400 | | A restore of a file that is not a StreamISO database, or a damaged one |
| `newer_backup` | 400 | | A restore of a database from a newer StreamISO |
| `restoring` | 409 | | A backup is already being restored |
| `backup_too_large` | 413 | | A database to restore over 4 GiB |
| `upload_incomplete` | 400 | | The file to restore did not arrive whole |
| `jellyfin_unreachable` | 502 | | The Jellyfin server did not answer (a login with a Jellyfin account, or its test) |
| `jellyfin_account` | 409 | | A Jellyfin account's password, which is changed in Jellyfin |
| `no_such_device` | 404 | | No device or key with that id (or another user's) |
| `bad_key_name` | 400 | | An API key without a name |
| `bad_code` | 404 | | No device is showing that Quick Connect code (or it expired) |
| `no_such_request` | 404 | | The Quick Connect request expired, or its token was given already |
| `quick_connect_busy` | 429 | | Too many devices wait for Quick Connect |
| `no_such_session` | 404 | | No player session with that id |

## The playback flow

1. `GET /api/discs` to list the library.
2. `POST /api/play/<id>` to open a disc; the answer's `session` is the session it plays in (below: `<s>`). The state file changes, and the player container starts VLC with the
   disc **paused**, so nothing is lost while the client connects.
3. `GET /api/sessions/<s>` to learn the video stream URL (`player.url`; for audio CDs, the track list too).
4. Show the stream (an `<iframe>` with that URL, see [The video stream](#the-video-stream)).
5. Once the video is connected, send `{"action": "resume_apply"}` if the disc has something to resume, then
   `{"action": "start"}`. Both are safe to send more than once.
6. Poll `GET /api/sessions/<s>/status` about once per second for the position, and send commands to
   `POST /api/sessions/<s>/command`.
7. `POST /api/sessions/<s>/stop` when leaving the player (this closes VLC and clears the screen).

## Library

### `GET /api/discs`

```json
{
  "discs": [ { "...": "see below" } ],
  "genres": ["Animation", "Comedy"],
  "genre_aliases": { "Documentary": "Documentário" },
  "folders": ["/media/Movies", "/media/Music"],
  "libraries": [{ "name": "Movies", "kind": "video", "icon": "" }, { "name": "Music", "kind": "music", "icon": "headphones" }],
  "tmdb": true,
  "musicbrainz": true,
  "playing": "3dca5f54c298",
  "because": [{ "from": "3dca5f54c298", "discs": ["9a1b2c3d4e5f", "0f1e2d3c4b5a"] }],
  "media_token": "1.1798113020.Xc3..."
}
```

`folders` are the libraries' folders, empty while there is no library. `libraries` are the libraries in the order of
the settings (the web page shows a tab for each, after the favorites). `tmdb` and `musicbrainz` tell whether "Search as" can search for DVDs (a TMDB key is set) and for CDs (a contact for MusicBrainz is set). `playing` is the id of the disc that is open right now, or `null`. `media_token` goes in the covers' and the plain
video's URLs (see [Apps](#apps)). `because` are the user's "Because you watched" rows (see the README), the disc
played last first: the disc played and the ids of the discs it recommends, best first. Empty when there is none.

A disc's `genres` (and `auto.genres`) are tags in the TMDB language: a genre in English (typed in the editor, or one TMDB
does not translate, such as its series genre "Kids") is named in that language, TMDB's series genres that join two
("Sci-Fi & Fantasy") are split in two, and each tag appears once. `custom.genres` stays as it was typed. `genres` at
the top lists every tag in use. `genre_aliases` maps every English genre name the server knows to its tag, so a client
can name its own English genres (such as the editor's suggestions) the same way. With the TMDB language set to `en-US`,
it is empty.

A disc:

| Field | Meaning |
|---|---|
| `id` | Stable id (12 hex characters, from the file's path inside the container) |
| `kind` | `"dvd"` or `"cd"` |
| `title`, `year`, `genres`, `synopsis` | Effective values (your edits over the automatic ones) |
| `sort_title` | What the disc sorts by: the sort title set in the editor, or else `title`. `discs` come in this order |
| `artist`, `track_count`, `duration` | Audio CDs only (`duration` in seconds) |
| `watched` | Watched (DVD) or listened (CD) flag |
| `favorite` | One of the user's favorites |
| `libraries` | The names of the libraries whose folders hold the disc (of its kind: video for DVDs and Blu-rays, music for CDs); several when their folders overlap |
| `resume` | `null`, or where it was left: `{ "time": seconds, "pct": 0-100 or null }`. For CDs it also has `track` (1-based) and `track_time` (seconds into that track) |
| `season`, `disc` | Grouping fields: discs with the same series name and season form one season. The user's edits, else what the title, file name or volume label says (`S02 D1`, `Disc 2`), also in `auto.season` / `auto.disc`. `title` then holds the name alone: "Friends S02 D1" comes as "Friends", season 2, disc 1 |
| `tmdb_series` | TMDB id of the TV series the disc was matched to, or `null`. Discs of a season are grouped by it when set, so same-named series (a revival) stay apart |
| `rating` | TMDB rating when known |
| `ratings` | With an OMDb key: `{ "imdb": "8.4", "imdb_votes": "800,000", "rotten_tomatoes": "97%", "metacritic": "84" }` (`""` for each OMDb does not have), or `null` |
| `imdb_id` | The match's IMDb id (`tt0090605`), or `null` |
| `collection` | The collection the disc shows in, `{ "key": "tmdb:1241", "name": "Harry Potter" }`, or `null`: the one named in its edits (key `name:` and the name in lower case), else none when its edits say `no_collection`, else the one TMDB gives its film (with key `name:` too, once it was given another name). The discs with the same key are a collection, shown above the library with its films in the order they came out. `auto.collection` is TMDB's |
| `backdrop`, `logo` | Addresses of the backdrop and logo of the disc's match (`/api/disc/<id>/art/backdrop?v=…`), or `null`. The logo comes from fanart.tv when it has a key and one, else from TMDB; the backdrop from TMDB, else fanart.tv. The logo is in the TMDB language, else English, else without text |
| `trailer` | YouTube key of the match's trailer (an official one in the TMDB language first), or `null` |
| `age_rating` | Age rating in the country of the TMDB language (`pt-BR`: Brazil), else the United States, or `null` |
| `runtime` | Minutes: a film's length, a series' episodes', or `null` |
| `tagline` | The match's tagline, or `""` |
| `label`, `size`, `rel`, `added` | Volume label, bytes, path relative to the media folder, mtime |
| `cover_v` | Cache-busting value for the cover URL |
| `custom_cover` | `true` when the cover was uploaded by hand |
| `cover_fill` | `true` (the default) when the cover fills its space, cropped; `false` when it is shown whole |
| `custom`, `auto` | The raw user edits and the automatic values behind the effective ones |

### `GET /api/cover/<id>`

The cover image (JPEG, PNG or WebP). Without a real cover you get a generated SVG placeholder (square for
CDs). Use `?v=<cover_v>` so a changed cover is not served from the cache. It needs a user who may see the disc:
the browser's cookie, or `&t=<media_token>` in the URL, so `<img>` works from any client.

### `GET /api/disc/<id>`

The disc page: the disc as in `/api/discs`, and for a CD its `tracks` (`[{n, title, artist, start, length}]`).

A DVD or Blu-ray adds `people`, from TMDB's credits: the directors (a film) or creators (a series), then up to 15 of
the cast, as `[{id, name, role, kind, photo}]`. `kind` is `director`, `creator` or `cast` (`role` is the character);
`photo` is `/api/person/<id>/photo`, or `null`.

`credits` lists the data sources whose terms ask to be named where their data shows: `"tvdb"` when the page shows
a series' synopsis, runtime or episodes from TheTVDB (with its logo and a link to thetvdb.com). Empty otherwise.

A DVD or Blu-ray image adds `dvd`, what its IFO files say, or what the player reads of a Blu-ray (absent for an image that cannot be read, or a
Blu-ray not read yet while the player is down):

```json
{ "main": 1, "titles": [ { "n": 1, "duration": 3441.43, "chapters": [0, 363.5, 794.6], "angles": 1,
  "video": { "codec": "MPEG-2", "standard": "NTSC", "aspect": "4:3", "width": 720, "height": 480 },
  "audio": [ { "codec": "AC-3", "channels": 2, "lang": "pt", "kind": "" } ],
  "subtitles": [ { "lang": "pt", "kind": "" } ] } ],
  "episodes": null, "thumbs": { "t1c1": "/api/disc/3dca5f54c298/thumb/t1c1?v=1766660000" }, "thumbs_pending": 0,
  "menu_languages": ["en", "pt"] }
```

`titles` leaves out those that repeat another title's video, which many discs have for their menus. `main` is the longest title (of a Blu-ray, leaving out those in far fewer languages than the others: extras). `n` is the title as the player numbers it, `duration` and `chapters` (where each
starts) are in seconds. `lang` is an ISO 639-1 code, `""` when the disc does not say. An audio `kind` is `""`,
`commentary` or `visually_impaired`; a subtitle `kind` is `""`, `captions`, `forced`, `commentary`, `children`
or `large`. A Blu-ray's tracks add `pid`, their number in the disc's streams, which is their `id` in the status too.

`episodes` is `null` for a film. For a series (matched to a TV series on TMDB) it numbers the titles that look like
episodes, in the order the disc plays them, after the episodes of the season's discs before it. When a season's discs hold more
episodes than TMDB says, and the season before's lack as many, the first ones are that season's and get no number:

```json
{ "list": [ { "title": 2, "episode": 5, "duration": 1320.4, "name": "The One with...", "overview": "..." } ],
  "play_all": 1, "season": [ { "n": 1, "name": "Pilot" } ], "by_hand": false }
```

`play_all` is the title that plays them one after another (0 for none), `season` the season's episodes on TMDB,
and `by_hand` whether the user numbered them (below).

`thumbs` are the stills made so far, by name: every chapter of the main title (`t<title>c<chapter>`), and one from
the middle of each other title of 30 seconds or more in `titles` (`t<title>`). `thumbs_pending` is how many are still to make; opening the page
puts the disc first in the queue (see `GET /api/thumbs`). `menu_languages` are the languages the disc has its menus in.

A DVD or Blu-ray image also adds `langs`, the menu, audio and subtitle languages the user chose for it (`{"menu": "", "audio": "pt",
"subtitles": "off"}`; `""`: none chosen), and `default_langs`, the settings' `dvd_menu_language`, `dvd_audio_language` and `dvd_subtitle_language` that
apply to a language not chosen (`""`: the disc decides). The disc opens with them (see `PUT /api/disc/<id>/langs`).

### `GET /api/person/<id>`

A person's page, `id` being TMDB's. Their details from TMDB in its language (the English biography when there is none),
kept for 30 days, and the discs of the library the user may see that they are in:

```json
{ "id": 1158, "name": "Al Pacino", "biography": "...", "birthday": "1940-04-25", "deathday": null,
  "place_of_birth": "New York, USA", "department": "Acting", "imdb_id": "nm0000199",
  "photo": "/api/person/1158/photo",
  "discs": [ { "id": "3dca5f54c298", "role": "Lt. Vincent Hanna", "kind": "cast" } ] }
```

404 `no_such_person` when TMDB does not know them; 400 `tmdb_not_set` without a TMDB key (and nothing kept).

### `GET /api/person/<id>/photo`

Their photo (632 pixels high), downloaded from TMDB the first time. 404 when they have none.

### `GET /api/artist?name=<name>`

An artist's page, by the name on their CDs (their albums are the CDs whose `artist` is that name, lowered and
with letters and digits only, as the web page lists them). The artist is the one of that name in the credit of an
album of theirs the details found on MusicBrainz, else MusicBrainz's search; then who they are, from MusicBrainz,
and the start of their Wikipedia article (the details' language, else English), kept for 30 days:

```json
{ "name": "Queen", "mbid": "0383dadf-2a4e-4d10-a46a-e9e041da8eb3", "type": "Group", "area": "United Kingdom",
  "begin_area": "London", "begin": "1970-06-27", "end": "", "ended": true, "disambiguation": "UK rock group",
  "genres": ["Rock", "Glam Rock", "Hard Rock"], "about": "Queen are a British rock band...",
  "about_url": "https://en.wikipedia.org/wiki/Queen_(band)", "photo": "/api/artist/0383dadf-2a4e-4d10-a46a-e9e041da8eb3/photo" }
```

`type` is MusicBrainz's (`Person`, `Group`, `Orchestra`, `Choir`, `Character`, `Other`); for a person
`begin` and `end` are their birth and death, for the others their active years. Only `name` is filled (`mbid`
`""`) when MusicBrainz does not know them, or never answered. `400 bad_artist` without a name.

### `GET /api/artist/<mbid>/photo`

Their article's picture (600 pixels wide when it is that wide), downloaded from Wikimedia the first time. 404 when
there is none.

### `GET /api/disc/<id>/lyrics/<n>`

The words of a CD's track (`n` from 1), from LRCLIB: by the track's artist (else the CD's), its title, the album's
shown title and its length (within 2 seconds), else the best of a search by artist and title within 3 seconds, the
timed ones first. Kept (a track with none for 7 days), and asked again when the track's artist or title or the
album's title change:

```json
{ "n": 3, "plain": "Is this the real life?\nIs this just fantasy?...", "instrumental": false, "source": "LRCLIB",
  "synced": [ { "t": 12.5, "text": "Is this the real life?" }, { "t": 15.2, "text": "Is this just fantasy?" } ] }
```

`synced` (seconds from the track's start) is empty when nobody timed them. `404 no_lyrics` when there are none,
`502 lyrics_unavailable` when LRCLIB does not answer and nothing was kept.

### `GET /api/disc/<id>/album`

A CD's album page part: its artists in its MusicBrainz credit (`mbid` `""` for the CD's own artist when the
details found no album), and the start of the album's Wikipedia article (`""` when it has none), kept for 30 days:

```json
{ "artists": [ { "name": "Queen", "mbid": "0383dadf-2a4e-4d10-a46a-e9e041da8eb3" } ],
  "about": "A Night at the Opera is the fourth studio album...", "about_url": "https://en.wikipedia.org/wiki/A_Night_at_the_Opera_(Queen_album)" }
```

### `GET /api/disc/<id>/thumb/<name>`

A chapter's still (JPEG, 320 pixels wide), `name` as in `thumbs` above. 404 when it is not made.

### `GET /api/thumbs`

The progress of the chapters' stills, which the catalog makes in the background, one at a time: after each scan,
for what is missing (a still is never made again).

```json
{ "available": true, "working": true, "done": 12, "total": 40, "disc": "Friends – Season 2, Disc 1" }
```

`available` is false when the catalog's image has no ffmpeg (then no stills are made, and nothing else is given).

### `PUT /api/disc/<id>/episodes`

Editors. Numbers a series disc's titles by hand: `{"titles": {"3": 5, "4": 0}}` makes title 3 episode 5 and title 4
not an episode; `{"titles": {}}` goes back to the automatic numbers. Answers as `GET /api/disc/<id>`. The editor's
`PUT /api/disc/<id>/meta` keeps them.

### `GET /api/disc/<id>/art/<name>`

The disc's `backdrop` (1280 wide) or `logo` (500 wide, PNG with transparency when TMDB has one); `404` when it has
none. Like the cover, it takes the cookie or `?t=<media_token>`.

### Editing

| Call | Body | Effect |
|---|---|---|
| `PUT /api/disc/<id>/meta` | `{title, sort_title, year, genres[], synopsis, season, disc, watched, cover_fill, collection, no_collection}` | Replaces all edits. Empty fields fall back to the automatic value; `cover_fill` is `true` unless sent as `false`; `collection` names the disc's collection (at most 100 characters) and `no_collection: true` puts it in none, not even TMDB's. `400` on invalid values |
| `POST /api/collection` | `{"name": "Dinosaurs", "discs": ["<id>", …]}` | Makes a collection of those discs (two at least; DVDs, Blu-rays and CDs alike), which leave the ones they were in. Answers `{"key"}`. `400 collection_name_missing`, `400 collection_too_small`, `409 collection_exists` |
| `DELETE /api/collection/<key>` | none | Undoes a collection; its discs stay in the library. The films TMDB puts in it are in none from then on, the others go back to TMDB's collections; the discs the user cannot see stay in it. `404 no_such_collection` |
| `PUT /api/collection/<key>` | `{"name": "Dinosaurs", "discs": ["<id>", …]}` or `{"reset": true}` | Names a collection (its `key`, URL-encoded) and says which discs it holds: those left out leave it, others join it (DVDs, Blu-rays and CDs alike), and the ones the user cannot see stay as they are. The name is kept for TMDB's collection too, so a film of it added later joins. `reset` leaves its discs in the collections TMDB gives them. Answers `{"key"}`, the collection's key from now on (`""` when it is no more). `400 collection_name_missing`, `404 no_such_collection` |
| `POST /api/disc/<id>/watched` | `{"watched": true}` | Sets or clears the watched/listened flag |
| `POST /api/disc/<id>/favorite` | `{"favorite": true}` | Makes the disc one of the user's favorites, or not |
| `PUT /api/disc/<id>/langs` | `{"menu": "en", "audio": "pt", "subtitles": "off"}` | A DVD or a Blu-ray (else `400 not_a_dvd`). The menu, audio and subtitle languages the disc opens with for the user: a two- or three-letter code, `""` for the settings' (`dvd_menu_language`, `dvd_audio_language`, `dvd_subtitle_language`), or `"off"` for no subtitles; `400 bad_setting` otherwise. Choosing an audio or subtitle track while the disc plays (the `audio` and `subtitle` commands) keeps its language here too, for the user who opened it. Returns what was kept |
| `POST /api/disc/<id>/resume/clear` | none | Forgets where the disc was left (`resume` becomes `null`), so it leaves "Continue watching" and starts over |
| `GET /api/disc/<id>/matches?query=` | none | "Search as": what TMDB (DVD, needs a TMDB key) or MusicBrainz (CD, needs a contact for MusicBrainz) finds for `query` (by default, what the disc is searched as), for the user to pick one; nothing changes. `{query, matches[], thumb_url}`: a DVD's matches are `{tmdb_kind, tmdb_id, title, year, poster_path, overview}`, with `season` and `disc` when `query` says them ("Simpsons season 6 disc 2": the season comes first, with its own year, poster and overview; a year may be said too) (images: `thumb_url` + `poster_path`), a CD's `{mbid, title, artist, year, thumb}` (`thumb`: a small cover on the Cover Art Archive, which may have none) |
| `POST /api/disc/<id>/match` | `{"tmdb_kind": "movie", "tmdb_id": 597}` (DVD) or `{"mbid": "..."}` (CD), and `"cover": false` to keep the cover; `"season"` and `"disc"` (DVD) as the match had them | Makes that match the disc's details: its title, year, genres and synopsis replace the edits of those four fields (the sort title and cover setting stay, and the season and disc unless given). Unless `cover` is `false`, its poster or album cover becomes the cover, in place of an uploaded one. Background lookups never search again for a match picked this way. Returns `{cover, disc}`, `cover` telling whether a cover came with it |
| `GET /api/disc/<id>/posters?query=` | none | DVD, needs a TMDB key. The posters to choose from: `{query, current, matches[], thumb_url, covered}`. `current` is the matched film or series `{tmdb_kind, tmdb_id, title, year, season, poster_path, posters[]}` (or `null`), `matches` the titles the search finds `{tmdb_kind, tmdb_id, title, year, poster_path}`. `query` defaults to what the disc is searched as. Image URLs are `thumb_url` + a poster path. `covered` is true when an uploaded cover or an image next to the ISO is shown instead. Posters in every language are listed, those in the TMDB language first. With `?tmdb_kind=movie&tmdb_id=597` instead, only that title's posters: `{posters[], thumb_url}` |
| `POST /api/disc/<id>/poster` | `{"poster_path": "/abc.jpg", "tmdb_kind": "movie", "tmdb_id": 597}` | Uses that TMDB poster as the cover. A title other than the matched one becomes the match, with its details. Returns `{disc, covered}` |
| `POST /api/disc/<id>/cover` | multipart form, file field `cover` (JPG, PNG, WebP, up to 8 MB) | Sets a custom cover |
| `DELETE /api/disc/<id>/cover` | none | Removes the custom cover |
| `POST /api/rescan` | none | Rescans the media folders, unless a scan ended less than 5 seconds ago. Returns `{count}` |

## Sessions

A **session** is a disc playing on the player, with who opened it and who is watching. The player plays a disc in
each of its sessions at once, each with its own libVLC and encoder: `"1"`, `"2"`... (the settings'
`player_sessions`, 2 unless changed), always there (with `disc: null` while nothing is open). With fewer in the
settings, a session past them that plays a disc stays listed until it is stopped. Another id answers
`404 no_such_session`. A client plays a disc with `POST /api/play/<disc>`, which picks the session, and then uses
the one it names.

| Route | What it does |
|---|---|
| `POST /api/play/<disc>` | Opens a disc in the session it picks (below) |
| `GET /api/sessions` | `{"sessions": [...]}` (below) |
| `GET /api/sessions/<id>` | One session, with `player`: what is open, as [below](#get-apisessionsid) |
| `POST /api/sessions/<id>/play/<disc>` | Opens a disc in it (below) |
| `GET /api/sessions/<id>/status` | The player's state (below); asking counts as watching, except with `?remote=1` (a remote control, below) |
| `POST /api/sessions/<id>/command` | A player command (below) |
| `POST /api/sessions/<id>/stop` | Closes the disc |
| `POST /api/sessions/<id>/hls` | Starts the plain video (below) |
| `GET /api/sessions/<id>/hls/<file>` | The plain video's files (below) |
| `GET /api/sessions/<id>/group` | Who watches it, who may control it, and its chat ([Watching together](#watching-together)); asking counts as watching, except with `remote=1` |
| `POST /api/sessions/<id>/chat` | A chat message or a reaction |
| `PUT /api/sessions/<id>/together` | Watching together on or off |
| `PUT /api/sessions/<id>/control` | Who may control it |

A session:

```json
{
  "id": "1",
  "disc": {"id": "3dca5f54c298", "title": "Heat", "kind": "dvd"},
  "opened_by": {"user": {"id": 1, "name": "Ana"}, "at": 1798112825},
  "viewers": [
    {"user": {"id": 2, "name": "Bia"}, "device": {"id": 9, "kind": "app", "name": "Living room TV", "agent": "..."}, "since": 1798112827}
  ],
  "together": false,
  "busy": true
}
```

`opened_by` is who last opened the disc (`null` after the server restarts, until a disc is opened again).
`viewers` are the logins that asked for the status in the last 15 seconds, first come first; `device` is the
login (as in the [list of devices](#accounts)), `null` for a media token. `together` is whether watching together
is on ([Watching together](#watching-together)).

A disc nobody watches for 5 minutes is closed, as `stop` does: nobody asks for its status, no viewer is connected to
its stream (one whose page is in the background is) and no TV fetches its plain video. Where it was left is kept.

A session playing a disc the user may not see answers `404 no_such_session` to everything but `play` and `stop`. In the
list it is only `busy` (a disc is open), with no `disc`, `opened_by` or `viewers`. So is a session someone else opened,
until they turn [watching together](#watching-together) on; one nobody is known to have opened shows to who watches it.
An administrator lists what everyone plays with `GET /api/sessions?all=1`.

## Playing

### `POST /api/play/<disc>`, `POST /api/sessions/<id>/play/<disc>`

`POST /api/play/<disc>` picks the session: the one the same login opened a disc in that is still open (the next
episode replaces the one playing), else the first idle one. With every session playing something it answers
`409 no_free_session`: a disc has to be stopped first. `POST /api/sessions/<id>/play/<disc>` opens the disc in
that session, whatever plays in it.

Body (optional): `{"resume": true}` to continue where it was left (5 seconds earlier). Without it, the disc
starts over and any saved position is cleared.

A DVD or Blu-ray image can open at a title, and a chapter of it, instead: `{"title": 2}` or `{"title": 1, "chapter": 3}`
(both from 1, as in `GET /api/disc/<id>`; `resume` is then ignored). A title or chapter the disc does not have, or
a CD, answers 400 `no_such_title`. A Blu-ray opened at a title, or resumed, plays without its menus.

`{"together": true}` (with any of the above) opens the disc with watching together on (below), as
`PUT /api/sessions/<id>/together` would right after; the answer then also has `"together": true`.

```json
{ "session": "1", "player_url": "/player?session=1", "title": "Disc title", "kind": "dvd", "format": null }
```

`session` is the session it plays in: the routes of `/api/sessions/<id>` drive it from then on. `player_url` is
the built-in web player page; another client can ignore it.

`format` is `"bluray"` for a Blu-ray image, else `null`. A Blu-ray's `kind` is `"dvd"`: it plays the same way, with
its menus, unless it is opened at a title or resumed. Its position is kept only then. The `menu` command opens the disc's pop-up menu, and `return`
answers 400.

### `GET /api/sessions/<id>`

The session (above), and in `player` what is open now:

```json
{
  "url": "http://192.168.0.10:8081/1/?usr=tv&pwd=streamiso&cast=1",
  "title": "Disc title",
  "id": "3dca5f54c298",
  "kind": "dvd",
  "format": null,
  "resume": true,
  "resume_at": 2535
}
```

With a disc open it also has what a splash screen shows while the disc opens: `name` (the title, your edits over
the automatic one), `year`, `season` and `disc` (the grouping fields, as in the library), `cover`
(`/api/cover/<id>?v=<n>`) and `cover_fill` (the cover fills its frame). Audio CDs add `artist` and `tracks`
(`[{n, title, artist, start, length}]`, seconds). Nothing open: `title` and `id` are `null`.

`url` is built from the `Host` the request used, so ask the server by the same address the video will be
reached at (or set the settings' `player_url`). It contains a token that opens
this session's stream for 12 hours (with a player from before the tokens, its viewer password); it is meant for the
viewer. A stream page that opened longer ago needs a new `url`.

With the settings' `public_url`, `public_url` is here too: the address to use in a link that invites others to the session
(`<public_url>/player?session=<id>`).

### `GET /api/sessions/<id>/status`

Poll it about once a second. VLC takes a few seconds to start after `play`, during which you get
`{"state": "offline"}`. With nothing open: `{"state": "idle"}`.

Asking counts the user as watching the session (its `viewers`). A remote control, which drives a session shown
elsewhere (the web page's phone remote, `/player?session=<id>&remote=1`), asks with `?remote=1` and is not counted.

DVD:

```json
{
  "state": "playing",
  "time": 312, "length": 6300,
  "volume": 80,
  "chapter": 4, "title": 1,
  "audio": [ { "id": 1, "name": "English" } ],
  "subtitles": [ { "id": -1, "name": "Disable" }, { "id": 2, "name": "English" } ],
  "rate": 100,
  "disc": "3f9a1c07d2e4"
}
```

`rate` is the playback speed in percent (100 is normal; absent for a CD). `disc` is the disc open (every kind): when
it changes, the next disc opened by itself (the settings' `autoplay_next`), and a page shows it after reloading.

`state` is VLC's own: `playing`, `paused`, `stopped`, `idle`, and so on. The subtitle entry with id `-1` means
"off".

A Blu-ray adds `menus`, empty when it plays without them (`menu` then answers `400 unknown_menu`), else `title` (its Top menu) and `popup` (its pop-up menu), for the `menu` command; its program
draws every other menu itself. A DVD has none: the `menu` command opens its main menu. The other menus a DVD's IFO
files list (Root, Chapters, Audio...) are programs of the disc that may jump anywhere, so they are not offered.

Audio CD (one continuous stream split into tracks):

```json
{ "state": "playing", "kind": "cd", "volume": 80, "track": 2, "tracks": 18,
  "time": 41, "length": 127, "abs": 603 }
```

`track` is a zero-based index, `time` and `length` are relative to that track, `abs` is the position in the
whole disc.

A DVD title whose opening or end credits the `segments` task found, or a Blu-ray's played without its menus, adds `skip`:

```json
"skip": { "intro": [0, 81.1], "credits": 1306.6, "next": 3 }
```

`intro` is where the opening starts and ends, `credits` where the end credits start (seconds), each left out when
not found; `next` is the title of the next episode on the disc, 0 for none. A player offers **Skip opening** while
the time is inside `intro` and **Skip credits** (or **Next episode** when `next` is not 0) from `credits` on, and
sends the `skip` command.

While a playlist plays (see [Playlists](#playlists)), every kind adds `playlist`: its `id` and `name`, the item
playing (`index` in what plays, `pos` in the playlist, both from 0) and `count`, how many items it plays. A mix or
a radio of the CDs (`POST /api/mix/play`) plays as a playlist whose `id` is 0, with `mix`: `{by, value, radio}`.

Reading the status also saves the resume position for the disc, so a client that polls is what makes "continue
where you stopped" work.

### `POST /api/sessions/<id>/command`

Body: `{"action": "...", "value": ...}`. Returns `{"ok": true}`, or `{"error": "..."}` with `400` (bad input),
`409` (nothing is playing) or `503` (VLC is not ready yet, try again).

| `action` | `value` | Effect |
|---|---|---|
| `resume_apply` | none | Jump to the saved position, or the title and chapter asked for (once). Send before `start` |
| `start` | none | Start a disc that was opened paused (once); a jump not made yet is made first |
| `toggle` | none | Pause or play |
| `play`, `pause` | none | Play or pause, and nothing when it already does |
| `seek` | seconds, 0-86400 | Seek. For CDs the seconds count from the start of the current track |
| `chapter_next`, `chapter_prev` | none | DVD chapters. For CDs these mean next and previous track (previous restarts the track when it is past 3 seconds) |
| `track_next`, `track_prev` | none | CD only, same as above |
| `track` | zero-based index | CD only: play that track |
| `volume` | 0-100 | The volume of the session, for everyone who receives it. `409 volume_per_device` while [watching together](#watching-together) |
| `rate` | 50-200 | Playback speed, in percent of the normal one; the sound is stretched to it, keeping its pitch. Back to 100 with the next disc |
| `audio` | id from `status.audio` | DVD audio track |
| `subtitle` | id from `status.subtitles`, `-1` to hide | DVD subtitles |
| `menu` | none, or an id from `status.menus` | That menu. None is a DVD's main menu (`title` too; any other id: `400 unknown_menu`), and a Blu-ray's pop-up menu |
| `return` | none | DVD: the menu of what is playing (the Root menu of its title set), as the Menu key of a DVD remote. The disc decides which menu: often the one the film or extra was started from |
| `nav` | `up`, `down`, `left`, `right`, `activate` | Move in a DVD menu (VLC remote interface). Useful when the video has no keyboard focus |
| `skip` | `intro`, `credits` | Skip the opening (to its end, or the chapter it ends at) or the end credits (to the next episode, else the end of the title), as `status.skip` says. `409 nothing_to_skip` when the title has none |
| `playlist_next`, `playlist_prev` | none | The next or previous item of the playlist playing. `409`: `no_playlist`, `playlist_edge` (none there), `playlist_busy` (moving to another one) |

### `POST /api/sessions/<id>/stop`

Closes the disc and clears the screen, and stops the plain video if it runs. Returns `{"ok": true}`.

### `POST /api/sessions/<id>/hls`

Plain video for a client whose WebRTC cannot connect to the player (see [Plain video](#plain-video-hls) below). Starts it,
or keeps it if it runs, and answers once two segments are ready, usually in about 5 seconds:

```json
{ "url": "/api/sessions/1/hls/index.m3u8?t=1.1798113020.Xc3..." }
```

`501` when the server is not set up for it, `502` when the player refused, `504` when no segment came in 10 seconds.

### `GET /api/sessions/<id>/hls/<file>`

The plain video's playlist (`index.m3u8`) and its segments (`seg00042.ts`). Each request counts as watching: once no
file has been fetched for 30 seconds, the server stops the plain video. Like the covers, they need the cookie or a
media token (`?t=`); a playlist asked with one names its segments with it.

## Playlists

A user's own lists of things to play one after the other, from any disc: whole discs, DVD titles (an episode, an
extra), a title from one of its chapters, CD tracks. Nobody else sees them, not even an administrator: someone else's
playlist answers `404 no_such_playlist`. Up to 200 playlists of 500 items each; a name has 1 to 100 characters.

An item is `{"disc": "<id>", "title": n, "chapter": n, "track": n}`, the numbers left out or 0 when not used:

| Item | Plays |
|---|---|
| `{"disc"}` | The whole disc, as the next disc of a season opens: a DVD from its first episode or its film, to its end |
| `{"disc", "title"}` | A DVD's title (from 1), to its end |
| `{"disc", "title", "chapter"}` | That title from its chapter (from 1), to the title's end |
| `{"disc", "track"}` | A CD's track (from 1), alone |

An item added must name a disc the user sees, and a title, chapter or track it has (`400`: `no_such_disc`,
`no_such_title`, `bad_playlist_item`). A disc that leaves the library stays in the playlist, shown `missing`, and
is left out of what plays.

### `GET /api/playlists`

`{"playlists": [...]}`, the latest changed first, each `{"id", "name", "count", "created", "updated", "covers"}`:
`covers` are up to four of its discs' covers.

### `POST /api/playlists`

Body: `{"name": "...", "items": [...]}` (`items` optional). `201` with the playlist, as `GET` gives it.

### `GET /api/playlists/<id>`

The playlist with its `items`. Each adds what it is: `missing`, and unless missing `disc_title`, `kind`, `format`,
`cover`, `duration` (seconds, for a title or track), `episode` and `name` (an episode's number and name, a track's
name; `null` when unknown).

### `PUT /api/playlists/<id>`

Body: `{"name"?, "items"?}`: renames it, and replaces its items (how a page reorders or removes them; an item it
had stays even while its disc is missing). Answers the playlist.

### `POST /api/playlists/<id>/items`

Body: an item. Adds it at the end; answers the playlist.

### `DELETE /api/playlists/<id>`

Deletes it. `{"ok": true}`.

### `POST /api/playlists/<id>/play`

Body: `{"from": n}` (optional: the item to start at, from 0) and `{"together": true}` as for `play`. Plays the
playlist in the session the login gets, as `POST /api/play/<disc>` does, and answers as it does, with `playlist` as
the status gives it. The first item opens paused, for the page to start it; each next one plays by itself: in the
same disc the player jumps to it, another disc opens in its place (the status's `disc` changes). After the last item
the disc stays where it is. Playing a disc by hand, or stopping, ends the playlist. `409 playlist_empty` when
nothing in it can be played, `400 no_such_item` for a `from` past its end.

### `POST /api/mix/play`

Body: `{"by": "artist"|"genre"|"year"|"all", "value": "...", "radio": false, "together": false}`. Plays CD tracks
of the library the user may see, as a playlist (above), named in the user's language ("Mix: Queen", "Rádio: Anos
1990"):

- `artist`: the CDs whose artist is `value` (compared as the artist page does), and the tracks of other CDs that
  name them as the track's artist; `genre`: the CDs with that genre tag, as the library shows it; `year`: a year
  (`"1997"`) or a decade (`"1990s"`); `all`: every CD.
- A mix (`radio` false) plays those tracks shuffled. A radio plays two of them, then one of another CD that shares
  their genres, and so on: a CD is the likelier the more genres it shares (and, for an artist, the genres MusicBrainz
  gives them, once their page was opened), and half as likely ten years away.

At most 150 tracks. `400 bad_mix` for another `by`, a missing value or a year that is not one; `404 empty_mix`
when no CD has it.

## Watching together

Everyone watching a session sees the same picture: a session is one stream, which every browser, TV and phone
receives as it is made. To watch together, open the same session: its player page (`/player?session=<id>`) is the
invitation, for anyone with an account on the server. A TV on the plain video (HLS) is at most about 5 seconds behind:
its list holds only the last 4 seconds.

**On and off.** Watching together is off when a disc opens. Whoever opened it turns it on
(`PUT /together`). After a restart nobody is known to have opened the disc: whoever turns it on is taken as
who did. Off, only they control the session and there is no chat; others may still see the picture.

**Control.** Whoever opened the session's disc always controls it: play another disc in it,
stop it, send it commands (`start` and `resume_apply`, which every page sends when a disc opens, are anyone's).
With watching together on, everyone watching does too by default, administrators
included; whoever opened the disc, and nobody else, can keep
it to themselves, or to the people they name. Anyone else's `POST /api/sessions/<id>/command`, `/stop` and `/play/<disc>`
answer `403 not_in_control` (an administrator's `/stop` always works), and `PUT /control` by anyone but the opener `403 not_session_opener`.

**Volume.** Each device has its own while watching together is on: turning it on sets the session's to 100, and the
`volume` command answers `409 volume_per_device`. A page sets its own with the stream page's `volume` message
([The video stream](#the-video-stream)).

**Chat.** Each session keeps the last 200 messages and reactions in memory. Stopping its disc, someone else
opening another one, or turning watching together off starts the group over (off, everyone controls once it is on,
no messages); the message ids go on.

### `GET /api/sessions/<id>/group?after=<id>`

The session as `GET /api/sessions` lists it, with:

```json
{
  "together": true,
  "control": { "everyone": false, "users": [ { "id": 2, "name": "Bia" } ] },
  "can_control": true,
  "can_set_control": true,
  "can_switch": true,
  "messages": [
    { "id": 41, "user": { "id": 2, "name": "Bia" }, "at": 1798290761, "text": "Olá!", "reaction": null },
    { "id": 42, "user": { "id": 1, "name": "Ana" }, "at": 1798290765, "text": null, "reaction": "🔥" }
  ],
  "last": 42,
  "reactions": ["❤️", "😂", "😮", "😢", "👏", "🔥"]
}
```

`messages` are the ones after `after` (all it keeps without it); poll with the `last` of the previous answer, about
every second. `can_control` is whether the caller controls the session, `can_set_control` whether they decide who does
(`PUT /control`), `can_switch` whether they turn
watching together on and off.

### `PUT /api/sessions/<id>/together`

`{"on": true}` or `{"on": false}`, by whoever opened the disc (else `403 not_session_owner`).
Answers like `GET /group`. `409 nothing_playing` to turn it on with no disc open.

### `POST /api/sessions/<id>/chat`

`{"text": "..."}` (up to 500 characters) or `{"reaction": "🔥"}` (one of `reactions`), from anyone watching.
Answers the message. `409 nothing_playing` with no disc open, `409 together_off` while watching together is off.

### `PUT /api/sessions/<id>/control`

`{"everyone": true}`, or `{"everyone": false, "users": [2, 5]}` (user ids: the opener and the administrators need
not be named). Answers like `GET /group`.

### `GET /healthz`

`{"ok": true, "version": "0.9.6"}` for health checks.

## The video stream

The picture and sound are not part of this API. They are a WebRTC stream served by the player container. Show
them with an `<iframe src="<player.url of GET /api/sessions/<id>>">`: the URL opens the player's stream page
([`www/index.html`](https://github.com/getstreamiso/streamiso-player/blob/master/www/index.html) of streamiso-player, plain ES5 for old TV browsers), which holds nothing but the
picture. It sends its offer to the player in one request (`POST /api/webrtc/offer` on the player's port, with the
password from the URL) and gets the answer back.

The stream page talks to the page that embeds it with `postMessage`. Every message has `streamiso: true`:

| From the stream page | Meaning |
|---|---|
| `{type: "video-ready"}` | The first video data arrived. Hide your loading cover |
| `{type: "audio-state", ok: boolean}` | `ok` is `true` when the stream is audible. When it stays `false` the browser blocked autoplay with sound and needs a tap |
| `{type: "activity"}` | The pointer or touch moved over the video (StreamISO uses it to keep an open control bar from collapsing) |
| `{type: "key", action: "..."}` | A remote-control key: `toggle`, `forward`, `rewind`, `next`, `prev`, `stop`, `back`, or `nav-up`, `nav-down`, `nav-left`, `nav-right`, `nav-activate` (the last five only while the stream page's data channel to the player is not open; otherwise the arrows and Enter go straight to the disc menu). Space is reported as `toggle` |

| To the stream page | Meaning |
|---|---|
| `{streamiso: true, type: "start"}` | Send it from a real user gesture (a tap or key press). The stream page focuses the video and unmutes. This is what makes the DVD menu answer to the keyboard without clicking the picture first |
| `{streamiso: true, type: "control", allowed: boolean}` | Whether the viewer controls the session ([Watching together](#watching-together)). With `false`, the stream page reports the arrows and Enter as `key` messages instead of sending them to the disc menu, so the page sends them to the catalog, which refuses them (`403 not_in_control`) |
| `{streamiso: true, type: "volume", value: 0-100}` | This viewer's own volume, on top of the session's. iPhones and iPads only tell 0 (silent) from the rest: their volume is the device's |

When the browser blocks sound, the stream page shows a play button; any click, tap or key on the page turns the sound
on. Clicks on the picture do not reach the disc menu. Drive everything else through `POST /api/sessions/<id>/command`.

### DLNA

A UPnP media server (DLNA's DMS) for the TVs' own players, under `/dlna/`. These addresses have no login: they
answer only addresses of a home network (private, loopback, link-local, Tailscale's), asked by the server's IP
address (as SSDP gives it) and not through a reverse proxy (no `X-Forwarded-*`, `X-Real-IP` or `Forwarded`
header; `403` otherwise), and only
while `dlna_user` names an account (`404` otherwise). They show the library as that account sees it.

| Address | What it is |
|---|---|
| `GET /dlna/device.xml` | The device's description: a `MediaServer:1`, its name (`server_name`), and its UDN `uuid:<made of the server's id>` |
| `GET /dlna/cds.xml`, `GET /dlna/cms.xml` | ContentDirectory's and ConnectionManager's descriptions |
| `POST /dlna/control/cds` | ContentDirectory (SOAP): `Browse` (`BrowseMetadata`, `BrowseDirectChildren` with `StartingIndex` and `RequestedCount`), `GetSystemUpdateID` (changes when the tree does), `GetSearchCapabilities` and `GetSortCapabilities` (none) |
| `POST /dlna/control/cms` | ConnectionManager: `GetProtocolInfo`, `GetCurrentConnectionIDs`, `GetCurrentConnectionInfo` |
| `SUBSCRIBE`, `UNSUBSCRIBE /dlna/event/<cds or cms>` | Accepted (an SID and 30 minutes); no event is ever sent |
| `GET /dlna/cover/<id>` | A disc's cover (`404` without one) |
| `GET`, `HEAD /dlna/play/<id>.ts` | A disc's live stream (below) |

The tree: `0` holds `movies` and `series` (named in the account's language); `movies` the films by their sort
title, `series` a folder per series (`series-tmdb<TMDB id>`, else `series-<its name>`), each with its discs by
season and disc. A disc is `disc-<id>`, an `object.item.videoItem.movie` (a film) or `object.item.videoItem`, with
its title, year, synopsis, cover and one `res`: `http-get:*:video/mp2t:DLNA.ORG_OP=10;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01500000000000000000000000000000`
and the length of what it plays. Audio CDs are not listed.

**The stream.** `HEAD` answers the headers and opens nothing. `GET` opens the disc for the account, in the session it
opened it in if that still plays it, else in a free one (`409 no_free_session` when none is), and plays it with no
menus: where the account left it, else at the DVD title that plays every episode, else at its first episode, else at
its longest title; a Blu-ray at its main title (the player's `menus=off`). The plain video starts, and its segments
are sent one after the other, from the newest but one, as one MPEG-TS (`Transfer-Encoding: chunked`,
`transferMode.dlna.org: Streaming`) until the client goes or the disc stops. `TimeSeekRange.dlna.org: npt=<start>-`
(seconds, or `H:MM:SS`) seeks there first, and is answered with the same header. A client that reads nothing for 3
seconds (paused) pauses the disc; it plays again when the client reads again. The session closes 90 seconds after
the last stream of it ended, if it still plays that disc for DLNA.

**SSDP.** The catalog answers `M-SEARCH` on `239.255.255.250:1900` (for `ssdp:all`, `upnp:rootdevice`, its uuid,
`MediaServer:1` and its two services) from home addresses, and sends `NOTIFY ssdp:alive` every minute while DLNA is on
(`ssdp:byebye` when it is turned off). In Docker, the multicast does not reach the catalog: `catalog ssdp` (the
compose file's `dlna` service, on the host's network) does only this, reading the description from `CATALOG_URL`
(`http://127.0.0.1:8080`) every 30 seconds and giving the address `SERVER_IP`:`PUBLIC_PORT`. `DLNA=off` turns the
catalog's own off.

### Plain video (HLS)

Some TVs cannot use the WebRTC stream at all. LG's webOS 3 TVs run apps on Chrome 38, whose WebRTC only has DTLS
1.0, while the player requires DTLS 1.2: the connection fails with "unsupported protocol version". Such a TV can still play
an ordinary video stream with its own player.

For them, the player writes the same picture and sound as HLS segments of one second, in a volume it shares with the
catalog: the very H.264 of the WebRTC stream, and the sound as AAC. It is off until a client asks for it with
`POST /api/sessions/<id>/hls`, and the catalog stops it when the disc is closed or nobody fetches it for 30 seconds.

Give the URL to the TV's `<video>` element. Everything else works as with WebRTC: commands go through
`POST /api/sessions/<id>/command`. The picture arrives about 5 seconds late (measured on a webOS 3 TV, whose player keeps about
2.5 seconds of buffer), so DVD menus answer slowly but films play normally.

