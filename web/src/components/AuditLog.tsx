"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { Btn, Card, Field, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { get } from "@/lib/http";
import { useLoad } from "@/lib/useLoad";
import { addDays, dayStart, fmtDateTime } from "@/lib/time";
import { auditValue } from "@/lib/csv";

type Entry = components["schemas"]["AuditLog"];
const PAGE = 50;
const KIND: Record<string, string> = { work_order: "ใบงาน", login: "เข้าสู่ระบบ", user: "ผู้ใช้", acting: "ผู้รักษาการ", asset: "เครื่องจักร", taxonomy: "ตัวเลือก", sla: "SLA", plant: "โรงงาน", area: "พื้นที่", line: "ไลน์" };
type Values = object | null;
const text = (x: unknown) => (x === null || x === undefined ? "—" : typeof x === "object" ? JSON.stringify(x) : auditValue(String(x))!);
/** What a change did, as `field: value` lines: only the fields that differ, and without the empty ones of a new record. */
export function changes(before: Values, after: Values): [string, string] {
  const side = (mine: Values, other: Values) => Object.entries(mine ?? {}).filter(([k, x]) => (other ? text(x) !== text((other as Record<string, unknown>)[k]) : x !== null && x !== "")).map(([k, x]) => `${k}: ${text(x)}`).join("\n") || "—";
  return [side(before, after), side(after, before)];
}

/** The audit log of the API: filtered and paged there, because it never stops growing. */
export function AuditLog() {
  const [kind, setKind] = useState(""); const [from, setFrom] = useState(""); const [to, setTo] = useState(""); const [page, setPage] = useState(1);
  const q = new URLSearchParams({ page: String(page), page_size: String(PAGE), ...(kind && { entity_type: kind }), ...(from && { from: dayStart(from) }), ...(to && { to: dayStart(addDays(to, 1)) }) }).toString();
  const { data, error } = useLoad(q, () => get<{ items: Entry[]; total: number }>(`/audit-logs?${q}`));
  const set = (change: (v: string) => void) => (v: string) => { change(v); setPage(1); }; const pages = Math.max(1, Math.ceil((data?.total ?? 0) / PAGE));
  return (<><PageHeader title="Audit log" sub={data ? `${data.total.toLocaleString()} รายการ อ่านอย่างเดียว` : "กำลังโหลด…"} />
    <Card><div className="mb-3 grid grid-cols-2 gap-2 lg:grid-cols-4"><div className="col-span-2"><Field label="เรื่อง"><Pick value={kind} onChange={set(setKind)} empty="ทุกเรื่อง" options={Object.entries(KIND)} /></Field></div>
      <Field label="ตั้งแต่วันที่"><input type="date" value={from} max={to || undefined} onChange={(e) => set(setFrom)(e.target.value)} className={inputCls} /></Field><Field label="ถึงวันที่"><input type="date" value={to} min={from || undefined} onChange={(e) => set(setTo)(e.target.value)} className={inputCls} /></Field></div>
      {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
      {data?.items.length ? <Table head={["เวลา", "ผู้ทำ", "เรื่อง", "รายการ", "การกระทำ", "เดิม", "ใหม่"]} rows={data.items.map((a) => [<span key="t" className="whitespace-nowrap">{fmtDateTime(a.at)}</span>, `${a.actor_name}${a.on_behalf_of_name ? ` (แทน ${a.on_behalf_of_name})` : ""}`, KIND[a.entity_type] ?? a.entity_type,
        <span key="e" className="break-all">{a.entity_name ?? a.entity_id.slice(0, 8)}</span>, a.action, ...changes(a.before, a.after).map((v, i) => <span key={i} className="block max-w-xs whitespace-pre-wrap break-words text-xs">{v}</span>)])} /> : data && <p className="text-sm text-slate-500">ไม่พบรายการตามตัวกรองนี้</p>}
      <div className="mt-3 flex items-center gap-2 text-sm"><Btn variant="ghost" disabled={page === 1} onClick={() => setPage(page - 1)}>ก่อนหน้า</Btn>หน้า {page} จาก {pages}<Btn variant="ghost" disabled={page >= pages} onClick={() => setPage(page + 1)}>ถัดไป</Btn></div></Card></>);
}
