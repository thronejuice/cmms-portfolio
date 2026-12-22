# ติดตั้งใช้งานจริง

ติดตั้งบน Linux เครื่องเดียวด้วย Docker Compose (ไฟล์อยู่ใน [`deploy/`](../deploy)) ผู้ใช้เข้าผ่าน Caddy ทาง HTTPS เท่านั้น ฐานข้อมูล API และเว็บไม่เปิดพอร์ตออกนอกเครื่อง

## 1. ติดตั้ง

ต้องมี Docker พร้อม Compose v2, พอร์ต 80/443 และชื่อโดเมนที่ชี้มาที่เครื่องนี้

```bash
cp deploy/.env.example deploy/.env && chmod 600 deploy/.env
```

ใส่ `SITE_ADDRESS` และ `POSTGRES_PASSWORD` (สร้างด้วย `openssl rand -hex 24`) แล้วเริ่มระบบ

```bash
docker compose -f deploy/docker-compose.yml up -d --build --wait proxy
```

- ชื่อโดเมนที่เข้าถึงจากอินเทอร์เน็ตได้: Caddy ขอและต่ออายุใบรับรองเอง
- ชื่อภายในโรงงาน: เพิ่มบรรทัด `tls internal` ใน `deploy/Caddyfile` และติดตั้งใบรับรองของ Caddy ให้เครื่องลูกข่าย หรือใช้ใบรับรองของบริษัทด้วย `tls <cert> <key>`
- เปลี่ยน `POSTGRES_PASSWORD` หลังเริ่มครั้งแรก ต้องเปลี่ยนในฐานข้อมูลด้วย เพราะ PostgreSQL อ่านค่านี้ตอนสร้างครั้งแรกครั้งเดียว
- ถ้าเครือข่ายใช้ `172.30.77.0/24` อยู่แล้ว ให้เปลี่ยนทั้ง subnet, `ipv4_address` และ `TRUSTED_PROXIES` ให้ตรงกัน

## 2. ข้อมูลตั้งต้น

**ห้ามใช้ `migrate seed`** เพราะเป็นข้อมูลสมมติและรหัสผ่านเดียวกันทุกคน สร้างผู้ดูแลคนแรกแทน ระบบแสดงรหัสชั่วคราวครั้งเดียว

```bash
docker compose -f deploy/docker-compose.yml run --rm migrate migrate admin A0001 "ชื่อผู้ดูแล"
```

เข้าเว็บเพื่อตั้งรหัสผ่านใหม่ก่อน จากนั้นสร้างโรงงาน พื้นที่ ไลน์ และเครื่อง ขั้นนี้ยังไม่มีหน้าจอ ต้องเรียก API (รายละเอียดใน [`openapi.yaml`](../api/openapi/openapi.yaml))

```bash
SITE=https://cmms.example.com
read -rsp "password: " PASSWORD; echo
TOKEN=$(CODE=A0001 PASSWORD="$PASSWORD" python3 -c 'import json,os; print(json.dumps({"employee_code": os.environ["CODE"], "password": os.environ["PASSWORD"]}))' \
  | curl -fsS -c jar.txt "$SITE/api/v1/auth/login" -H 'Content-Type: application/json' -d @- | python3 -c 'import json,sys; print(json.load(sys.stdin)["csrf_token"])')
add() { curl -fsS -b jar.txt "$SITE/api/v1/$1" -H 'Content-Type: application/json' -H "X-CSRF-Token: $TOKEN" -d "$2" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'; }
PLANT=$(add plants '{"code":"PL1","name":"โรงงาน 1"}')
AREA=$(add areas "{\"plant_id\":\"$PLANT\",\"code\":\"A1\",\"name\":\"พื้นที่ 1\"}")
LINE=$(add lines "{\"area_id\":\"$AREA\",\"code\":\"LN01\",\"name\":\"ไลน์ 1\"}")
add assets "{\"line_id\":\"$LINE\",\"name\":\"เครื่องที่ 1\",\"criticality\":\"A\"}"
rm jar.txt
```

ที่เหลือทำบนเว็บ: เพิ่มผู้ใช้พร้อมบทบาทและขอบเขตที่หน้า **ผู้ใช้/บทบาท** และพิมพ์ QR จากหน้าเครื่องแต่ละเครื่อง ค่าเป้าหมาย SLA เริ่มต้นเป็นข้อเสนอ ให้ตกลงกันก่อนแล้วตั้งด้วย `POST /api/v1/sla/versions`

## 3. สำรองและกู้คืน

```bash
deploy/backup.sh /srv/cmms-backups
```

