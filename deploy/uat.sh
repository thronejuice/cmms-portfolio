#!/bin/sh
# Installs a TEST system with fictional data for docs/UAT.md round 1, and checks that every tester can sign in.
# Usage: deploy/uat.sh <address>          address: what testers type, such as 192.168.1.50 or cmms.internal
#        deploy/uat.sh <address> --wipe   starts again with fresh fictional data
# Running it again changes nothing that is already there.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
env=$here/.env; ca=$here/uat-root-ca.crt
stop() { echo "หยุด: $*" >&2; exit 1; }
say() { printf '\n== %s\n' "$*"; }
compose() { docker compose -f "$here/docker-compose.yml" "$@"; }
setting() { sed -n "s/^$1=//p" "$env" | tail -1; }

address=${1:-}; wipe=${2:-}
[ $# -le 2 ] && { [ -z "$wipe" ] || [ "$wipe" = --wipe ]; } || stop "ใช้แบบนี้: $0 <ที่อยู่> [--wipe]"
case $address in
	'' | -*) stop "ใส่ที่อยู่ที่ผู้ทดสอบจะพิมพ์ เช่น $0 192.168.1.50" ;;
	*[!A-Za-z0-9.-]*) stop "ใส่เฉพาะเลข IP หรือชื่อ ไม่ต้องมี https:// หรือพอร์ต" ;;
esac

say "ตรวจเครื่อง"
for tool in docker curl openssl; do command -v $tool >/dev/null || stop "ไม่มีโปรแกรม $tool"; done
docker info >/dev/null 2>&1 || stop "เรียก Docker ไม่ได้ ตรวจว่า Docker เปิดอยู่ และผู้ใช้นี้มีสิทธิ์ใช้"
docker compose version >/dev/null 2>&1 || stop "ไม่มี Docker Compose v2"
free=$(df -Pk "$here" | awk 'NR==2 { print int($4 / 1048576) }')
[ "$free" -ge 5 ] || stop "ดิสก์เหลือ ${free} GB ต้องมีอย่างน้อย 5 GB"

# A system without UAT_PASSWORD was not made by this script, so it may hold real data.
if [ -f "$env" ]; then
	[ -n "$(setting UAT_PASSWORD)" ] || stop "มี $env อยู่แล้วและไม่ได้สร้างโดยสคริปต์นี้ อาจเป็นระบบจริง ใช้เครื่องอื่นสำหรับทดสอบ"
	[ "$(setting SITE_ADDRESS)" = "$address" ] || stop "เครื่องนี้ติดตั้งไว้ด้วยที่อยู่ $(setting SITE_ADDRESS) ถ้าจะเปลี่ยน ให้แก้ SITE_ADDRESS ใน $env ก่อน"
elif docker volume inspect cmms_pgdata >/dev/null 2>&1; then
	stop "มีฐานข้อมูล cmms อยู่บนเครื่องนี้แล้วแต่ไม่มี $env อาจเป็นระบบจริง"
else
	(umask 077; printf 'SITE_ADDRESS=%s\nPOSTGRES_PASSWORD=%s\n# Every test account uses this password. Only deploy/uat.sh writes it.\nUAT_PASSWORD=uat-%s\n' "$address" "$(openssl rand -hex 24)" "$(openssl rand -hex 4)" >"$env")
fi
password=$(setting UAT_PASSWORD)

if [ "$wipe" ]; then
	say "ล้างข้อมูลทดสอบ"
	# The certificate stays, so phones that trust it keep working.
	compose down
	for volume in cmms_pgdata cmms_files; do ! docker volume inspect $volume >/dev/null 2>&1 || docker volume rm $volume >/dev/null; done
fi

say "ติดตั้งและเริ่มระบบ (ครั้งแรกอาจใช้เวลาหลายนาที)"
compose up -d --build --wait proxy
compose run --rm -T -e SEED_PASSWORD="$password" migrate migrate seed

say "ตรวจว่าทุกบัญชีเข้าได้"
port=$(compose port proxy 443 | sed 's/.*://'); site=https://$address; [ "$port" = 443 ] || site=$site:$port
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
# Names that no public authority can vouch for get a certificate from Caddy itself; devices must trust its root first.
if compose exec -T proxy cat /data/caddy/pki/authorities/local/root.crt >"$work/ca" 2>/dev/null; then cp "$work/ca" "$ca"; chmod 644 "$ca"; trust="--cacert $ca"; else rm -f "$ca"; trust=; fi
bad=0
for who in "E1001 พนักงานผลิต" "M2001 ช่างซ่อมบำรุง" "M2002 ช่างซ่อมบำรุง" "M3001 หัวหน้าบำรุง" "P3001 หัวหน้าฝ่ายผลิต" "M4001 ผู้จัดการบำรุง" "A0001 ผู้ดูแลระบบ" "Q5001 ผู้ตรวจสอบ"; do
	# Straight to this machine: whether phones reach it by name is checked on a phone.
	if printf '{"employee_code":"%s","password":"%s"}' "${who%% *}" "$password" |
		curl -fsS $trust --noproxy '*' --connect-to "$address:$port:127.0.0.1:$port" --retry 5 --retry-delay 2 --retry-all-errors --max-time 20 -o /dev/null -H 'Content-Type: application/json' -d @- "$site/api/v1/auth/login" 2>"$work/error"; then echo "  ผ่าน     $who"
	else echo "  ไม่ผ่าน   $who: $(tail -1 "$work/error")"; bad=1; fi
done
[ $bad = 0 ] || stop "บางบัญชีเข้าไม่ได้ ถ้ามีคนเปลี่ยนรหัสผ่านระหว่างทดสอบ ข้อนี้ไม่ใช่ปัญหา ดูเหตุผลอื่นด้วย: docker compose -f deploy/docker-compose.yml logs --tail 50 api proxy"

say "พร้อมทดสอบ"
echo "  เปิด       $site"
echo "  รหัสผ่าน   $password (ใช้กับทุกบัญชี เก็บอยู่ใน $env)"
[ -z "$trust" ] || echo "  ใบรับรอง   ติดตั้ง $ca ในมือถือและคอมพิวเตอร์ของผู้ทดสอบก่อน (docs/UAT.md ข้อ 2.3)"
