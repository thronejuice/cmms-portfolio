"use client";
import Link from "next/link";
import { useApp } from "@/components/AppProvider";
import { SlaLine } from "@/components/JobList";
import { Card, PageHeader, PriorityBadge, StatusBadge } from "@/components/ui";
import { assetById, userName } from "@/lib/directory";
import { authorityFor, isUrgent } from "@/lib/engine";
import type { WorkOrder } from "@/lib/types";
import { UNOWNED, isActive } from "@/lib/workflow";
import { crewLoad } from "@/lib/todos";
import { fmtMin, minsBetween } from "@/lib/sla";

export default function Requests() {
  const { wos, user: me, now, db } = useApp(); const canTriage = (w: WorkOrder) => !!authorityFor(db, me!.id, now, ["supervisor"], w);
  const rows = wos.filter((w) => w.type === "BM" && isActive(w.status) && (UNOWNED.includes(w.status) || !w.triagedAt || w.cancelRequest || w.help))
    .sort((a, b) => +isUrgent(b) - +isUrgent(a) || a.priority.localeCompare(b.priority) || new Date(a.reportedAt).getTime() - new Date(b.reportedAt).getTime());
  return (
    <>
      <PageHeader title="คำขอ / คัดกรอง (Triage)" sub="งานใหม่ งานที่เปิดใหม่ งานด่วนที่ช่างรับเอง และคำขอจากช่างหรือผู้แจ้ง" />
      <div className="grid items-start gap-4 lg:grid-cols-3">
        <Card title="รอหัวหน้าบำรุง" className="lg:col-span-2">{rows.length === 0 ? <p className="text-sm text-slate-500">ไม่มีคำขอที่รอคัดกรอง</p> :
          <ul className="divide-y divide-slate-200">{rows.map((w) => <li key={w.id} className="flex flex-col gap-3 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-center">
            <div className="min-w-0 flex-1 text-sm"><p className="flex flex-wrap items-center gap-2"><PriorityBadge p={w.priority} /><b>{assetById(w.assetId)?.name}</b><StatusBadge s={w.status} />{isUrgent(w) && <b className="text-red-700">ด่วน</b>}</p>
              <p className="mt-1">{w.safetyRisk && "⚠️ "}{w.title}</p>
              <p className="mt-0.5 text-xs text-slate-500"><span className="font-mono">{w.no}</span> แจ้งโดย {userName(w.reporter)} {fmtMin(minsBetween(w.reportedAt, now))}ก่อน</p><SlaLine wo={w} className="mt-0.5" />
              {w.lead && !w.triagedAt && <p className="text-xs text-slate-600">{userName(w.lead)} รับเอง</p>}
              {w.help && <p className="text-xs font-semibold text-orange-700">{userName(w.help.by)} {w.help.kind === "help" ? "ขอคนช่วย" : "ขอส่งต่องาน"}: {w.help.reason}</p>}
              {w.cancelRequest && <p className="text-xs font-semibold text-orange-700">ผู้แจ้งขอยกเลิก: {w.cancelRequest.reason}</p>}</div>
            <Link href={`/work-orders/${w.id}`} className={`inline-flex min-h-11 shrink-0 items-center justify-center rounded-lg px-4 text-sm font-medium ${canTriage(w) ? "bg-blue-700 text-white" : "border border-slate-300"}`}>{!canTriage(w) ? "ดูใบงาน" : UNOWNED.includes(w.status) ? "คัดกรองและมอบหมาย" : "เปิดเพื่อตอบ"}</Link></li>)}</ul>}
        </Card>
        <Card title="ภาระงานช่าง"><ul className="space-y-4">{crewLoad(db).map(({ user, onDuty, jobs }) => <li key={user.id} className="text-sm">
          <p className="flex flex-wrap items-baseline justify-between gap-x-2"><b>{user.name}</b><span className={onDuty ? "text-green-700" : "text-slate-500"}>{onDuty ? "เข้ากะ" : "ออกกะ"}</span></p><p className="text-xs text-slate-500">{user.team && `${user.team} · `}งานเปิด {jobs.length}</p>
          <ul className="mt-1 space-y-1">{jobs.map((w) => <li key={w.id}><Link href={`/work-orders/${w.id}`} className="flex min-h-9 flex-wrap items-center gap-2 rounded bg-slate-50 px-2 py-1 hover:bg-slate-100"><PriorityBadge p={w.priority} /><span className="min-w-0 flex-1 truncate">{assetById(w.assetId)?.name}</span><StatusBadge s={w.status} /></Link></li>)}</ul></li>)}</ul></Card>
      </div>
    </>
  );
}
