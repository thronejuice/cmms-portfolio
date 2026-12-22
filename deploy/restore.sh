#!/bin/sh
# Puts a backup back. Everything in the database now is REPLACED. Usage: deploy/restore.sh <backup folder> --replace
set -eu
here=$(cd "$(dirname "$0")" && pwd)
if [ $# -ne 2 ] || [ "$2" != --replace ]; then
	echo "usage: $0 <backup folder> --replace" >&2
	echo "--replace confirms that the current data may be lost" >&2
	exit 2
fi
from=$(cd "$1" && pwd)
compose() { docker compose -f "$here/docker-compose.yml" "$@"; }

(cd "$from" && sha256sum -c SHA256SUMS)
compose up -d --wait postgres
compose stop proxy web api

# Loaded next to the current data first: if that fails, nothing has changed yet.
compose exec -T postgres dropdb -U cmms --if-exists cmms_restore
compose exec -T postgres createdb -U cmms cmms_restore
compose exec -T postgres pg_restore -U cmms -d cmms_restore --no-owner --exit-on-error <"$from/database.dump"
# Photos have random names, so they go in beside the ones already there.
compose run --rm -T --no-deps api tar -C /data/files -xf - <"$from/files.tar"
# Both names change together or not at all.
compose exec -T postgres psql -U cmms -d postgres -q -v ON_ERROR_STOP=1 -1 -c 'ALTER DATABASE cmms RENAME TO cmms_old' -c 'ALTER DATABASE cmms_restore RENAME TO cmms'
compose exec -T postgres dropdb -U cmms --force cmms_old

# Brings a backup of an older version up to date, then opens the doors again.
compose up -d --wait proxy
echo "restored from $from"
