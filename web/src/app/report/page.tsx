"use client";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Pick, fileCls, inputCls } from "@/components/ui";
import { SYMPTOM_TEMPLATES, activeAssets, assetById } from "@/lib/directory";
import { nowIso } from "@/lib/api";
import { HTTP } from "@/lib/mode";
import { MAX_ATTACHMENTS } from "@/lib/engine";
import { isActive } from "@/lib/workflow";
import { addMin, fromInput, toInput } from "@/lib/time";
import { readPhoto } from "@/lib/photo";
import type { MachineCondition } from "@/lib/types";

const DRAFT = "cmms-bm-draft-v2";
const AGO = [[0, "ตอนนี้"], [5, "5 นาทีก่อน"], [15, "15 นาทีก่อน"], [30, "30 นาทีก่อน"]] as const;

// Not the page's own `searchParams`: this page is built ahead of time, when nobody is signed in and there is no address to read.
export default function Report() { return <Suspense><FromLink /></Suspense>; }
// Another link starts another form.
function FromLink() { const params = useSearchParams(); return <Form key={params.toString()} query={{ asset: params.get("asset") ?? undefined, prev: params.get("prev") ?? undefined, no: params.get("no") ?? undefined }} />; }

interface Draft { assetId: string; symptom: string; cond: MachineCondition; safety: boolean; impact: string; qty: string; at: string }
const readDraft = (): Partial<Draft> | null => { try { return JSON.parse(localStorage.getItem(DRAFT) ?? "null"); } catch { return null; } };

