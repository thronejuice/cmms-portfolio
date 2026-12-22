"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { USERS, userName } from "@/lib/directory";
import { all, get } from "@/lib/http";
import { HTTP } from "@/lib/mode";
import { useLoad } from "@/lib/useLoad";
import type { Role, User } from "@/lib/types";
import type { components } from "@/lib/api-schema";
import { ROLE_LABEL } from "@/lib/workflow";
import { addMin, fmtDateTime, fromInput, toInput } from "@/lib/time";

const LEADS: Role[] = ["supervisor", "prod_supervisor", "manager"];
type Api = components["schemas"]; type Choice = { id: string; label: string };
const label = (u: Pick<User, "name" | "role">) => `${u.name} · ${ROLE_LABEL[u.role].split(" (")[0]}`;
const named = (p: { employee_code: string; name: string }) => `${p.name} · ${p.employee_code}`;

/** Who can be stood in for, and by whom. The API decides who may stand in. */
function useChoices(admin: boolean, boss: string): { bosses: Choice[]; deputies: Choice[] } {
  const bosses = useLoad(HTTP && admin ? "users" : null, async () => (await all<Api["User"]>("/users")).items.filter((u) => u.status === "active" && u.roles.some((r) => LEADS.includes(r))));
  const deputies = useLoad(HTTP && boss ? boss : null, async () => ({ boss, items: (await get<{ items: Api["Person"][] }>(`/actings/deputies${admin ? `?principal_id=${boss}` : ""}`)).items }));
  if (HTTP) return { bosses: (bosses.data ?? []).map((u) => ({ id: u.id, label: named(u) })), deputies: deputies.data?.boss === boss ? deputies.data.items.map((p) => ({ id: p.user_id, label: named(p) })) : [] };
  return { bosses: USERS.filter((u) => LEADS.includes(u.role)).map((u) => ({ id: u.id, label: label(u) })), deputies: USERS.filter((u) => u.id !== boss && !["admin", "viewer"].includes(u.role)).map((u) => ({ id: u.id, label: label(u) })) };
}

export default function Delegations() {
  const { user } = useApp(); return <Inner key={user!.id} />;
}
function Inner() {
  const { user, db, now, act } = useApp(); const admin = user!.role === "admin"; const own = db.me ? db.me.grants.some((g) => !g.onBehalfOf && LEADS.includes(g.role)) : LEADS.includes(user!.role);
  const [boss, setBoss] = useState(own ? user!.id : ""); const [deputy, setDeputy] = useState(""); const [from, setFrom] = useState(() => toInput(now)); const [to, setTo] = useState(() => toInput(addMin(now, 480)));
  const { bosses, deputies } = useChoices(admin, boss);
  const status = (a: (typeof db.actings)[number]) => a.cancelledAt ? "ยกเลิกแล้ว" : new Date(a.to) <= new Date(now) ? "หมดเวลา" : new Date(a.from) > new Date(now) ? "รอเริ่ม" : "มีผลอยู่";
  return (<><PageHeader title="ผู้รักษาการ" sub="ให้คนอื่นทำหน้าที่แทนตามช่วงเวลา ทุกการกระทำบันทึกว่าทำแทนใคร" />
    {(admin || own) && <Card title="ตั้งผู้รักษาการ" className="mb-4"><div className="grid gap-3 sm:grid-cols-2">
      <Field label="แทนใคร">{admin ? <Pick value={boss} onChange={(v) => { setBoss(v); setDeputy(""); }} options={bosses.map((u) => [u.id, u.label])} /> : <p className="flex min-h-11 items-center">{label(user!)}</p>}</Field>
      <Field label="ผู้รักษาการ"><Pick value={deputy} onChange={setDeputy} options={deputies.map((u) => [u.id, u.label])} /></Field>
      <Field label="เริ่ม"><input type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} className={inputCls} /></Field><Field label="สิ้นสุด"><input type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} className={inputCls} /></Field></div>
      <p className="my-3 text-xs text-slate-500">ช่างที่ซ่อมงานใด จะยืนยันเครื่องหรือปิดงานนั้นเองไม่ได้ แม้เป็นผู้รักษาการ และผู้รักษาการตั้งคนอื่นต่อไม่ได้</p>
      <Btn disabled={!boss || !deputy || !from || !to} onClick={async () => { if (await act({ type: "delegate", principal: boss, deputy, from: fromInput(from), to: fromInput(to) }, "ตั้งผู้รักษาการแล้ว")) setDeputy(""); }}>บันทึก</Btn></Card>}
    <Card title="รายการ">{db.actings.length ? <Table head={["ผู้รักษาการ", "แทน", "เริ่ม", "สิ้นสุด", "สถานะ", "ตั้งโดย", ""]} rows={db.actings.map((a) => [userName(a.deputy), userName(a.principal), fmtDateTime(a.from), fmtDateTime(a.to), status(a), userName(a.createdBy),
      !a.cancelledAt && new Date(a.to) > new Date(now) && (admin || a.principal === user!.id) ? <Btn key="c" variant="ghost" onClick={() => act({ type: "cancelDelegation", id: a.id }, "ยกเลิกแล้ว")}>ยกเลิก</Btn> : ""])} /> : <p className="text-sm text-slate-500">ยังไม่มีผู้รักษาการ</p>}</Card></>);
}
