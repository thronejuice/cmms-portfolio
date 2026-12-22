"use client";
import Link from "next/link";
import { useState } from "react";
import { AssetForm } from "@/components/AssetForm";
import { Btn, Card, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { useApp } from "@/components/AppProvider";
import { ASSETS, LINES } from "@/lib/directory";
import { HTTP } from "@/lib/mode";
import { assetStatus } from "@/lib/engine";
const ST = { running: "🟢 เดินเครื่อง", stopped: "🔴 หยุด", maintenance: "🟡 ซ่อมบำรุง" };
export default function Assets() {
  const { wos, db } = useApp(); const [q, setQ] = useState(""); const [line, setLine] = useState(""); const [adding, setAdding] = useState(false);
  const rows = ASSETS.filter((a) => (!line || a.line === line) && `${a.code} ${a.name} ${a.manufacturer} ${a.model}`.toLowerCase().includes(q.trim().toLowerCase()));
  return (<><PageHeader title="เครื่องจักร (Assets)" sub={`${rows.length} เครื่อง${HTTP ? "" : " · รหัสรูปแบบ plant-area-line-running · QR ชี้ไปหน้าเครื่องนี้"}`} action={db.me?.permissions.includes("master.write") && !adding && <Btn onClick={() => setAdding(true)}>เพิ่มเครื่องจักร</Btn>} />
    {adding && <AssetForm onClose={() => setAdding(false)} />}
    <Card><div className="mb-3 grid gap-2 sm:grid-cols-2 lg:max-w-2xl"><input aria-label="ค้นหาเครื่อง" value={q} onChange={(e) => setQ(e.target.value)} placeholder="ค้นหา รหัส / ชื่อ / ผู้ผลิต / รุ่น" className={inputCls} /><Pick value={line} onChange={setLine} empty="ทุกไลน์" options={LINES} /></div>
      <Table head={["รหัส", "ชื่อ", "ไลน์", "ความสำคัญ", "สถานะ"]} rows={rows.map((a) => [<Link key="c" className="font-mono text-blue-700" href={`/assets/${a.id}`}>{a.code}</Link>, a.name, a.line, a.criticality, a.retired ? "⚪ เลิกใช้งาน" : ST[assetStatus(a.id, wos)]])} />{!rows.length && <p className="p-3 text-sm text-slate-500">{ASSETS.length ? "ไม่พบเครื่องตามตัวกรองนี้" : "ยังไม่มีเครื่องจักร"}</p>}</Card></>);
}
