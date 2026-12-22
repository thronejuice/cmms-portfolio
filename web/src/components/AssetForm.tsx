"use client";
import Link from "next/link";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, Pick, inputCls } from "@/components/ui";
import { call, get, reloadDirectory } from "@/lib/http";
import { useLoad } from "@/lib/useLoad";

type Api = components["schemas"]; type Asset = Api["Asset"]; type Place = Api["Place"];
const lineLabel = (l: { plant_code: string; area_code: string | null; code: string; name: string }) => `${l.plant_code}-${l.area_code}-${l.code} ${l.name}`;

/** Adds machines one after another, or changes one. The code and the QR label never change, because they are on the machine. */
export function AssetForm({ id, openJobs = 0, onClose }: { id?: string; openJobs?: number; onClose: () => void }) {
  const { data, error } = useLoad(id ?? "new", async () => { const [lines, asset] = await Promise.all([get<{ items: Place[] }>("/lines"), id ? get<Asset>(`/assets/${id}`) : undefined]); return { lines: lines.items, asset }; });
  if (!data) return <Card className="mb-4"><p className={error ? "text-sm text-red-800" : "text-sm text-slate-500"}>{error ?? "กำลังโหลด…"}</p></Card>;
  if (!data.lines.length && !data.asset) return <Card className="mb-4"><p className="text-sm">ต้องมีไลน์ก่อนจึงเพิ่มเครื่องได้ <Link href="/locations" className="text-blue-700 underline">ไปเพิ่มโรงงาน พื้นที่ และไลน์</Link></p></Card>;
  return <Inner {...data} openJobs={openJobs} onClose={onClose} />;
}

function Inner({ lines, asset, openJobs, onClose }: { lines: Place[]; asset?: Asset; openJobs: number; onClose: () => void }) {
  const { refresh, showError } = useApp(); const [busy, setBusy] = useState(false); const [added, setAdded] = useState<Asset | null>(null);
  const [v, setV] = useState({ line_id: asset?.line_id ?? (lines.length === 1 ? lines[0].id : ""), name: asset?.name ?? "", criticality: asset?.criticality ?? "", manufacturer: asset?.manufacturer ?? "", model: asset?.model ?? "", serial_no: asset?.serial_no ?? "", installed_on: asset?.installed_on ?? "" });
  const set = (k: keyof typeof v) => (x: string) => setV({ ...v, [k]: x });
  const options = lines.map((l): [string, string] => [l.id, lineLabel(l)]);
  // The line of a retired machine may be closed.
  if (asset && !lines.some((l) => l.id === asset.line_id)) options.push([asset.line_id, `${lineLabel({ ...asset, code: asset.line_code, name: asset.line_name })} (ปิดใช้งาน)`]);
  const send = async (body: object) => {
    setBusy(true);
    try {
      const saved = asset ? await call<Asset>("PATCH", `/assets/${asset.id}`, body) : await call<Asset>("POST", "/assets", body);
      reloadDirectory(); await refresh();
      if (asset) return onClose();
      setAdded(saved); setV({ ...v, name: "", serial_no: "" });
    } catch (e) { showError(e); }
    setBusy(false);
  };
  const retire = () => { if (window.confirm(`เลิกใช้งาน ${asset!.name}?${openJobs ? ` ยังมีใบงานเปิดอยู่ ${openJobs} ใบ ซึ่งจะทำต่อได้ตามปกติ` : ""} หลังจากนี้จะแจ้งซ่อมเครื่องนี้ไม่ได้ ประวัติยังอยู่`)) send({ is_active: false }); };
  return (<Card title={asset ? `แก้ไข ${asset.asset_code}` : "เพิ่มเครื่องจักร"} className="mb-4">
    {added && <p role="status" className="mb-3 rounded bg-green-50 p-2 text-sm text-green-900">เพิ่ม {added.name} แล้ว รหัส <Link href={`/assets/${added.id}`} className="font-mono text-blue-700 underline">{added.asset_code}</Link> (เปิดเพื่อพิมพ์ QR) เพิ่มเครื่องถัดไปได้เลย</p>}
    <form onSubmit={(e) => { e.preventDefault(); send(v); }} className="space-y-3"><div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <Field label="ไลน์ *" hint={asset ? "ย้ายไลน์แล้ว รหัสและ QR ยังเหมือนเดิม" : "ระบบออกรหัสเครื่องจากไลน์นี้"}><Pick value={v.line_id} onChange={set("line_id")} options={options} /></Field>
      <Field label="ชื่อเครื่อง *"><input value={v.name} maxLength={100} onChange={(e) => set("name")(e.target.value)} className={inputCls} /></Field>
      <Field label="ความสำคัญ *"><Pick value={v.criticality} onChange={set("criticality")} options={[["A", "A หยุดแล้วไลน์หยุด"], ["B", "B กระทบบางส่วน"], ["C", "C มีเครื่องทดแทน"]]} /></Field>
      <Field label="ผู้ผลิต"><input value={v.manufacturer} maxLength={100} onChange={(e) => set("manufacturer")(e.target.value)} className={inputCls} /></Field>
      <Field label="รุ่น"><input value={v.model} maxLength={100} onChange={(e) => set("model")(e.target.value)} className={inputCls} /></Field>
      <Field label="Serial No."><input value={v.serial_no} maxLength={100} onChange={(e) => set("serial_no")(e.target.value)} className={inputCls} /></Field>
      <Field label="วันที่ติดตั้ง"><input type="date" value={v.installed_on} onChange={(e) => set("installed_on")(e.target.value)} className={inputCls} /></Field></div>
      <div className="flex flex-wrap gap-2"><Btn type="submit" disabled={busy || !v.line_id || !v.name.trim() || !v.criticality}>{asset ? "บันทึก" : "เพิ่มเครื่อง"}</Btn><Btn type="button" variant="ghost" onClick={onClose}>{asset ? "ยกเลิก" : "ปิด"}</Btn>
        {asset && (asset.is_active ? <Btn type="button" variant="ghost" className="sm:ml-auto" disabled={busy} onClick={retire}>เลิกใช้งานเครื่องนี้</Btn> : <Btn type="button" variant="ghost" className="sm:ml-auto" disabled={busy} onClick={() => send({ is_active: true })}>นำกลับมาใช้งาน</Btn>)}</div>
    </form></Card>);
}