function Form({ query }: { query: { asset?: string; prev?: string; no?: string } }) {
  // The shell shows pages only after sign-in, so this never runs on the server.
  const [draft] = useState(() => (query.asset ? null : readDraft())); const { act, wos, showError } = useApp();
  const [assetId, setAsset] = useState(query.asset ?? draft?.assetId ?? ""); const [symptom, setSymptom] = useState(draft?.symptom ?? ""); const [cond, setCond] = useState<MachineCondition>(draft?.cond ?? "stopped"); const [safety, setSafety] = useState(draft?.safety ?? false);
  const [ago, setAgo] = useState<number | "custom">(draft ? "custom" : 0); const [custom, setCustom] = useState(draft?.at ?? ""); const [impact, setImpact] = useState(draft?.impact ?? ""); const [qty, setQty] = useState(draft?.qty ?? "");
  const [photos, setPhotos] = useState<{ name: string; dataUrl: string }[]>([]);
  const [draftMsg, setDraft] = useState(draft ? "เปิดร่างที่ยังไม่ได้ส่ง ตรวจเวลาอีกครั้งก่อนส่ง" : ""); const [done, setDone] = useState<string | null>(null); const [busy, setBusy] = useState(false); const [key] = useState(() => (HTTP ? crypto.randomUUID() : undefined));
  const asset = assetById(assetId); const openJobs = wos.filter((w) => w.type === "BM" && w.assetId === assetId && isActive(w.status));
  const happenedAt = () => (ago === "custom" ? fromInput(custom) : addMin(nowIso(), -ago));
  const saveDraft = () => { try { localStorage.setItem(DRAFT, JSON.stringify({ assetId, symptom, cond, safety, impact, qty, at: toInput(happenedAt()) })); setDraft(`บันทึกร่างในเครื่องนี้แล้ว ยังไม่ได้ส่ง${photos.length ? " (ไม่รวมรูป)" : ""}`); } catch { setDraft("บันทึกร่างไม่สำเร็จ"); } };
  const addPhotos = async (files: FileList | null) => {
    const list = [...(files ?? [])]; if (photos.length + list.length > MAX_ATTACHMENTS) return showError(new Error(`แนบได้ไม่เกิน ${MAX_ATTACHMENTS} รูป`));
    try { const read = await Promise.all(list.map(readPhoto)); setPhotos((p) => [...p, ...read]); } catch (e) { showError(e); }
  };
  const submit = async () => {
    setBusy(true);
    const r = await act({ type: "report", assetId, symptom, machineCondition: cond, safetyRisk: safety, happenedAt: happenedAt(), impactNote: impact, affectedQty: qty === "" ? undefined : Math.max(0, Number(qty)), previousId: query.asset === assetId ? query.prev : undefined, photos, key });
    setBusy(false); if (!r) return;
    try { localStorage.removeItem(DRAFT); } catch {} setDone(r.id!);
  };
  if (done) return <Card className="mx-auto max-w-lg text-center"><p className="text-4xl">✅</p><h2 className="mt-2 text-xl font-bold">ส่งแจ้งซ่อมแล้ว</h2><p className="my-2 font-mono text-2xl text-blue-800">{wos.find((w) => w.id === done)?.no ?? done}</p><p className="mb-4 text-sm text-slate-600">{cond === "stopped" || safety ? "แจ้งช่างที่เข้ากะและหัวหน้าบำรุงแล้ว" : "แจ้งหัวหน้าบำรุงแล้ว"}</p><Link href={`/work-orders/${done}`} className="inline-flex min-h-11 items-center rounded-lg bg-blue-700 px-4 text-sm font-medium text-white">ดูใบงาน</Link></Card>;
  return (
    <>
      <PageHeader title="แจ้งซ่อม (Breakdown)" sub={query.prev ? `เสียอีกหลังปิดใบ ${query.no ?? query.prev}` : "ช่องที่มี * จำเป็นต้องกรอก"} />
      <Card className="mx-auto max-w-xl">
        <div className="space-y-4">
          <div className="grid items-end gap-2 sm:grid-cols-[1fr_auto]">
            <Field label="เครื่องจักร *"><Pick value={assetId} onChange={setAsset} empty="— เลือกเครื่อง —" options={activeAssets().map((a) => [a.id, `${a.code} · ${a.name}`])} /></Field>
            {!HTTP && <Btn variant="ghost" onClick={() => setAsset("a1")}>📷 จำลองสแกน QR</Btn>}
          </div>
          {asset && <p className="rounded bg-slate-50 p-2 text-sm text-slate-600">{asset.line} · {asset.area} · ความสำคัญ {asset.criticality}</p>}
          {openJobs.length > 0 && <div className="rounded border border-amber-300 bg-amber-50 p-2 text-sm text-amber-900">เครื่องนี้มีใบแจ้งซ่อมเปิดอยู่แล้ว ถ้าเป็นอาการเดียวกันไม่ต้องแจ้งซ้ำ: {openJobs.map((w) => <Link key={w.id} href={`/work-orders/${w.id}`} className="mr-2 underline">{w.no} {w.title}</Link>)}</div>}
          <fieldset><legend className="mb-1 text-sm font-medium">สภาพเครื่อง *</legend>
            <div className="grid grid-cols-3 gap-2">{([["stopped", "หยุดทำงาน"], ["abnormal", "ทำงานแต่ผิดปกติ"], ["degraded", "ประสิทธิภาพลดลง"]] as const).map(([v, l]) => (
              <button key={v} type="button" aria-pressed={cond === v} onClick={() => setCond(v)} className={`min-h-12 rounded-lg border px-2 text-sm ${cond === v ? "border-blue-700 bg-blue-50 font-semibold text-blue-900" : "border-slate-300"}`}>{l}</button>))}</div></fieldset>
          <fieldset><legend className="mb-1 text-sm font-medium">{cond === "stopped" ? "เครื่องหยุดเมื่อ" : "พบเหตุเมื่อ"}</legend>
            <div className="flex flex-wrap gap-2">{AGO.map(([m, l]) => <button key={m} type="button" aria-pressed={ago === m} onClick={() => setAgo(m)} className={`min-h-11 rounded-lg border px-3 text-sm ${ago === m ? "border-blue-700 bg-blue-50 font-semibold text-blue-900" : "border-slate-300"}`}>{l}</button>)}
              <button type="button" aria-pressed={ago === "custom"} onClick={() => { setCustom(toInput(happenedAt())); setAgo("custom"); }} className={`min-h-11 rounded-lg border px-3 text-sm ${ago === "custom" ? "border-blue-700 bg-blue-50 font-semibold text-blue-900" : "border-slate-300"}`}>ระบุเอง</button></div>
            {ago === "custom" && <input aria-label="ระบุเวลา" type="datetime-local" value={custom} onChange={(e) => setCustom(e.target.value)} className={`${inputCls} mt-2`} />}</fieldset>
          <div><div className="mb-2 flex flex-wrap gap-2">{SYMPTOM_TEMPLATES.map((s) => <button key={s} type="button" onClick={() => setSymptom(s)} className="min-h-10 rounded-full border border-slate-300 px-3 text-xs hover:bg-slate-50">{s}</button>)}</div>
            <Field label="อาการ *"><textarea value={symptom} onChange={(e) => setSymptom(e.target.value)} rows={3} className={`${inputCls} py-2`} placeholder="อธิบายอาการสั้น ๆ" /></Field></div>
          <label className="flex min-h-12 items-center gap-3 rounded-lg border border-red-200 bg-red-50 px-3 text-sm"><input type="checkbox" checked={safety} onChange={(e) => setSafety(e.target.checked)} className="size-5" />มีความเสี่ยงด้านความปลอดภัย / สิ่งแวดล้อม</label>
          {safety && <p className="rounded bg-red-100 p-2 text-xs text-red-900">ให้หยุดเครื่องและทำตามขั้นตอน EHS ทันที ไม่ต้องรอ SLA ระบบเป็นเพียงที่บันทึก ไม่ได้ยืนยันว่าเครื่องปลอดภัย</p>}
          <details className="rounded-lg border border-slate-200 p-3" open={photos.length > 0 || undefined}><summary className="min-h-6 cursor-pointer text-sm font-medium">เพิ่มรูปและผลกระทบ (ไม่บังคับ)</summary>
            <div className="mt-3 space-y-3">
              <Field label="รูปถ่าย (JPG, PNG, WebP ไม่เกิน 10 MB)"><input type="file" accept="image/jpeg,image/png,image/webp" multiple onChange={(e) => { addPhotos(e.target.files).finally(() => { e.target.value = ""; }); }} className={fileCls} /></Field>
              {/* eslint-disable-next-line @next/next/no-img-element -- in-browser data URLs */}
              {photos.length > 0 && <div className="grid grid-cols-4 gap-2">{photos.map((p, i) => <button key={i} type="button" aria-label={`ลบรูป ${p.name}`} onClick={() => setPhotos(photos.filter((_, j) => j !== i))} className="relative"><img src={p.dataUrl} alt={p.name} className="aspect-square w-full rounded object-cover" /><span className="absolute right-1 top-1 rounded bg-black/70 px-1.5 text-white">✕</span></button>)}</div>}
              <Field label="ผลกระทบการผลิต"><input value={impact} onChange={(e) => setImpact(e.target.value)} className={inputCls} /></Field>
              <Field label="จำนวนที่กระทบ (ชิ้น)"><input type="number" min={0} value={qty} onChange={(e) => setQty(e.target.value)} className={inputCls} /></Field>
            </div></details>
          <div className="flex gap-2"><Btn className="flex-1" disabled={busy || !assetId || !symptom.trim() || (ago === "custom" && !custom)} onClick={submit}>ส่งแจ้งซ่อม</Btn><Btn variant="ghost" disabled={ago === "custom" && !custom} onClick={saveDraft}>บันทึกร่าง</Btn></div>
          {draftMsg && <p role="status" className="text-xs text-slate-600">{draftMsg}</p>}
        </div>
      </Card>
    </>
  );
}
