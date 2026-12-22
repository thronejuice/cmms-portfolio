"use client";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { JobList } from "@/components/JobList";
import { Btn, Card, PageHeader, Pick, inputCls } from "@/components/ui";
import { LINES, technicians } from "@/lib/directory";
import { STATUS_LABEL } from "@/lib/workflow";
import { downloadCsv, workOrdersCsv } from "@/lib/csv";
import { plantDay } from "@/lib/time";
import { api } from "@/lib/api";
import { HTTP } from "@/lib/mode";
import { useLoad } from "@/lib/useLoad";

const PAGE = 100;
export default function WorkOrders() {
  const { user, now } = useApp();
  const [q, setQ] = useState(""); const [type, setType] = useState(""); const [status, setStatus] = useState("open"); const [prio, setPrio] = useState(""); const [line, setLine] = useState(""); const [tech, setTech] = useState(""); const [more, setMore] = useState(false); const [limit, setLimit] = useState(PAGE);
  const hidden = [type, prio, line, tech].filter(Boolean).length;
  const f = { q, type, status, priority: prio, line, technician: tech, limit };
  // `now` moves with every refresh, so the list follows what others do.
  const { data, error } = useLoad(JSON.stringify([f, now]), () => api.jobs(f), HTTP ? 250 : 0);
  const rows = data?.rows ?? []; const total = data?.total ?? 0;
  const set = (change: (v: string) => void) => (v: string) => { change(v); setLimit(PAGE); };
  // Whoever may not see the technicians still finds their own jobs.
  const crew = technicians().map((u): [string, string] => [u.id, u.name]);
  return (
    <>
      <PageHeader title="ใบสั่งงาน (Work Orders)" sub={data ? `${total} รายการ` : "กำลังโหลด…"} action={!HTTP && <Btn variant="ghost" disabled={!rows.length} onClick={() => downloadCsv(`work-orders-${plantDay(now)}.csv`, workOrdersCsv(rows, now))}>Export CSV</Btn>} />
      <Card>
        <div className="mb-3 grid grid-cols-2 gap-2 lg:grid-cols-6">
          <input aria-label="ค้นหา" value={q} onChange={(e) => set(setQ)(e.target.value)} placeholder="ค้นหา เลขที่ / เครื่อง / อาการ" className={`${inputCls} col-span-2 lg:col-span-1`} />
          <Pick value={status} onChange={set(setStatus)} empty="ทุกสถานะ" options={[["open", "ยังไม่ปิด"], ...Object.entries(STATUS_LABEL)]} />
          <Btn variant="ghost" className="lg:hidden" aria-expanded={more} onClick={() => setMore(!more)}>ตัวกรอง{hidden ? ` (${hidden})` : ""}</Btn>
          <div className={`${more ? "col-span-2 grid grid-cols-2 gap-2" : "hidden"} lg:contents`}>
          {!HTTP && <Pick value={type} onChange={set(setType)} empty="ทุกประเภท" options={["BM", "PM", "Corrective", "Inspection"]} />}
          <Pick value={prio} onChange={set(setPrio)} empty="ทุก Priority" options={["P1", "P2", "P3", "P4"]} />
          <Pick value={line} onChange={set(setLine)} empty="ทุกไลน์" options={LINES} />
          {crew.length > 0 && <Pick value={tech} onChange={set(setTech)} empty={user!.role === "technician" ? "งานทั้งหมด" : "ช่างทุกคน"} options={crew} />}</div>
        </div>
        {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
        {rows.length ? <JobList full rows={rows} />
          : data && <p className="p-3 text-sm text-slate-500">ไม่พบใบงานตามตัวกรองนี้</p>}
        {total > rows.length && <Btn variant="ghost" className="mt-3" onClick={() => setLimit(limit + PAGE)}>แสดงเพิ่ม (เหลือ {total - rows.length})</Btn>}
      </Card>
    </>
  );
}
