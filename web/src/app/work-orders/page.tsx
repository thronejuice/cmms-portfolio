"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { JobList } from "@/components/JobList";
import { Btn, Card, PageHeader, Pick, inputCls } from "@/components/ui";
import { LINES, USERS, assetById } from "@/mock/data";
import { isCrew } from "@/lib/engine";
import { STATUS_LABEL, isActive } from "@/lib/workflow";
import { downloadCsv, workOrdersCsv } from "@/lib/csv";
import { plantDay } from "@/lib/time";

export default function WorkOrders() {
  const { wos, now } = useApp();
  const [q, setQ] = useState(""); const [type, setType] = useState(""); const [status, setStatus] = useState("open"); const [prio, setPrio] = useState(""); const [line, setLine] = useState(""); const [tech, setTech] = useState(""); const [more, setMore] = useState(false);
  const hidden = [type, prio, line, tech].filter(Boolean).length;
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
          <Btn variant="ghost" className="lg:hidden" aria-expanded={more} onClick={() => setMore(!more)}>ตัวกรอง{hidden ? ` (${hidden})` : ""}</Btn>
          <div className={`${more ? "col-span-2 grid grid-cols-2 gap-2" : "hidden"} lg:contents`}>
          <Pick value={type} onChange={setType} empty="ทุกประเภท" options={["BM", "PM", "Corrective", "Inspection"]} />
          <Pick value={prio} onChange={setPrio} empty="ทุก Priority" options={["P1", "P2", "P3", "P4"]} />
          <Pick value={line} onChange={setLine} empty="ทุกไลน์" options={LINES} />
          <Pick value={tech} onChange={setTech} empty="ช่างทุกคน" options={USERS.filter((u) => u.role === "technician").map((u) => [u.id, u.name])} /></div>
        </div>
        {rows.length ? <JobList full rows={rows} />
          : <p className="p-3 text-sm text-slate-500">ไม่พบใบงานตามตัวกรองนี้</p>}
      </Card>
    </>
  );
}