ได้โฟลเดอร์ละหนึ่งชุด มีฐานข้อมูล รูป และ checksum ลบชุดที่เก่ากว่า 30 วัน (`KEEP_DAYS`) เมื่อสำรองสำเร็จเท่านั้น ตั้งเวลาด้วย cron ของผู้ใช้ที่เรียก Docker ได้

```cron
15 1 * * * KEEP_DAYS=30 /opt/cmms/deploy/backup.sh /srv/cmms-backups >>/var/log/cmms-backup.log 2>&1
```

- **คัดลอกไปเครื่องอื่นด้วย** ชุดสำรองบนดิสก์เดียวกันช่วยไม่ได้เมื่อดิสก์เสีย ไฟล์มีข้อมูลพนักงานและไม่ได้เข้ารหัส ต้องจำกัดผู้เข้าถึง
- สำรองวันละครั้งแปลว่าอาจเสียข้อมูลได้ถึงหนึ่งวัน ถ้ารับไม่ได้ให้รันถี่ขึ้น
- เก็บ `deploy/.env` แยกในที่เก็บรหัสผ่าน

กู้คืน (**แทนที่ข้อมูลปัจจุบันทั้งหมด** ระบบหยุดระหว่างทำ)

```bash
deploy/restore.sh /srv/cmms-backups/cmms-20260101T011500Z --replace
```

ข้อมูลเดิมยังอยู่จนกว่าชุดสำรองจะโหลดเข้าฐานชั่วคราวสำเร็จ ถ้าหยุดกลางทาง เปิดระบบเดิมกลับด้วยคำสั่ง `up` ในข้อ 1 CI ซ้อมติดตั้ง สำรอง ลบทิ้ง และกู้คืนทุกครั้งที่ push (`deploy/rehearse.sh`) แต่ควรซ้อมกับชุดสำรองจริงบนเครื่องทดสอบทุกไตรมาส

## 4. อัปเดตและดูแล

```bash
deploy/backup.sh /srv/cmms-backups && git pull --ff-only && docker compose -f deploy/docker-compose.yml up -d --build --pull always --wait proxy
```

Migration รันเองก่อน API เริ่ม ถ้าต้องถอยเวอร์ชัน ให้กลับไปโค้ดเดิมแล้วกู้คืนชุดสำรองก่อนอัปเดต

```bash
docker compose -f deploy/docker-compose.yml logs -f --tail 100 api
```

## 5. ความปลอดภัย: สิ่งที่ตรวจแล้วและที่ยังเหลือ

ผู้พัฒนาตรวจเอง ยังไม่ใช่การทดสอบเจาะระบบโดยคนนอก

| เรื่อง | สิ่งที่มี |
|---|---|
| รหัสผ่านและ session | cookie `HttpOnly` `Secure` `SameSite=Lax`, CSRF token ทุกคำสั่งที่แก้ข้อมูล, จำกัดการเดารหัส, ปิดบัญชีแล้ว session หลุดทันที, บังคับเปลี่ยนรหัสชั่วคราว |
| สิทธิ์ | API ตรวจบทบาทและขอบเขตทุกครั้ง มี test ทุก route × ทุกบทบาท การซ่อนปุ่มบนเว็บเป็นแค่ความสะดวก |
| ที่อยู่ผู้เรียก | API เชื่อ `X-Real-IP` จาก Caddy เท่านั้น และ Caddy เขียนทับค่าที่ผู้ใช้ส่งมา |
| หน้าเว็บ | HTTPS + HSTS, CSP ไม่ให้โหลดหรือส่งข้อมูลไปเว็บอื่น, ห้ามฝังในเว็บอื่น, หลัง login กลับได้เฉพาะหน้าในเว็บนี้ |
| ไฟล์ | ตรวจเนื้อไฟล์จริง จำกัดขนาดและจำนวน ดาวน์โหลดผ่าน API ที่ตรวจขอบเขต |
| dependency | `govulncheck` ใน CI |

ยังเหลือและควรรู้ก่อนใช้จริง

- CSP ยังอนุญาต script ในหน้า (`unsafe-inline`) เพราะ Next.js ฝังไว้ตอน build
- ไม่มี SSO หรือยืนยันตัวตนสองชั้น
- `npm audit` ยังมีรายการที่ต้องอัปเกรดเวอร์ชันหลัก
- แจ้งเตือนมีเฉพาะในแอปขณะเปิดอยู่ ไม่มีอีเมลหรือ LINE
- ยังไม่ได้ทำ UAT และยังไม่ได้ทดสอบโหลดสูง
