"use client";
import Link from "next/link";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader, PriorityBadge, StatusBadge, Table } from "@/components/ui";
import { assetById, userName } from "@/mock/data";
import { isUrgent } from "@/lib/engine";
import { isActive } from "@/lib/workflow";
import { fmtMin, minsBetween } from "@/lib/sla";

export default function Requests() {
  const { wos, roles, now, act } = useApp(); const canTriage = roles.includes("supervisor");
  const rows = wos.filter((w) => w.type === "BM" && isActive(w.status) && (["Submitted", "UnderTriage", "Reopened"].includes(w.status) || !w.triagedAt))
    .sort((a, b) => a.priority.localeCompare(b.priority) || new Date(a.reportedAt).getTime() - new Date(b.reportedAt).getTime());
  return (
    <>
      <PageHeader title="คำขอ / คัดกรอง (Triage)" sub="งานใหม่ งานที่เปิดใหม่ และงานด่วนที่ช่างรับเองซึ่งรอคัดกรองย้อนหลัง" />
      <Card>{rows.length === 0 ? <p className="p-4 text-sm text-slate-500">ไม่มีคำขอที่รอคัดกรอง</p> :
        <Table head={["เลขที่", "เครื่อง", "อาการ", "ผู้แจ้ง", "แจ้งมาแล้ว", "P", "สถานะ", ""]} rows={rows.map((w) => [
          <Link key="n" href={`/work-orders/${w.id}`} className="whitespace-nowrap font-mono text-blue-700">{w.no}</Link>, assetById(w.assetId)?.name,
          <span key="t">{isUrgent(w) && <b className="text-red-700">ด่วน · </b>}{w.safetyRisk && "⚠️ "}{w.title}</span>, userName(w.reporter), fmtMin(minsBetween(w.reportedAt, now)), <PriorityBadge key="p" p={w.priority} />,
          <span key="s"><StatusBadge s={w.status} />{w.lead && !w.triagedAt && <span className="mt-1 block text-xs text-slate-500">{userName(w.lead)} รับเอง</span>}</span>,
          canTriage && w.status === "Submitted" ? <Btn key="a" className="whitespace-nowrap" onClick={() => act({ type: "transition", id: w.id, to: "UnderTriage" })}>เริ่มคัดกรอง</Btn>
            : <Link key="a" href={`/work-orders/${w.id}`} className="inline-flex min-h-11 items-center whitespace-nowrap rounded-lg border border-slate-300 px-4 text-sm">{canTriage ? "คัดกรอง/มอบหมาย" : "ดูใบงาน"}</Link>])} />}
      </Card>
    </>
  );
}
