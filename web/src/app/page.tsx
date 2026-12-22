"use client";
import Link from "next/link";
import { Bar, BarChart, CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useApp } from "@/components/AppProvider";
import { JobList, TodoList } from "@/components/JobList";
import { Card, PageHeader, RankBars, Stat } from "@/components/ui";
import { ASSETS, PARTS } from "@/lib/directory";
import { fmtMin, sortByRisk, worstMeter } from "@/lib/sla";
import { api } from "@/lib/api";
import { HTTP } from "@/lib/mode";
import { useLoad } from "@/lib/useLoad";
import { assetStatus, isCrew } from "@/lib/engine";
import { isActive } from "@/lib/workflow";
import { todosFor } from "@/lib/todos";
import type { Role } from "@/lib/types";

const WATCH = 7;
export default function Dashboard() {
  const { user, wos, now, roles, db, may } = useApp(); const me = user!; const can = (...rs: Role[]) => rs.some((r) => roles.includes(r));
  const open = wos.filter((w) => isActive(w.status)); const bm = open.filter((w) => w.type === "BM");
  const down = ASSETS.filter((a) => assetStatus(a.id, wos) === "stopped");
  const risky = bm.filter((w) => ["escalated", "breached"].includes(worstMeter(w, now)?.state ?? ""));
  const todos = todosFor(db, me.id, now); const inTodo = new Set(todos.map((t) => t.wo.id));
  const technician = me.role === "technician"; const operator = me.role === "operator";
  const reported = wos.filter((w) => w.reporter === me.id && (isActive(w.status) || w.status === "Restored"));
  const list = technician ? { title: "งานของฉันที่รอคนอื่น", rows: wos.filter((w) => isCrew(w, me.id) && (isActive(w.status) || w.status === "Restored") && !inTodo.has(w.id)), none: "ไม่มีงานที่รอคนอื่นอยู่" }
    : operator ? { title: "ใบที่ฉันแจ้ง", rows: reported, none: "ไม่มีใบแจ้งซ่อมที่ยังไม่จบ" }
    : { title: "งานที่ต้องจับตา (เสี่ยงเกิน SLA มากสุดก่อน)", rows: sortByRisk(open, now), none: "ไม่มีงานที่เปิดอยู่" };
  const { data } = useLoad(may("/analytics") ? now : null, () => api.kpi({ days: 30 }, now)); const kpi = data?.current; const pct = (v: number | null) => (v === null ? "—" : `${v}%`);
  const acts = can("technician", "supervisor", "manager", "prod_supervisor");
  return (
    <>
      <PageHeader title="แดชบอร์ด" sub={`มุมมอง: ${me.name}`} action={operator && <Link href="/report" className="hidden min-h-11 items-center rounded-lg bg-orange-600 lg:inline-flex px-5 text-sm font-semibold text-white">แจ้งซ่อม</Link>} />
      {acts && <TodoList todos={todos} />}
      <div className="grid grid-cols-2 gap-3 lg:auto-cols-fr lg:grid-flow-col lg:grid-cols-none">
        <Stat label="เครื่องที่หยุดอยู่ตอนนี้" value={down.length} tone={down.length ? "red" : "green"} sub={down.map((d) => d.name).join(", ") || "—"} />
        {operator ? <Stat label="ใบที่ฉันแจ้งและยังไม่จบ" value={reported.length} /> : <Stat label="ใบสั่งงานที่เปิดอยู่" value={open.length} sub={HTTP ? undefined : `BM ${bm.length} · PM ${open.filter((w) => w.type === "PM").length}`} />}
        {!operator && <Stat label="เสี่ยง/เกิน SLA" value={risky.length} tone={risky.length ? "amber" : "green"} sub="ถึง 80% ของเป้าหมาย" />}
        {can("supervisor", "manager", "admin", "viewer") && <Stat label="รอปิดงาน" value={wos.filter((w) => w.status === "Restored").length} sub="เครื่องกลับมาผลิตแล้ว" />}
        {can("prod_supervisor") && <Stat label="รอยืนยันเครื่อง" value={wos.filter((w) => w.status === "Testing").length} sub="ซ่อมเสร็จ รอฝ่ายผลิต" />}
        {may("/parts") && <Link href="/parts" className="grid rounded-xl"><Stat label="อะไหล่ต่ำกว่าขั้นต่ำ" value={PARTS.filter((p) => p.stock < p.min).length} tone="amber" sub="ดูหน้าอะไหล่/คลัง" /></Link>}
      </div>
      <div className={`mt-4 grid gap-4 ${kpi ? "lg:grid-cols-2" : ""}`}>
        <Card title={list.title}>{list.rows.length ? <JobList rows={list.rows.slice(0, WATCH)} /> : <p className="text-sm text-slate-500">{list.none}</p>}
          {list.rows.length > WATCH && <Link href="/work-orders" className="mt-2 inline-flex min-h-11 items-center text-sm text-blue-700">ดูทั้งหมด {list.rows.length} งาน</Link>}</Card>
        {kpi && <Card title="จำนวน Breakdown ต่อวัน (30 วัน)">
          <div className="h-56"><ResponsiveContainer><BarChart data={kpi.daily}><CartesianGrid strokeDasharray="3 3" /><XAxis dataKey="date" fontSize={10} /><YAxis fontSize={11} allowDecimals={false} /><Tooltip /><Bar dataKey="breakdowns" name="ครั้ง" fill="#1d4ed8" /></BarChart></ResponsiveContainer></div>
        </Card>}
      </div>
      {kpi && can("manager", "supervisor", "admin", "viewer") && (
        <div className="mt-4 grid gap-4 lg:grid-cols-3">
          <Card title="KPI (30 วัน)"><dl className="grid grid-cols-2 gap-2 text-sm">
            <dt>MTTR (เวลาซ่อมจริง)</dt><dd className="font-semibold">{kpi.mttrMin === null ? "—" : fmtMin(kpi.mttrMin)}</dd><dt>MTBF</dt><dd className="font-semibold">{kpi.mtbfHours === null ? "—" : `${Math.round(kpi.mtbfHours)} ชม.`}</dd>
            <dt>Response SLA</dt><dd className="font-semibold">{pct(kpi.response)}</dd><dt>Arrival SLA</dt><dd className="font-semibold">{pct(kpi.arrival)}</dd>
            <dt>Restoration SLA</dt><dd className="font-semibold">{pct(kpi.restoration)}</dd><dt>เกิน SLA</dt><dd className="font-semibold">{kpi.breaches} งาน</dd></dl></Card>
          <Card title="Downtime (นาที/วัน)" className="lg:col-span-2"><div className="h-52"><ResponsiveContainer><LineChart data={kpi.daily}><CartesianGrid strokeDasharray="3 3" /><XAxis dataKey="date" fontSize={10} /><YAxis fontSize={11} allowDecimals={false} /><Tooltip /><Line dataKey="downtime" name="นาที" stroke="#dc2626" dot={false} /></LineChart></ResponsiveContainer></div></Card>
          <Card title="Pareto ประเภทความเสีย (30 วัน)" className="lg:col-span-3"><RankBars color="#0f766e" rows={kpi.byCategory.map((r) => ({ name: r.name, value: r.count }))} /></Card>
        </div>
      )}
    </>
  );
}
