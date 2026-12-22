"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Card, PageHeader, Table, inputCls } from "@/components/ui";
import { userName } from "@/mock/data";
import { fmtDateTime } from "@/lib/time";

const iso = (v?: string) => (v && /^\d{4}-\d\d-\d\dT/.test(v) ? fmtDateTime(v) : v);
export default function Audit() {
  const { db } = useApp(); const [q, setQ] = useState("");
  const rows = db.audit.filter((a) => `${a.entity} ${a.action} ${userName(a.actor)}`.toLowerCase().includes(q.trim().toLowerCase()));
  return (<><PageHeader title="Audit log" sub="บันทึกทุกการเปลี่ยนแปลงใน demo นี้ อ่านอย่างเดียว" /><Card><input aria-label="ค้นหา" value={q} onChange={(e) => setQ(e.target.value)} placeholder="ค้นหา เลขที่ / การกระทำ / ชื่อ" className={`${inputCls} mb-3`} />
    {rows.length ? <Table head={["เวลา", "ผู้ทำ", "รายการ", "การกระทำ", "เดิม", "ใหม่", "เหตุผล"]} rows={rows.map((a) => [fmtDateTime(a.at), `${userName(a.actor)}${a.onBehalfOf ? ` (แทน ${userName(a.onBehalfOf)})` : ""}`, a.entity, a.action, iso(a.before) ?? "—", iso(a.after) ?? "—", a.reason ?? "—"])} /> : <p className="text-sm text-slate-500">ไม่มีรายการ (ประวัติตัวอย่างดูได้ใน timeline ของใบงาน)</p>}</Card></>);
}
