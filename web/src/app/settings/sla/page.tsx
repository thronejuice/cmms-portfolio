"use client";
import { SLA_HEAD, SlaAdmin } from "@/components/SlaAdmin";
import { Card, PageHeader, Table } from "@/components/ui";
import { ESCALATION_BREACH_TO, SLA_DEFAULTS, fmtMin } from "@/lib/sla";
import { HTTP } from "@/lib/mode";

const Defaults = () => (<><PageHeader title="ตั้งค่า SLA" sub="ค่าเริ่มต้นสำหรับทดลอง (Proposed SLA) · demo ดูได้อย่างเดียว" />
  <Card><Table head={SLA_HEAD} rows={SLA_DEFAULTS.map((s) => [s.priority, s.label, fmtMin(s.response), fmtMin(s.arrival), fmtMin(s.restoration), `${s.warn}% → ช่าง`, `${s.escalate}% → หัวหน้าบำรุง`, ESCALATION_BREACH_TO[s.priority]])} /></Card>
</>);
export default function SlaSettings() { return (<>{HTTP ? <SlaAdmin /> : <Defaults />}
  <Card title="กฎ" className="mt-4"><ul className="list-inside list-disc space-y-1 text-sm"><li>นับเวลาต่อเนื่อง 24 ชม.</li><li>Restoration นับจากเครื่องหยุด จนฝ่ายผลิตยืนยันกลับมาผลิตได้</li><li>Waiting for Parts / Production ไม่หยุด Restoration SLA</li><li>Pause ได้เฉพาะกรณีรอฝ่ายผลิต และหัวหน้าฝ่ายผลิตอนุมัติ {HTTP ? "" : "(ยังไม่มีใน demo)"}</li><li>เกิน SLA ต้องระบุสาเหตุก่อนปิดงาน</li><li>เปลี่ยน Priority แล้วใช้เป้าของระดับใหม่ นับจากเวลาเดิม และเก็บประวัติ</li><li>แก้ตาราง SLA ไม่กระทบใบที่เปิดอยู่</li><li>เครื่องที่ยังเดินอยู่: Restoration นับจากเวลาแจ้ง และไม่นับ downtime จนกว่าจะหยุดจริง</li></ul></Card></>); }
