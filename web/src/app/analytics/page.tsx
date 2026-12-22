"use client";
import { useState } from "react";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader, Pick, RankBars, Stat } from "@/components/ui";
import { ASSETS, LINES } from "@/mock/data";
import { computeKpi } from "@/lib/kpi";
import { downloadCsv, workOrdersCsv } from "@/lib/csv";
import { fmtMin } from "@/lib/sla";
import { REPEAT_DAYS } from "@/lib/engine";
import { plantDay } from "@/lib/time";

const pct = (v: number | null) => (v === null ? "—" : `${Math.round(v)}%`); const min = (v: number | null) => (v === null ? "—" : fmtMin(v));
const Bars = ({ data, x, y, name, fill }: { data: object[]; x: string; y: string; name: string; fill: string }) => (
  <div className="h-60"><ResponsiveContainer><BarChart data={data}><CartesianGrid strokeDasharray="3 3" vertical={false} /><XAxis dataKey={x} fontSize={11} /><YAxis fontSize={11} allowDecimals={y === "hours"} /><Tooltip /><Bar dataKey={y} name={name} fill={fill} /></BarChart></ResponsiveContainer></div>);

export default function Analytics() {
  const { wos, now } = useApp(); const [days, setDays] = useState("30"); const [line, setLine] = useState(""); const [asset, setAsset] = useState(""); const [prio, setPrio] = useState("");
  const k = computeKpi(wos, ASSETS, { days: Number(days), line, assetId: asset, priority: prio }, now);
  return (<><PageHeader title="รายงาน / KPI" sub={`คำนวณจากใบงาน BM ${k.count} ใบ (ไม่รวมใบปฏิเสธ/ยกเลิก/ซ้ำ)`} action={<Btn variant="ghost" disabled={!k.count} onClick={() => downloadCsv(`bm-kpi-${days}d-${plantDay(now)}.csv`, workOrdersCsv(k.rows, now))}>Export CSV</Btn>} />
    <div className="mb-4 grid grid-cols-2 gap-2 lg:grid-cols-4"><Pick value={days} onChange={setDays} empty={null} options={[["7", "7 วันล่าสุด"], ["14", "14 วันล่าสุด"], ["30", "30 วันล่าสุด"]]} />
      <Pick value={line} onChange={(v) => { setLine(v); setAsset(""); }} empty="ทุกไลน์" options={LINES} /><Pick value={asset} onChange={setAsset} empty="ทุกเครื่อง" options={ASSETS.filter((a) => !line || a.line === line).map((a) => [a.id, a.name])} /><Pick value={prio} onChange={setPrio} empty="ทุก Priority" options={["P1", "P2", "P3", "P4"]} /></div>
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <Stat label="Breakdown" value={k.count} /><Stat label="Downtime รวม" value={fmtMin(k.downtimeMin)} /><Stat label="MTTR (เวลาซ่อมจริง)" value={min(k.mttrMin)} /><Stat label="MTBF (เวลาปฏิทิน)" value={k.mtbfHours === null ? "—" : `${Math.round(k.mtbfHours)} ชม.`} />
      <Stat label="Response SLA" value={pct(k.response)} /><Stat label="Arrival SLA" value={pct(k.arrival)} /><Stat label="Restoration SLA" value={pct(k.restoration)} /><Stat label="งานที่เกิน SLA" value={k.breaches} tone={k.breaches ? "red" : "green"} />
      <Stat label="รับทราบเฉลี่ย" value={min(k.avgResponse)} /><Stat label="กู้คืนเฉลี่ย" value={min(k.avgRestoration)} /><Stat label={`เครื่องที่เสียซ้ำใน ${REPEAT_DAYS} วัน`} value={pct(k.repeatRate)} /></div>
    <div className="mt-4 grid gap-4 lg:grid-cols-2">
      <Card title="Downtime ต่อไลน์ (ชม.)"><Bars data={k.byLine} x="line" y="hours" name="ชม." fill="#dc2626" /></Card>
      <Card title="Breakdown ต่อวัน"><Bars data={k.daily} x="date" y="breakdowns" name="ครั้ง" fill="#1d4ed8" /></Card>
      <Card title="Pareto ประเภทความเสีย"><RankBars color="#0f766e" rows={k.byCategory.map((r) => ({ name: r.name, value: r.count }))} /></Card>
      <Card title="Pareto สาเหตุราก"><RankBars color="#0f766e" rows={k.byCause.map((r) => ({ name: r.name, value: r.count }))} /></Card>
      <Card title="เครื่องที่ downtime สูงสุด (ชม.)" className="lg:col-span-2"><RankBars color="#dc2626" rows={k.byAsset.slice(0, 5).map((a) => ({ name: a.name, value: a.hours, note: `${a.count} ครั้ง` }))} /></Card>
    </div>
    <Card title="นิยาม" className="mt-4"><ul className="list-inside list-disc space-y-1 text-sm text-slate-600"><li>Downtime: เครื่องหยุดจริง จนหัวหน้าฝ่ายผลิตยืนยัน เครื่องที่ยังเดินอยู่ไม่นับ</li><li>MTTR: เวลาในสถานะวิเคราะห์และซ่อม ไม่รวมช่วงรอและทดสอบ</li><li>MTBF: ประมาณจากเวลาปฏิทิน (จำนวนเครื่อง × ช่วงเวลา − downtime) ÷ จำนวน breakdown</li><li>SLA นับ 24 ชม. งานที่กำลังนับและยังไม่เกินจะไม่รวมในเปอร์เซ็นต์</li></ul></Card></>);
}
