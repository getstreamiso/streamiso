#!/bin/sh
# Brings the data of StreamISO 0.7, which kept it in JSON files, into the database, for one account:
#   - the discs' edits, from library.json (titles, years, genres... everyone's), without the "series" field
#     0.7 ignored;
#   - the discs marked watched there, and the positions in resume.json, as that account's own.
# A file renamed *.migrated by a development build is read too. The catalog itself never reads these files.
#
# Run it once, after making the account in the setup, with the catalog stopped:
#
#   docker compose stop catalog
#   catalog/tools/import-0.7.sh "<account name>"      # [data folder], ./data by default
#   docker compose start catalog
#
# It needs only Docker: sqlite3 runs in an Alpine container. The JSON files are left as they are. An edit
# already in the database for the same disc is replaced.
set -eu

name=${1:?usage: import-0.7.sh "<account name>" [data folder]}
data=${2:-./data}
[ -f "$data/streamiso.db" ] || { echo "No streamiso.db in $data: start StreamISO and make the account first" >&2; exit 1; }
pick() { for f in "$1" "$1.migrated"; do [ -f "$data/$f" ] && { echo "$f"; return; }; done; echo ""; }
lib=$(pick library.json)
res=$(pick resume.json)
[ -n "$lib$res" ] || { echo "No library.json or resume.json in $data: nothing to import" >&2; exit 1; }
dir=$(cd "$data" && (pwd -W 2>/dev/null || pwd)) # pwd -W: the Windows path, under Git Bash
esc=$(printf %s "$name" | sed "s/'/''/g")         # the name as an SQL string

MSYS_NO_PATHCONV=1 docker run --rm -i -v "$dir:/data" -e NAME_SQL="$esc" -e LIB="$lib" -e RES="$res" alpine:3 sh -s <<'SCRIPT'
set -eu
apk add -q sqlite >/dev/null
db=/data/streamiso.db
id=$(sqlite3 "$db" "SELECT id FROM users WHERE name = '$NAME_SQL'")
[ -n "$id" ] || { echo "There is no account named $NAME_SQL" >&2; exit 1; }
# A missing file reads as an empty object.
libsrc="'{}'"; [ -n "$LIB" ] && libsrc="readfile('/data/$LIB')"
ressrc="'{}'"; [ -n "$RES" ] && ressrc="readfile('/data/$RES')"
sqlite3 -bail "$db" <<SQL
BEGIN;
CREATE TEMP TABLE lib AS SELECT key AS fp, value AS rec FROM json_each($libsrc) WHERE type = 'object';
CREATE TEMP TABLE res AS SELECT key AS fp, value AS rec FROM json_each($ressrc) WHERE type = 'object';
SELECT 'Edits: ' || count(*) FROM lib WHERE json_remove(rec, '\$.watched', '\$.series') != '{}';
SELECT 'Watched: ' || count(*) FROM lib WHERE json_extract(rec, '\$.watched') = 1;
SELECT 'Positions: ' || count(*) FROM res;
INSERT INTO disc_edits (fp, data)
  SELECT fp, json_remove(rec, '\$.watched', '\$.series') FROM lib WHERE json_remove(rec, '\$.watched', '\$.series') != '{}'
  ON CONFLICT (fp) DO UPDATE SET data = excluded.data;
INSERT INTO user_discs (user_id, fp, watched) SELECT $id, fp, 1 FROM lib WHERE json_extract(rec, '\$.watched') = 1
  ON CONFLICT (user_id, fp) DO UPDATE SET watched = 1;
INSERT INTO user_discs (user_id, fp, resume) SELECT $id, fp, rec FROM res WHERE true
  ON CONFLICT (user_id, fp) DO UPDATE SET resume = excluded.resume;
COMMIT;
SQL
echo "Imported for account $id ($LIB $RES)."
SCRIPT
