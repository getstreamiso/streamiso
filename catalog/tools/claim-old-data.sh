#!/bin/sh
# Gives one account the watched marks and saved positions that StreamISO kept before it had accounts (0.7):
# the positions in the "resume" table, and "watched" in each disc's edits. The catalog itself never does this:
# a new account starts with nothing. Run it once, after making the account, with the catalog stopped:
#
#   docker compose stop catalog
#   catalog/tools/claim-old-data.sh "<account name>"      # [data folder], ./data by default
#   docker compose start catalog
#
# It needs only Docker: sqlite3 runs in an Alpine container. Make a copy of data/streamiso.db first if you want
# to be able to go back.
set -eu

name=${1:?usage: claim-old-data.sh "<account name>" [data folder]}
dir=$(cd "${2:-./data}" && (pwd -W 2>/dev/null || pwd)) # pwd -W: the Windows path, under Git Bash
[ -f "${2:-./data}/streamiso.db" ] || { echo "No streamiso.db in ${2:-./data}" >&2; exit 1; }
esc=$(printf %s "$name" | sed "s/'/''/g") # the name as an SQL string

MSYS_NO_PATHCONV=1 docker run --rm -i -v "$dir:/data" -e NAME_SQL="$esc" alpine:3 sh -s <<'EOF'
set -eu
apk add -q sqlite >/dev/null
db=/data/streamiso.db
id=$(sqlite3 "$db" "SELECT id FROM users WHERE name = '$NAME_SQL'")
[ -n "$id" ] || { echo "There is no account named $NAME_SQL" >&2; exit 1; }
sqlite3 -bail "$db" <<SQL
BEGIN;
SELECT 'Positions given: ' || count(*) FROM resume;
SELECT 'Watched marks given: ' || count(*) FROM disc_edits
  WHERE json_valid(data) AND json_extract(data, '\$.watched') = 1;
INSERT INTO user_discs (user_id, fp, resume) SELECT $id, fp, data FROM resume WHERE true
  ON CONFLICT (user_id, fp) DO UPDATE SET resume = excluded.resume;
INSERT INTO user_discs (user_id, fp, watched) SELECT $id, fp, 1 FROM disc_edits
  WHERE json_valid(data) AND json_extract(data, '\$.watched') = 1
  ON CONFLICT (user_id, fp) DO UPDATE SET watched = 1;
UPDATE disc_edits SET data = json_remove(data, '\$.watched')
  WHERE json_valid(data) AND json_type(data, '\$.watched') IS NOT NULL;
DELETE FROM disc_edits WHERE data = '{}';
DELETE FROM resume;
COMMIT;
SQL
echo "Done: they belong to account $id now."
EOF
