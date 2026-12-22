#!/bin/sh
# Saves the database and the photos in one folder. Usage: deploy/backup.sh [folder]   (KEEP_DAYS=30 by default)
set -eu
umask 077
here=$(cd "$(dirname "$0")" && pwd)
to=${1:-$here/backups}
keep=${KEEP_DAYS:-30}
compose() { docker compose -f "$here/docker-compose.yml" "$@"; }

mkdir -p "$to"
to=$(cd "$to" && pwd)
name=cmms-$(date -u +%Y%m%dT%H%M%SZ)
part=$to/.$name.part
trap 'rm -rf "$part"' EXIT
mkdir "$part"

# Photos are stored before the database mentions them and are never deleted, so the database goes first.
compose exec -T postgres pg_dump -U cmms -Fc cmms >"$part/database.dump"
compose exec -T api tar -C /data/files -cf - . >"$part/files.tar"
compose exec -T postgres pg_restore --list <"$part/database.dump" >/dev/null
tar -tf "$part/files.tar" >/dev/null
(cd "$part" && sha256sum database.dump files.tar >SHA256SUMS)

# Only a complete backup gets its final name, and only then are old ones removed.
mv "$part" "$to/$name"
find "$to" -mindepth 1 -maxdepth 1 -type d -name 'cmms-*Z' -mtime "+$keep" -exec rm -rf {} +
echo "$to/$name"
