#!/bin/sh
# Proves on an empty machine that the installation starts, and that a backup brings a job and its photo back after everything is lost.
# It DELETES the installation at the end, so it only runs in CI.
set -eu
[ "${CI:-}" = true ] || { echo "only for CI: this deletes the data" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
cd "$here"
export SITE_ADDRESS=localhost POSTGRES_PASSWORD=$(openssl rand -hex 24)
[ "$(docker compose config --format json | python3 -c 'import json,sys; print(*sorted(p["published"] for p in json.load(sys.stdin)["services"]["proxy"]["ports"]))')" = "443 80" ] || { echo "a server must use ports 80 and 443" >&2; exit 1; }
# Something on the CI machine sometimes holds port 443, so Docker picks free ports here. They change at every start.
export HTTP_PORT=0 HTTPS_PORT=0
site() { echo "https://localhost:$(docker compose port proxy 443 | sed 's/.*://')"; }
work=$(mktemp -d)
trap 'code=$?; [ $code = 0 ] || docker compose logs --tail 50; docker compose down -v >/dev/null 2>&1; exit $code' EXIT
# The certificate of `localhost` comes from Caddy itself.
api() { curl -4fsSk --retry 5 --retry-connrefused -b "$work/jar" -c "$work/jar" "$@"; }
json() { python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }
login() { api "$(site)/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"employee_code":"E1001","password":"rehearsal-only"}' | json '["csrf_token"]'; }

docker compose up -d --build --wait proxy
# A server without internet access must still start.
! docker compose logs web | grep -i 'installing' || { echo "the web app downloads packages when it starts" >&2; exit 1; }
docker compose run --rm -T -e SEED_PASSWORD=rehearsal-only migrate migrate seed
curl -4fsSk "$(site)/login" -o /dev/null -D - | grep -i '^content-security-policy'

token=$(login)
asset=$(api "$(site)/api/v1/assets" | json '["items"][0]["id"]')
job=$(api "$(site)/api/v1/breakdowns" -H 'Content-Type: application/json' -H "X-CSRF-Token: $token" -H "Idempotency-Key: $(cat /proc/sys/kernel/random/uuid)" \
	-d "{\"asset_id\":\"$asset\",\"symptom\":\"rehearsal\",\"machine_condition\":\"stopped\",\"safety_risk\":false,\"happened_at\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"}" | json '["id"]')
echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d >"$work/photo.png"
photo=$(api "$(site)/api/v1/work-orders/$job/attachments" -H "X-CSRF-Token: $token" -F kind=before -F "file=@$work/photo.png" | json '["id"]')

backup=$(./backup.sh "$work/backups")
docker compose down -v
docker compose up -d --wait proxy
! login 2>/dev/null || { echo "the data was not gone" >&2; exit 1; }
./restore.sh "$backup" --replace

login >/dev/null
[ "$(api "$(site)/api/v1/work-orders/$job" | json '["symptom"]')" = rehearsal ]
api "$(site)/api/v1/attachments/$photo" | cmp - "$work/photo.png"
echo "backup and restore work"
