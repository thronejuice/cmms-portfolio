"use client";
import { useState } from "react";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader, Pick, RankBars, Stat } from "@/components/ui";
import { ASSETS, LINES } from "@/lib/directory";
import { api } from "@/lib/api";
import { reportFile } from "@/lib/http";
import { HTTP } from "@/lib/mode";
import { useLoad } from "@/lib/useLoad";
import { downloadCsv, workOrdersCsv } from "@/lib/csv";
import { fmtMin } from "@/lib/sla";
import { REPEAT_DAYS } from "@/lib/engine";
import { plantDay } from "@/lib/time";

const pct = (v: number | null) => (v === null ? "—" : `${Math.round(v)}%`); const min = (v: number | null) => (v === null ? "—" : fmtMin(v));
/** Change against the period before. Colour says better or worse, and the words say it too. */
function Delta({ cur, prev, show, up }: { cur: number | null; prev: number | null; show: (n: number) => string; up: "good" | "bad" }) {
  if (cur === null || prev === null) return <>ไม่มีช่วงก่อนให้เทียบ</>;
  const d = cur - prev; if (Math.abs(d) < 0.5) return <>เท่าช่วงก่อน</>;
  const good = (d > 0) === (up === "good");
  return <span className={good ? "text-green-700" : "text-red-700"}>{d > 0 ? "▲" : "▼"} {show(Math.abs(d))} {good ? "ดีขึ้น" : "แย่ลง"}</span>;
}
const Bars = ({ data, x, y, name, fill }: { data: object[]; x: string; y: string; name: string; fill: string }) => (
  <div className="h-60"><ResponsiveContainer><BarChart data={data}><CartesianGrid strokeDasharray="3 3" vertical={false} /><XAxis dataKey={x} fontSize={11} /><YAxis fontSize={11} allowDecimals={y === "hours"} /><Tooltip /><Bar dataKey={y} name={name} fill={fill} /></BarChart></ResponsiveContainer></div>);

