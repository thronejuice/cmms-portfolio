"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Table, inputCls } from "@/components/ui";
import { userName } from "@/lib/directory";
import { auditCsv, auditValue, downloadCsv } from "@/lib/csv";
import { AuditLog } from "@/components/AuditLog";
import { HTTP } from "@/lib/mode";
import { fmtDateTime, plantDay } from "@/lib/time";

const PAGE = 50;
function DemoAudit() {
  const { db, now } = useApp(); const [q, setQ] = useState(""); const [from, setFrom] = useState(""); const [to, setTo] = useState(""); const [show, setShow] = useState(PAGE);
  const rows = db.audit.filter((a) => (!from || plantDay(a.at) >= from) && (!to || plantDay(a.at) <= to) && `${a.entity} ${a.action} ${userName(a.actor)}`.toLowerCase().includes(q.trim().toLowerCase()));
  return (<><PageHeader title="Audit log" sub={`${rows.length} รายการ อ่านอย่างเดียว`} action={<Btn variant="ghost" disabled={!rows.length} onClick={() => downloadCsv(`audit-${plantDay(now)}.csv`, auditCsv(rows))}>Export CSV</Btn>} />
    <Card><div className="mb-3 grid grid-cols-2 gap-2 lg:grid-cols-4"><div className="col-span-2"><Field label="ค้นหา"><input value={q} onChange={(e) => setQ(e.target.value)} placeholder="เลขที่ / การกระทำ / ชื่อ" className={inputCls} /></Field></div>
      <Field label="ตั้งแต่วันที่"><input type="date" value={from} max={to || undefined} onChange={(e) => setFrom(e.target.value)} className={inputCls} /></Field><Field label="ถึงวันที่"><input type="date" value={to} min={from || undefined} onChange={(e) => setTo(e.target.value)} className={inputCls} /></Field></div>
      {rows.length ? <Table head={["เวลา", "ผู้ทำ", "รายการ", "การกระทำ", "เดิม", "ใหม่", "เหตุผล"]} rows={rows.slice(0, show).map((a) => [<span key="t" className="whitespace-nowrap">{fmtDateTime(a.at)}</span>, `${userName(a.actor)}${a.onBehalfOf ? ` (แทน ${userName(a.onBehalfOf)})` : ""}`, <span key="e" className="whitespace-nowrap">{a.entity}</span>, a.action, auditValue(a.before) ?? "—", auditValue(a.after) ?? "—", a.reason ?? "—"])} /> : <p className="text-sm text-slate-500">ไม่พบรายการตามตัวกรองนี้</p>}
      {rows.length > show && <Btn variant="ghost" className="mt-3" onClick={() => setShow(show + PAGE)}>แสดงเพิ่ม (เหลือ {rows.length - show})</Btn>}</Card></>);
}
export default HTTP ? AuditLog : DemoAudit;
