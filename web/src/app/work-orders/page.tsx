"use client";
import Link from "next/link";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader, Pick, PriorityBadge, StatusBadge, Table, inputCls } from "@/components/ui";
import { LINES, USERS, assetById, userName } from "@/mock/data";
import { isCrew } from "@/lib/engine";
import { computeSla, downtimeMin, fmtMin } from "@/lib/sla";
import { STATUS_LABEL, isActive } from "@/lib/workflow";
import { downloadCsv, workOrdersCsv } from "@/lib/csv";
import { plantDay } from "@/lib/time";

export default function WorkOrders() {
  const { wos, now } = useApp();
  const [q, setQ] = useState(""); const [type, setType] = useState(""); const [status, setStatus] = useState("open"); const [prio, setPrio] = useState(""); const [line, setLine] = useState(""); const [tech, setTech] = useState("");
  const rows = wos.filter((w) => {
    const a = assetById(w.assetId);
    return (!type || w.type === type) && (!status || (status === "open" ? isActive(w.status) || w.status === "Restored" : w.status === status)) && (!prio || w.priority === prio) && (!line || a?.line === line) && (!tech || isCrew(w, tech))
      && `${w.no} ${w.title} ${a?.name} ${a?.code}`.toLowerCase().includes(q.trim().toLowerCase());
  });
  return (
    <>
      <PageHeader title="ใบสั่งงาน (Work Orders)" sub={`${rows.length} รายการ`} action={<Btn variant="ghost" disabled={!rows.length} onClick={() => downloadCsv(`work-orders-${plantDay(now)}.csv`, workOrdersCsv(rows, now))}>Export CSV</Btn>} />
      <Card>
        <div className="mb-3 grid grid-cols-2 gap-2 lg:grid-cols-6">
          <input aria-label="ค้นหา" value={q} onChange={(e) => setQ(e.target.value)} placeholder="ค้นหา เลขที่ / เครื่อง / อาการ" className={`${inputCls} col-span-2 lg:col-span-1`} />
          <Pick value={status} onChange={setStatus} empty="ทุกสถานะ" options={[["open", "ยังไม่ปิด"], ...Object.entries(STATUS_LABEL)]} />
          <Pick value={type} onChange={setType} empty="ทุกประเภท" options={["BM", "PM", "Corrective", "Inspection"]} />
          <Pick value={prio} onChange={setPrio} empty="ทุก Priority" options={["P1", "P2", "P3", "P4"]} />
          <Pick value={line} onChange={setLine} empty="ทุกไลน์" options={LINES} />
          <Pick value={tech} onChange={setTech} empty="ช่างทุกคน" options={USERS.filter((u) => u.role === "technician").map((u) => [u.id, u.name])} />
        </div>
        {rows.length ? <Table head={["เลขที่", "ประเภท", "เครื่อง", "อาการ/งาน", "P", "สถานะ", "ช่างหลัก", "Downtime"]} rows={rows.map((w) => [
          <Link key="n" className="whitespace-nowrap font-mono text-blue-700" href={`/work-orders/${w.id}`}>{w.no}</Link>, w.type, assetById(w.assetId)?.name, w.title, <PriorityBadge key="p" p={w.priority} />,
          <span key="s"><StatusBadge s={w.status} />{isActive(w.status) && computeSla(w, now).some((m) => m.state === "breached" && !m.done) && <span className="mt-1 block text-xs font-semibold text-red-700">เกิน SLA</span>}</span>, userName(w.lead), w.downtimes.length ? fmtMin(downtimeMin(w, now)) : "—"])} />
          : <p className="p-3 text-sm text-slate-500">ไม่พบใบงานตามตัวกรองนี้</p>}
      </Card>
    </>
  );
}