export default function Analytics() {
  const { now } = useApp(); const [days, setDays] = useState("30"); const [line, setLine] = useState(""); const [asset, setAsset] = useState(""); const [prio, setPrio] = useState("");
  const f = { days: Number(days), line, assetId: asset, priority: prio }; const { data, error } = useLoad(JSON.stringify([f, now]), () => api.kpi(f, now));
  if (!data) return error ? <p role="alert" className="text-red-800">{error}</p> : <p className="text-slate-500">กำลังโหลด…</p>;
  const { current: k, previous: p } = data; const any = p.count > 0;
  const vs = (cur: number | null, prev: number | null, show: (n: number) => string, up: "good" | "bad") => <Delta cur={cur} prev={any ? prev : null} show={show} up={up} />;
  const pts = (n: number) => `${Math.round(n)} จุด`; const jobs = (n: number) => `${n} งาน`;
  return (<><PageHeader title="รายงาน / KPI" sub={`คำนวณจากใบงาน BM ${k.count} ใบ (ไม่รวมใบปฏิเสธ/ยกเลิก/ซ้ำ) เทียบกับ ${days} วันก่อนหน้า`} action={HTTP ? <div className="flex gap-2">{(["xlsx", "pdf", "csv"] as const).map((x) => <a key={x} href={reportFile(x, f, now)} download className="inline-flex min-h-11 items-center rounded-lg border border-slate-300 bg-white px-4 text-sm font-medium text-slate-700 hover:bg-slate-50">{x.toUpperCase()}</a>)}</div>
    : <Btn variant="ghost" disabled={!k.count} onClick={() => downloadCsv(`bm-kpi-${days}d-${plantDay(now)}.csv`, workOrdersCsv(k.rows!, now))}>Export CSV</Btn>} />
    <div className="mb-4 grid grid-cols-2 gap-2 lg:grid-cols-4"><Pick value={days} onChange={setDays} empty={null} options={[["7", "7 วันล่าสุด"], ["14", "14 วันล่าสุด"], ["30", "30 วันล่าสุด"], ...(HTTP ? [["90", "90 วันล่าสุด"], ["365", "365 วันล่าสุด"]] as [string, string][] : [])]} />
      <Pick value={line} onChange={(v) => { setLine(v); setAsset(""); }} empty="ทุกไลน์" options={LINES} /><Pick value={asset} onChange={setAsset} empty="ทุกเครื่อง" options={ASSETS.filter((a) => !line || a.line === line).map((a) => [a.id, a.name])} /><Pick value={prio} onChange={setPrio} empty="ทุก Priority" options={["P1", "P2", "P3", "P4"]} /></div>
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <Stat label="Breakdown" value={k.count} sub={vs(k.count, p.count, jobs, "bad")} /><Stat label="Downtime รวม" value={fmtMin(k.downtimeMin)} sub={vs(k.downtimeMin, p.downtimeMin, fmtMin, "bad")} /><Stat label="MTTR (เวลาซ่อมจริง)" value={min(k.mttrMin)} sub={vs(k.mttrMin, p.mttrMin, fmtMin, "bad")} /><Stat label="MTBF (เวลาปฏิทิน)" value={k.mtbfHours === null ? "—" : `${Math.round(k.mtbfHours)} ชม.`} sub={vs(k.mtbfHours, p.mtbfHours, (n) => `${Math.round(n)} ชม.`, "good")} />
      <Stat label="Response SLA" value={pct(k.response)} sub={vs(k.response, p.response, pts, "good")} /><Stat label="Arrival SLA" value={pct(k.arrival)} sub={vs(k.arrival, p.arrival, pts, "good")} /><Stat label="Restoration SLA" value={pct(k.restoration)} sub={vs(k.restoration, p.restoration, pts, "good")} /><Stat label="งานที่เกิน SLA" value={k.breaches} tone={k.breaches ? "red" : "green"} sub={vs(k.breaches, p.breaches, jobs, "bad")} />
      <Stat label="รับทราบเฉลี่ย" value={min(k.avgResponse)} sub={vs(k.avgResponse, p.avgResponse, fmtMin, "bad")} /><Stat label="กู้คืนเฉลี่ย" value={min(k.avgRestoration)} sub={vs(k.avgRestoration, p.avgRestoration, fmtMin, "bad")} /><Stat label={`เครื่องที่เสียซ้ำใน ${REPEAT_DAYS} วัน`} value={pct(k.repeatRate)} sub={vs(k.repeatRate, p.repeatRate, pts, "bad")} /></div>
    <div className="mt-4 grid gap-4 lg:grid-cols-2">
      <Card title="Downtime ต่อไลน์ (ชม.)"><Bars data={k.byLine} x="line" y="hours" name="ชม." fill="#dc2626" /></Card>
      <Card title="Breakdown ต่อวัน"><Bars data={k.daily} x="date" y="breakdowns" name="ครั้ง" fill="#1d4ed8" /></Card>
      <Card title="Pareto ประเภทความเสีย"><RankBars color="#0f766e" rows={k.byCategory.map((r) => ({ name: r.name, value: r.count }))} /></Card>
      <Card title="Pareto สาเหตุราก"><RankBars color="#0f766e" rows={k.byCause.map((r) => ({ name: r.name, value: r.count }))} /></Card>
      <Card title="เครื่องที่ downtime สูงสุด (ชม.)" className="lg:col-span-2"><RankBars color="#dc2626" rows={k.byAsset.slice(0, 5).map((a) => ({ name: a.name, value: a.hours, note: `${a.count} ครั้ง` }))} /></Card>
    </div>
    <Card title="นิยาม" className="mt-4"><ul className="list-inside list-disc space-y-1 text-sm text-slate-600"><li>Downtime: เครื่องหยุดจริง จนหัวหน้าฝ่ายผลิตยืนยัน เครื่องที่ยังเดินอยู่ไม่นับ</li><li>MTTR: เวลาในสถานะวิเคราะห์และซ่อม ไม่รวมช่วงรอและทดสอบ</li><li>MTBF: ประมาณจากเวลาปฏิทิน (จำนวนเครื่อง × ช่วงเวลา − downtime) ÷ จำนวน breakdown</li><li>SLA นับ 24 ชม. งานที่กำลังนับและยังไม่เกินจะไม่รวมในเปอร์เซ็นต์</li></ul></Card></>);
}
