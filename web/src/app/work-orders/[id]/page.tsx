"use client";
import { use, useEffect } from "react";
import Link from "next/link";
import clsx from "clsx";
import { useApp } from "@/components/AppProvider";
import { Card, PageHeader, PriorityBadge, SLA_TEXT, StatusBadge } from "@/components/ui";
import { ActionPanel, PhotoPanel, RepairPanel, StopTimePanel, TriagePanel } from "@/components/WoPanels";
import { CommentPanel, CorrectAsset } from "@/components/WoRequests";
import { assetById, userName } from "@/lib/directory";
import { HTTP } from "@/lib/mode";
import { ESCALATION_BREACH_TO, computeSla, downtimeMin, fmtMin } from "@/lib/sla";
import { MAIN_FLOW, ROLE_LABEL, STATUS_LABEL, UNOWNED, isVoid } from "@/lib/workflow";
import { REPEAT_DAYS, authorityFor, repeatOf } from "@/lib/engine";
import { fmtDateTime } from "@/lib/time";

const CONDITION = { stopped: "หยุดทำงาน", abnormal: "ทำงานแต่ผิดปกติ", degraded: "ประสิทธิภาพลดลง" };

export default function WoDetail({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params); const { user, db, wos, now, may, openJob } = useApp();
  useEffect(() => { openJob(id); return () => openJob(); }, [id, openJob]);
  const wo = wos.find((w) => w.id === id);
  if (HTTP && (wo ? wo.partial : db.opened !== id)) return <p className="text-slate-500">กำลังโหลด…</p>;
  if (!wo) return <p>ไม่พบใบสั่งงาน <Link className="text-blue-700" href="/work-orders">กลับ</Link></p>;
  const asset = assetById(wo.assetId); const slas = computeSla(wo, now); const bm = wo.type === "BM"; const ended = isVoid(wo.status) || wo.status === "Closed";
  const flowIdx = MAIN_FLOW.indexOf(wo.status.startsWith("Waiting") ? "Repairing" : wo.status);
  const visited = new Set(wo.events.map((e) => e.status));
  const canTriage = bm && !ended && !UNOWNED.includes(wo.status) && authorityFor(db, user!.id, now, ["supervisor"], wo);
  const repeat = wo.repeatOfId ?? repeatOf(wo, wos)?.id; const dups = wo.duplicates ?? wos.filter((w) => w.duplicateOf === wo.id).map((w) => w.id);
  const link = (target: string) => <Link className="font-mono text-blue-700 underline" href={`/work-orders/${target}`}>{wo.nos?.[target] ?? target}</Link>;
  return (
    <>
      <PageHeader title={`${wo.no} · ${wo.title}`} sub={`${wo.type} · ${asset?.name} (${asset?.code})`} action={<div className="flex gap-2"><PriorityBadge p={wo.priority} /><StatusBadge s={wo.status} /></div>} />
      {(wo.duplicateOf || wo.previousId || repeat || dups.length > 0 || (wo.lead && !wo.triagedAt && bm && !ended)) && (
        <div className="mb-4 space-y-1 rounded-lg border border-blue-200 bg-blue-50 p-3 text-sm">
          {wo.duplicateOf && <p>ใบนี้ซ้ำกับ {link(wo.duplicateOf)}</p>}
          {dups.length > 0 && <p>ใบที่ซ้ำกับงานนี้: {dups.map((d) => <span key={d} className="mr-2">{link(d)}</span>)}</p>}
          {wo.previousId && <p>แจ้งต่อจากใบเดิม {link(wo.previousId)}</p>}
          {repeat && <p>🔁 เสียซ้ำ: ประเภทเดียวกับ {link(repeat)} ภายใน {REPEAT_DAYS} วัน</p>}
          {wo.lead && !wo.triagedAt && !ended && bm && <p>ช่างรับงานเอง รอหัวหน้าบำรุงคัดกรองย้อนหลัง</p>}
        </div>)}
      {/* On a phone the two columns dissolve, so the next step and the SLA come first. */}
      <div className="flex flex-col gap-4 lg:grid lg:grid-cols-3">
        <div className="contents min-w-0 lg:col-span-2 lg:block lg:space-y-4">
          <div className="order-1"><ActionPanel wo={wo} /></div>
          <Card title="สถานะ (Workflow)" className="order-3"><ol className="flex flex-wrap gap-1.5">{MAIN_FLOW.map((s, i) => (
            <li key={s} aria-current={i === flowIdx ? "step" : undefined} className={clsx("rounded-full px-3 py-1 text-xs", i < flowIdx && visited.has(s) ? "bg-blue-700 text-white" : i === flowIdx ? "bg-orange-600 font-bold text-white" : "bg-slate-100 text-slate-600")}>{i < flowIdx && visited.has(s) ? "✓ " : ""}{STATUS_LABEL[s]}{i < flowIdx && !visited.has(s) && " (ข้าม)"}</li>))}</ol>
            {wo.status.startsWith("Waiting") && <p className="mt-2 rounded bg-amber-50 p-2 text-xs text-amber-900">⏱ {STATUS_LABEL[wo.status]}: Restoration SLA {wo.pauses?.some((p) => !p.end) ? "หยุดนับชั่วคราว" : "ยังนับต่อ"}</p>}</Card>
          <div className="order-4"><CommentPanel wo={wo} /></div>
          {bm && !isVoid(wo.status) && <div className="order-6"><RepairPanel wo={wo} /></div>}
          <div className="order-7"><PhotoPanel wo={wo} /></div>
          <Card title="Timeline" className="order-8">
            <ul className="space-y-2 text-sm">{wo.events.map((e, i) => <li key={i} className="flex flex-col gap-x-3 border-l-2 border-blue-200 pl-3 sm:flex-row"><span className="w-32 shrink-0 text-xs text-slate-500">{fmtDateTime(e.at)}</span><span><b>{STATUS_LABEL[e.status]}</b> · {userName(e.actor)}{e.onBehalfOf && ` (แทน ${userName(e.onBehalfOf)})`}{e.note && <span className="text-slate-600"> — {e.note}</span>}</span></li>)}</ul>
          </Card>
        </div>
        <div className="contents min-w-0 lg:block lg:space-y-4">
          <Card title="SLA" className="order-2">{slas.length ? <ul className="space-y-3">{slas.map((m) => (
            <li key={m.label}><div className="flex justify-between text-sm"><b>{m.label}</b><span>{fmtMin(m.elapsed)} / {fmtMin(m.target)}</span></div>
              <div className="my-1 h-2 rounded bg-slate-100"><div className={clsx("h-2 rounded", m.state === "breached" ? "bg-red-600" : m.state === "escalated" ? "bg-orange-500" : m.state === "warning" ? "bg-amber-400" : "bg-green-600")} style={{ width: `${Math.min(100, (m.elapsed / m.target) * 100)}%` }} /></div>
              <span className="text-xs text-slate-500">{SLA_TEXT[m.state]}{!m.done && " (กำลังนับ)"}</span></li>))}</ul> : <p className="text-sm text-slate-500">{bm ? "ใบนี้ไม่นับ SLA" : "SLA ใช้กับงาน BM เท่านั้น"}</p>}
            {slas.length > 0 && <p className="mt-3 text-xs text-slate-500">เกิน SLA แจ้ง {wo.breachTo ? ROLE_LABEL[wo.breachTo] : ESCALATION_BREACH_TO[wo.priority]} · นับต่อเนื่อง 24 ชม.</p>}
            {wo.breachReason && <p className="mt-1 text-xs text-red-700">สาเหตุเกิน SLA: {wo.breachReason}</p>}</Card>
          {canTriage && <div className="order-5"><TriagePanel key={wo.priority} wo={wo} /></div>}
          <Card title="รายละเอียดการแจ้ง" className="order-9"><dl className="space-y-1 text-sm">{([["ผู้แจ้ง", userName(wo.reporter)], ["สภาพเครื่อง", CONDITION[wo.machineCondition]], ["ความเสี่ยงความปลอดภัย", wo.safetyRisk ? "⚠️ มี" : "ไม่มี"], ["ผลกระทบ", wo.impactNote ?? "—"], ["จำนวนที่กระทบ", wo.affectedQty === undefined ? "—" : `${wo.affectedQty.toLocaleString()} ชิ้น`], ["ช่างหลัก", userName(wo.lead)], ["ช่างร่วม", wo.members.map(userName).join(", ") || "—"]]).map(([k, v]) => <div key={k} className="flex justify-between gap-3"><dt className="shrink-0 text-slate-500">{k}</dt><dd className="text-right">{v}</dd></div>)}</dl></Card>
          {bm && <Card title="เวลาและ downtime" className="order-10"><dl className="space-y-1 text-xs">{([["พบเหตุ", wo.detectedAt], ["แจ้งซ่อม", wo.reportedAt], ["ช่างรับทราบ", wo.acknowledgedAt], ["ช่างถึงหน้างาน", wo.arrivedAt], ["ฝ่ายผลิตยืนยัน", wo.restoredAt], ["ปิดงาน", wo.closedAt]] as const).map(([k, v]) => <div key={k} className="flex justify-between"><dt className="text-slate-500">{k}</dt><dd>{fmtDateTime(v)}</dd></div>)}</dl>
            <p className="mt-3 text-sm font-semibold">Downtime รวม {fmtMin(downtimeMin(wo, now))}</p>
            {wo.downtimes.length ? <ul className="text-xs text-slate-600">{wo.downtimes.map((d, i) => <li key={i}>หยุด {fmtDateTime(d.start)} → {d.end ? fmtDateTime(d.end) : "ยังหยุดอยู่"}</li>)}</ul> : <p className="text-xs text-slate-500">เครื่องยังไม่เคยหยุด</p>}
            <StopTimePanel wo={wo} /></Card>}
          <Card title="ข้อมูลเครื่อง" className="order-11"><p className="text-sm font-medium">{asset?.name}</p><p className="text-sm">{asset?.line}</p><p className="text-sm text-slate-500">{asset?.manufacturer} {asset?.model}</p><Link href={`/assets/${asset?.id}`} className="mt-2 inline-block text-sm text-blue-700">ดูประวัติเครื่อง →</Link>
            {bm && wo.status === "Closed" && may("/report") && <Link href={`/report?asset=${wo.assetId}&prev=${wo.id}&no=${wo.no}`} className="mt-3 block rounded-lg border border-slate-300 p-2 text-center text-sm">เสียอีก → แจ้งใบใหม่</Link>}
            <CorrectAsset wo={wo} /></Card>
        </div>
      </div>
    </>
  );
}
