#!/usr/bin/env bash
# Nightly Postgres backup: pg_dump (custom format) -> private R2 bucket via rclone.
#
# Run on the server from cron, e.g.:
#   15 3 * * * /home/flocc/otta/scripts/backup.sh >> /home/flocc/backup.log 2>&1
#
# Needs: docker compose stack running, rclone remote "r2" in ~/.config/rclone/rclone.conf.
# Restore: pg_restore --clean --if-exists -U postgres -d app_db < file.dump

# -e: stop on any error, -u: error on unset variables,
# -o pipefail: a failed pg_dump inside a pipe fails the whole pipe.
set -euo pipefail

# new files readable only by the owner: the dump holds emails and password hashes
umask 077

# project dir = parent of this script, so it works from cron (which starts in ~)
PROJECT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
REMOTE="r2:otta-backups"

cd "$PROJECT_DIR"

TMP_DIR="$(mktemp -d)"
# always delete the local copy, even if something below fails
trap 'rm -rf "$TMP_DIR"' EXIT

STAMP="$(date -u +%Y-%m-%dT%H%M%SZ)"
FILE="$TMP_DIR/app_db-$STAMP.dump"

# single quotes: $POSTGRES_USER / $POSTGRES_DB expand inside the container,
# where compose already set them, so nothing is hardcoded here
docker compose exec -T postgres \
	sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "$FILE"

# an empty file means the dump went wrong even if no command failed
if [ ! -s "$FILE" ]; then
	echo "$(date -u +%FT%TZ) backup FAILED: empty dump" >&2
	exit 1
fi

rclone copy "$FILE" "$REMOTE/"

echo "$(date -u +%FT%TZ) backup ok: $(basename "$FILE") $(du -h "$FILE" | cut -f1)"
