"use client";
import { use, useState } from "react";
import { QRCodeSVG } from "qrcode.react";
import Link from "next/link";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader, PriorityBadge, StatusBadge, Table } from "@/components/ui";
import { FILES, METERS } from "@/mock/data";
import { ASSETS } from "@/lib/directory";
import { AssetForm } from "@/components/AssetForm";
import { api } from "@/lib/api";
import { HTTP } from "@/lib/mode";
import { useLoad } from "@/lib/useLoad";
import { assetStatus } from "@/lib/engine";
import { downtimeMin, fmtMin } from "@/lib/sla";
import { isActive, isVoid } from "@/lib/workflow";

const ST = { running: "🟢 เดินเครื่อง", stopped: "🔴 หยุด", maintenance: "🟡 ซ่อมบำรุง" };

const PAGE = 100;
export default function AssetDetail({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params); const { wos, now, may, db } = useApp(); const [editing, setEditing] = useState(false); const a = ASSETS.find((x) => x.id === id); const [limit, setLimit] = useState(PAGE);
  const { data } = useLoad(JSON.stringify([id, limit, now]), () => api.jobs({ assetId: id, limit }));
  if (!a) return <p>ไม่พบเครื่อง</p>;
  const hist = data?.rows ?? []; const left = (data?.total ?? 0) - hist.length; const bm = hist.filter((w) => w.type === "BM" && !isVoid(w.status));
  return (<><PageHeader title={a.name} sub={a.code} action={db.me?.permissions.includes("master.write") && !editing && <Btn variant="ghost" onClick={() => setEditing(true)}>แก้ไขเครื่อง</Btn>} />
    {editing && <AssetForm id={id} openJobs={wos.filter((w) => w.assetId === id && isActive(w.status)).length} onClose={() => setEditing(false)} />}
    <div className="grid gap-4 lg:grid-cols-3">
      <Card title="โปรไฟล์"><dl className="space-y-1 text-sm"><div>ไลน์: {a.line}</div><div>ผู้ผลิต: {a.manufacturer} {a.model}</div><div>ติดตั้ง: {a.installed}</div><div>ความสำคัญ: {a.criticality}</div><div>Breakdown{left > 0 ? ` (${hist.length} ใบล่าสุด)` : ""}: {bm.length} ครั้ง · downtime {fmtMin(bm.reduce((n, w) => n + downtimeMin(w, now), 0))}</div><div>สถานะ: {a.retired ? "⚪ เลิกใช้งาน" : ST[assetStatus(a.id, wos)]}</div></dl>
        {/* The page only renders in the browser, after sign-in, so the address is known. */}
        <figure className="mt-3 w-fit text-center"><QRCodeSVG value={`${window.location.origin}/q/${encodeURIComponent(a.qr ?? a.code)}`} size={128} marginSize={2} title={`QR ของ ${a.code}`} /><figcaption className="font-mono text-xs text-slate-600">{a.code}</figcaption></figure>
        {!a.retired && may("/report") && <Link href={`/report?asset=${a.id}`} className="mt-3 inline-flex min-h-11 items-center rounded-lg bg-orange-600 px-4 text-sm font-semibold text-white">แจ้งซ่อมเครื่องนี้</Link>}</Card>
      <Card title="ประวัติงาน" className="lg:col-span-2"><Table head={["เลขที่", "ประเภท", "อาการ", "P", "สถานะ"]} rows={hist.map((w) => [<Link key="n" className="text-blue-700" href={`/work-orders/${w.id}`}>{w.no}</Link>, w.type, w.title, <PriorityBadge key="p" p={w.priority} />, <StatusBadge key="s" s={w.status} />])} />{data && hist.length === 0 && <p className="p-3 text-sm text-slate-500">ยังไม่มีประวัติ</p>}{left > 0 && <Btn variant="ghost" className="mt-3" onClick={() => setLimit(limit + PAGE)}>แสดงเพิ่ม (เหลือ {left})</Btn>}</Card>
      {!HTTP && <><Card title="มิเตอร์"><ul className="text-sm">{METERS.filter((m) => m.asset === a.id).map((m) => <li key={m.id}>{m.name}: {m.value.toLocaleString()} {m.unit}</li>)}</ul></Card>
      <Card title="เอกสาร"><ul className="text-sm">{FILES.filter((f) => f.asset === a.id).map((f) => <li key={f.name}>📄 {f.name}</li>)}</ul></Card></>}
    </div></>);
}
