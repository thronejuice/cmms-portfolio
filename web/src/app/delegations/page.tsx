"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { USERS, userName } from "@/mock/data";
import { ROLE_LABEL } from "@/lib/workflow";
import { addMin, fmtDateTime, fromInput, toInput } from "@/lib/time";

const BOSSES = USERS.filter((u) => ["supervisor", "prod_supervisor", "manager"].includes(u.role));
export default function Delegations() {
  const { user } = useApp(); return <Inner key={user!.id} />;
}
function Inner() {
  const { user, db, now, act } = useApp(); const admin = user!.role === "admin"; const own = BOSSES.some((b) => b.id === user!.id);
  const [boss, setBoss] = useState(own ? user!.id : ""); const [deputy, setDeputy] = useState(""); const [from, setFrom] = useState(() => toInput(now)); const [to, setTo] = useState(() => toInput(addMin(now, 480)));
  const label = (id: string) => { const u = USERS.find((x) => x.id === id)!; return `${u.name} · ${ROLE_LABEL[u.role].split(" (")[0]}`; };
  const status = (a: (typeof db.actings)[number]) => a.cancelledAt ? "ยกเลิกแล้ว" : new Date(a.to) <= new Date(now) ? "หมดเวลา" : new Date(a.from) > new Date(now) ? "รอเริ่ม" : "มีผลอยู่";
  return (<><PageHeader title="ผู้รักษาการ" sub="ให้คนอื่นทำหน้าที่แทนตามช่วงเวลา ทุกการกระทำบันทึกว่าทำแทนใคร" />
    {(admin || own) && <Card title="ตั้งผู้รักษาการ" className="mb-4"><div className="grid gap-3 sm:grid-cols-2">
      <Field label="แทนใคร">{admin ? <Pick value={boss} onChange={setBoss} options={BOSSES.map((u) => [u.id, label(u.id)])} /> : <p className="flex min-h-11 items-center">{label(user!.id)}</p>}</Field>
      <Field label="ผู้รักษาการ"><Pick value={deputy} onChange={setDeputy} options={USERS.filter((u) => u.id !== boss && !["admin", "viewer"].includes(u.role)).map((u) => [u.id, label(u.id)])} /></Field>
      <Field label="เริ่ม"><input type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} className={inputCls} /></Field><Field label="สิ้นสุด"><input type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} className={inputCls} /></Field></div>
      <p className="my-3 text-xs text-slate-500">ช่างที่ซ่อมงานใด จะยืนยันเครื่องหรือปิดงานนั้นเองไม่ได้ แม้เป็นผู้รักษาการ และผู้รักษาการตั้งคนอื่นต่อไม่ได้</p>
      <Btn disabled={!boss || !deputy || !from || !to} onClick={async () => { if (await act({ type: "delegate", principal: boss, deputy, from: fromInput(from), to: fromInput(to) }, "ตั้งผู้รักษาการแล้ว")) setDeputy(""); }}>บันทึก</Btn></Card>}
    <Card title="รายการ">{db.actings.length ? <Table head={["ผู้รักษาการ", "แทน", "เริ่ม", "สิ้นสุด", "สถานะ", "ตั้งโดย", ""]} rows={db.actings.map((a) => [userName(a.deputy), userName(a.principal), fmtDateTime(a.from), fmtDateTime(a.to), status(a), userName(a.createdBy),
      !a.cancelledAt && new Date(a.to) > new Date(now) && (admin || a.principal === user!.id) ? <Btn key="c" variant="ghost" onClick={() => act({ type: "cancelDelegation", id: a.id }, "ยกเลิกแล้ว")}>ยกเลิก</Btn> : ""])} /> : <p className="text-sm text-slate-500">ยังไม่มีผู้รักษาการ</p>}</Card></>);
}
