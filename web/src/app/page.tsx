"use client";
import Link from "next/link";
import { Bar, BarChart, CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useApp } from "@/components/AppProvider";
import { Card, PageHeader, PriorityBadge, RankBars, SLA_TEXT, Stat, StatusBadge, Table } from "@/components/ui";
import { ASSETS, PARTS, assetById } from "@/mock/data";
import { computeSla, fmtMin } from "@/lib/sla";
import { computeKpi } from "@/lib/kpi";
import { assetStatus, isCrew, isUrgent } from "@/lib/engine";
import { UNOWNED, isActive } from "@/lib/workflow";

export default function Dashboard() {
  const { user, wos, now, roles, db } = useApp();
  const open = wos.filter((w) => isActive(w.status));
  const down = ASSETS.filter((a) => assetStatus(a.id, wos) === "stopped");
  const bm = open.filter((w) => w.type === "BM");
  const risky = bm.filter((w) => computeSla(w, now).some((m) => ["escalated", "breached"].includes(m.state) && !m.done));
  const technician = user?.role === "technician"; const operator = user?.role === "operator";
  const mine = technician ? open.filter((w) => isCrew(w, user.id)) : operator ? wos.filter((w) => w.reporter === user.id && (isActive(w.status) || w.status === "Restored")) : open;
  const grabs = technician && db.onDuty.includes(user.id) ? open.filter((w) => UNOWNED.includes(w.status) && isUrgent(w)) : [];
  const kpi = computeKpi(wos, ASSETS, { days: 30 }, now); const pct = (v: number | null) => (v === null ? "—" : `${v}%`);
  const showMgmt = user && ["manager", "supervisor", "admin", "viewer"].some((r) => roles.includes(r as never));
  return (
    <>
      <PageHeader title="แดชบอร์ด" sub={`มุมมอง: ${user?.name}`} />
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="เครื่องที่หยุดอยู่ตอนนี้" value={down.length} tone={down.length ? "red" : "green"} sub={down.map((d) => d.name).join(", ") || "—"} />
        <Stat label="ใบสั่งงานที่เปิดอยู่" value={open.length} sub={`BM ${bm.length} · PM ${open.filter((w) => w.type === "PM").length}`} />
        <Stat label="เสี่ยง/เกิน SLA" value={risky.length} tone={risky.length ? "amber" : "green"} sub="ถึง 80% ของเป้าหมาย" />
        <Stat label="อะไหล่ต่ำกว่าขั้นต่ำ" value={PARTS.filter((p) => p.stock < p.min).length} tone="amber" sub="ดูหน้าอะไหล่/คลัง" />
      </div>
      {grabs.length > 0 && <div className="mt-4 rounded-xl border-2 border-red-500 bg-red-50 p-4"><h2 className="font-semibold text-red-800">งานด่วน ยังไม่มีคนรับ</h2><ul className="mt-2 space-y-2">{grabs.map((w) => <li key={w.id}><Link href={`/work-orders/${w.id}`} className="flex min-h-11 items-center justify-between gap-3 rounded-lg bg-white px-3 py-2 text-sm"><span>{assetById(w.assetId)?.name} · {w.title}</span><b className="shrink-0 text-blue-700">เปิดเพื่อรับงาน →</b></Link></li>)}</ul></div>}
      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <Card title={technician ? "งานของฉัน" : operator ? "ใบที่ฉันแจ้ง" : "งานที่ต้องจับตา"}>
          <Table head={["เลขที่", "เครื่อง", "P", "สถานะ / SLA"]} rows={mine.slice(0, 7).map((w) => {
            const worst = computeSla(w, now).find((m) => !m.done && m.state !== "ok");
            return [<Link key="n" className="whitespace-nowrap text-blue-700" href={`/work-orders/${w.id}`}>{w.no}</Link>, assetById(w.assetId)?.name, <PriorityBadge key="p" p={w.priority} />, <span key="s"><StatusBadge s={w.status} />{worst && <span className="mt-1 block text-xs text-slate-600">{worst.label}: {SLA_TEXT[worst.state]}</span>}</span>];
          })} />
        </Card>
        <Card title="จำนวน Breakdown ต่อวัน (30 วัน)">
          <div className="h-56"><ResponsiveContainer><BarChart data={kpi.daily}><CartesianGrid strokeDasharray="3 3" /><XAxis dataKey="date" fontSize={10} /><YAxis fontSize={11} allowDecimals={false} /><Tooltip /><Bar dataKey="breakdowns" name="ครั้ง" fill="#1d4ed8" /></BarChart></ResponsiveContainer></div>
        </Card>
      </div>
      {showMgmt && (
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
