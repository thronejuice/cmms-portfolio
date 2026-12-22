"use client";
import Link from "next/link";
import clsx from "clsx";
import { useApp } from "./AppProvider";
import { PriorityBadge, SLA_TEXT, StatusBadge, Table } from "./ui";
import { assetById, userName } from "@/lib/directory";
import { downtimeMin, fmtMin, worstMeter } from "@/lib/sla";
import type { WorkOrder } from "@/lib/types";
import type { Todo } from "@/lib/todos";

/** The running SLA closest to its target, in one line. */
export function SlaLine({ wo, className }: { wo: WorkOrder; className?: string }) {
  const { now } = useApp(); const m = worstMeter(wo, now);
  if (!m) return null;
  const left = m.target - m.elapsed;
  return <span className={clsx("block text-xs", m.state === "breached" ? "font-semibold text-red-700" : m.state === "escalated" ? "font-semibold text-orange-700" : "text-slate-600", className)}>
    {m.label}: {left >= 0 ? `เหลือ ${fmtMin(left)}` : `เกิน ${fmtMin(-left)}`}{m.state !== "ok" && m.state !== "breached" && ` · ${SLA_TEXT[m.state]}`}</span>;
}

/** Cards on a phone, a table from tablet width up, so the status is never cut off. */
export function JobList({ rows, full }: { rows: WorkOrder[]; full?: boolean }) {
  const { now } = useApp();
  const down = (w: WorkOrder) => (w.downtimes.length ? fmtMin(downtimeMin(w, now)) : "—");
  const state = (w: WorkOrder) => <span key="s"><StatusBadge s={w.status} /><SlaLine wo={w} className="mt-1" /></span>;
  const no = (w: WorkOrder) => <Link key="n" className="whitespace-nowrap font-mono text-blue-700" href={`/work-orders/${w.id}`}>{w.no}</Link>;
  return (<>
    <ul className="space-y-2 md:hidden">{rows.map((w) => (
      <li key={w.id}><Link href={`/work-orders/${w.id}`} className="block rounded-lg border border-slate-200 p-3 active:bg-slate-50">
        <span className="flex items-center gap-2"><PriorityBadge p={w.priority} /><b className="min-w-0 flex-1 truncate text-sm">{assetById(w.assetId)?.name}</b><StatusBadge s={w.status} /></span>
        <span className="mt-1 block text-sm text-slate-700">{w.title}</span>
        <span className="mt-1 flex flex-wrap justify-between gap-x-3 text-xs text-slate-500"><span className="font-mono">{w.no}</span><SlaLine wo={w} /></span>
        {full && <span className="mt-1 flex justify-between text-xs text-slate-500"><span>ช่าง: {userName(w.lead)}</span><span>Downtime {down(w)}</span></span>}
      </Link></li>))}</ul>
    <div className="hidden md:block"><Table head={["เลขที่", ...(full ? ["ประเภท"] : []), "เครื่อง", ...(full ? ["อาการ/งาน"] : []), "P", "สถานะ / SLA", ...(full ? ["ช่างหลัก", "Downtime"] : [])]}
      rows={rows.map((w) => [no(w), ...(full ? [w.type] : []), assetById(w.assetId)?.name, ...(full ? [w.title] : []), <PriorityBadge key="p" p={w.priority} />, state(w), ...(full ? [userName(w.lead), down(w)] : [])])} /></div>
  </>);
}

/** What the signed-in person has to do now. The first thing on their home page. */
export function TodoList({ todos }: { todos: Todo[] }) {
  return (
    <section aria-labelledby="todo" className="mb-4 rounded-xl border-l-8 border-orange-500 bg-white p-4 shadow-sm">
      <h2 id="todo" className="text-lg font-bold text-slate-900">รอคุณทำ {todos.length > 0 && <span className="text-orange-700">{todos.length} งาน</span>}</h2>
      {todos.length === 0 ? <p className="mt-1 text-sm text-slate-600">ไม่มีงานค้างที่คุณต้องทำตอนนี้</p> :
        <ul className="mt-2 divide-y divide-slate-200">{todos.map(({ wo, text, urgent }) => (
          <li key={wo.id}><Link href={`/work-orders/${wo.id}`} className="flex min-h-14 items-start gap-3 py-3 hover:bg-slate-50">
            <PriorityBadge p={wo.priority} />
            <span className="min-w-0 flex-1"><b className={clsx("block text-sm", urgent ? "text-red-700" : "text-slate-900")}>{text}</b>
              <span className="block text-sm text-slate-600">{assetById(wo.assetId)?.name} · {wo.title}</span><SlaLine wo={wo} className="mt-0.5" /></span>
            <span aria-hidden className="self-center text-xl text-slate-400">›</span></Link></li>))}</ul>}
    </section>
  );
}
