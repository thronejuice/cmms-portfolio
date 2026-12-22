# กฎของโปรเจกต์

## ห้ามใช้ `useEffect`

รวมถึง `useLayoutEffect` และ `useInsertionEffect` · ESLint ตรวจให้ (`web/eslint.config.mjs`) และ CI ไม่ผ่านถ้าฝ่าฝืน

| ต้องการ | ใช้ |
|---|---|
| ค่าที่คำนวณจาก state/props | คำนวณตอน render |
| ทำอะไรหลังผู้ใช้กด | ทำใน event handler |
| ล้าง state เมื่อเปลี่ยนรายการ | ใส่ `key` ให้ component |
| โหลดข้อมูล | `useLoad` ที่มีอยู่แล้ว |
| ติดตามสิ่งนอก React เช่น localStorage, ตัวจับเวลา | `useSyncExternalStore` |

ไฟล์เดิมที่ยังใช้อยู่มีรายชื่อยกเว้นใน `web/eslint.config.mjs` ให้ลดลงได้อย่างเดียว ห้ามเพิ่ม
