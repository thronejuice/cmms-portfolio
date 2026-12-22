"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Card, PageHeader, Pick, Table } from "@/components/ui";
import { ESCALATION_BREACH_TO, SLA_DEFAULTS, fmtMin } from "@/lib/sla";
import { get } from "@/lib/http";
import { HTTP } from "@/lib/mode";
import { fmtDateTime } from "@/lib/time";
import { useLoad } from "@/lib/useLoad";
import { ROLE_LABEL } from "@/lib/workflow";

type Api = components["schemas"];
const LABEL = Object.fromEntries(SLA_DEFAULTS.map((s) => [s.priority, s.label]));
const HEAD = ["Priority", "ระดับ", "Response", "Arrival", "Restoration", "เตือน", "Escalate", "เกิน SLA แจ้ง"];

/** What applies to new jobs of a plant now. Open jobs keep the version they started with. */
function InForce() {
  const { user } = useApp(); const { data: plants } = useLoad("plants", () => get<{ items: Api["Place"][] }>("/plants")); const [picked, setPicked] = useState("");
  const plant = picked || plants?.items[0]?.id; const { data: v, error } = useLoad(plant ?? null, () => get<Api["SlaVersion"]>(`/sla/effective?plant_id=${plant}`));
  return (<><PageHeader title="SLA" sub={v ? `ใช้กับใบใหม่ตั้งแต่ ${fmtDateTime(v.effective_from)}` : "กำลังโหลด…"} action={(plants?.items.length ?? 0) > 1 && <div><Pick value={plant ?? ""} onChange={setPicked} empty={null} options={plants!.items.map((p) => [p.id, `${p.code} ${p.name}`])} /></div>} />
    <Card>{error && <p role="alert" className="text-sm text-red-800">{error}</p>}{v && <Table head={HEAD} rows={v.targets.map((s) => [s.priority, LABEL[s.priority], fmtMin(s.response_minutes), fmtMin(s.arrival_minutes), fmtMin(s.restoration_minutes), `${s.warning_percent}% → ช่าง`, `${s.escalation_percent}% → หัวหน้าบำรุง`, ROLE_LABEL[s.breach_role]])} />}
      {user!.role === "admin" && <p className="mt-3 text-xs text-slate-500">หน้านี้ดูได้อย่างเดียว การตั้งเวอร์ชันใหม่ยังทำผ่าน API เท่านั้น</p>}</Card></>);
}
const Defaults = () => (<><PageHeader title="ตั้งค่า SLA" sub="ค่าเริ่มต้นสำหรับทดลอง (Proposed SLA) · demo ดูได้อย่างเดียว" />
  <Card><Table head={HEAD} rows={SLA_DEFAULTS.map((s) => [s.priority, s.label, fmtMin(s.response), fmtMin(s.arrival), fmtMin(s.restoration), `${s.warn}% → ช่าง`, `${s.escalate}% → หัวหน้าบำรุง`, ESCALATION_BREACH_TO[s.priority]])} /></Card>
</>);
export default function SlaSettings() { return (<>{HTTP ? <InForce /> : <Defaults />}
  <Card title="กฎ" className="mt-4"><ul className="list-inside list-disc space-y-1 text-sm"><li>นับเวลาต่อเนื่อง 24 ชม.</li><li>Restoration นับจากเครื่องหยุด จนฝ่ายผลิตยืนยันกลับมาผลิตได้</li><li>Waiting for Parts / Production ไม่หยุด Restoration SLA</li><li>Pause ได้เฉพาะกรณีรอฝ่ายผลิต และหัวหน้าฝ่ายผลิตอนุมัติ {HTTP ? "" : "(ยังไม่มีใน demo)"}</li><li>เกิน SLA ต้องระบุสาเหตุก่อนปิดงาน</li><li>เปลี่ยน Priority แล้วใช้เป้าของระดับใหม่ นับจากเวลาเดิม และเก็บประวัติ</li><li>แก้ตาราง SLA ไม่กระทบใบที่เปิดอยู่</li><li>เครื่องที่ยังเดินอยู่: Restoration นับจากเวลาแจ้ง และไม่นับ downtime จนกว่าจะหยุดจริง</li></ul></Card></>); }
