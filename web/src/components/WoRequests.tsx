"use client";
import Link from "next/link";
import { useState } from "react";
import { useApp } from "./AppProvider";
import { Btn, Card, Field, Pick, inputCls } from "./ui";
import { activeAssets, userName } from "@/lib/directory";
import { authorityFor, canAskHelp, canComment, canRecord, duplicatesOf } from "@/lib/engine";
import { isCancellable, isVoid } from "@/lib/workflow";
import { HTTP } from "@/lib/mode";
import { fmtDateTime, fromInput, toInput } from "@/lib/time";
import type { WorkOrder } from "@/lib/types";

type P = { wo: WorkOrder };

/** A ghost button that opens a one-line reason form. */
function Ask({ button, label, confirm, onSend }: { button: string; label: string; confirm: string; onSend: (reason: string) => Promise<unknown> }) {
  const [open, setOpen] = useState(false); const [text, setText] = useState("");
  if (!open) return <Btn variant="ghost" onClick={() => setOpen(true)}>{button}</Btn>;
  return <div className="w-full space-y-3 rounded-lg border border-slate-300 bg-slate-50 p-3"><Field label={`${label} *`}><input autoFocus value={text} onChange={(e) => setText(e.target.value)} className={inputCls} /></Field>
    <div className="flex gap-2"><Btn disabled={!text.trim()} onClick={async () => { if (await onSend(text)) { setOpen(false); setText(""); } }}>{confirm}</Btn><Btn variant="ghost" onClick={() => setOpen(false)}>ไม่ทำ</Btn></div></div>;
}

/** Shown before a job is cancelled or rejected while other reports count on it. */
export function DropWarning({ wo }: P) {
  const { wos } = useApp(); const copies = duplicatesOf(wo, wos);
  if (copies.length === 0) return null;
  return <div role="note" className="rounded border border-red-300 bg-red-50 p-2 text-sm text-red-900"><p><b>มี {copies.length} ใบที่ปิดไปเพราะซ้ำกับใบนี้</b>: {copies.map((id) => <Link key={id} href={`/work-orders/${id}`} className="mr-2 whitespace-nowrap font-mono underline">{wo.nos?.[id] ?? id}</Link>)}</p>
    <p>ถ้ายกเลิกหรือปฏิเสธใบนี้ จะไม่มีใครตามอาการจากใบเหล่านั้นต่อ ถ้าเครื่องยังเสีย ให้เก็บใบนี้ไว้ หรือแจ้งใบใหม่ก่อน</p></div>;
}

/** Open requests on this job, with the answer buttons for whoever may answer. */
export function RequestBanners({ wo }: P) {
  const { user, db, now, act } = useApp(); const sup = !!authorityFor(db, user!.id, now, ["supervisor"], wo); const prod = !!authorityFor(db, user!.id, now, ["prod_supervisor"], wo);
  const editEta = wo.status === "WaitingParts" && canRecord(db, wo, user!.id, now); const [eta, setEta] = useState("");
  const paused = wo.pauses?.find((p) => !p.end);
  const box = "space-y-2 rounded-lg border p-3 text-sm";
  return (<>
    {wo.help && <div className={`${box} border-orange-300 bg-orange-50`}><p><b>{userName(wo.help.by)} {wo.help.kind === "help" ? "ขอคนช่วย" : "ขอส่งต่องาน"}</b>: {wo.help.reason}</p>{sup && <p className="text-slate-600">เลือกช่างด้านล่างแล้วบันทึก คำขอจะปิดให้เอง</p>}
      {(sup || wo.help.by === user!.id) && <Btn variant="ghost" onClick={() => act({ type: "closeHelp", id: wo.id }, "ปิดคำขอแล้ว")}>{wo.help.by === user!.id ? "ถอนคำขอ" : "ปิดคำขอโดยไม่เปลี่ยนช่าง"}</Btn>}</div>}
    {wo.cancelRequest && <div className={`${box} border-orange-300 bg-orange-50`}><p><b>ผู้แจ้งขอยกเลิกใบนี้</b>: {wo.cancelRequest.reason}</p>
      {sup && <DropWarning wo={wo} />}
      {sup && <div className="flex flex-wrap gap-2"><Btn onClick={() => act({ type: "transition", id: wo.id, to: "Cancelled", reason: `ผู้แจ้งขอยกเลิก: ${wo.cancelRequest!.reason}` }, "ยกเลิกใบแล้ว")}>ยกเลิกใบตามคำขอ</Btn>
        <Ask button="ไม่ยกเลิก" label="เหตุผลที่ไม่ยกเลิก" confirm="แจ้งผู้ขอ" onSend={(reason) => act({ type: "declineCancel", id: wo.id, reason }, "แจ้งผู้ขอแล้ว")} /></div>}</div>}
    {wo.status === "WaitingParts" && <div className={`${box} border-amber-300 bg-amber-50`}><p><b>คาดว่าได้อะไหล่:</b> {wo.partsEta ? fmtDateTime(wo.partsEta) : "ยังไม่ระบุ"}{wo.partsEta && wo.partsEta <= now && " (ถึงเวลาแล้ว)"}</p>
      {editEta && <div className="flex flex-wrap items-end gap-2"><Field label={wo.partsEta ? "แก้เวลา" : "ระบุเวลา"}><input type="datetime-local" min={toInput(now)} value={eta} onChange={(e) => setEta(e.target.value)} className={inputCls} /></Field><Btn variant="ghost" disabled={!eta} onClick={async () => { if (await act({ type: "partsEta", id: wo.id, eta: fromInput(eta) }, "บันทึกเวลาแล้ว")) setEta(""); }}>บันทึกเวลา</Btn></div>}</div>}
    {wo.status === "WaitingProduction" && <div className={`${box} border-amber-300 bg-amber-50`}><p>{wo.productionReadyAt ? <><b>ฝ่ายผลิตพร้อมแล้ว</b> ตั้งแต่ {fmtDateTime(wo.productionReadyAt)} ช่างซ่อมต่อได้</> : <b>ช่างรอฝ่ายผลิตปล่อยเครื่อง</b>}</p>
      {prod && !wo.productionReadyAt && <Btn onClick={() => act({ type: "productionReady", id: wo.id }, "แจ้งช่างแล้ว")}>ฝ่ายผลิตพร้อมแล้ว</Btn>}
      {paused ? <p>⏸ หยุดนับ Restoration SLA ตั้งแต่ {fmtDateTime(paused.start)} อนุมัติโดย {paused.approvedBy}</p>
        : wo.pauseRequest ? <><p><b>{userName(wo.pauseRequest.by)} ขอหยุดนับ Restoration SLA</b> ตั้งแต่ {fmtDateTime(wo.pauseRequest.at)}: {wo.pauseRequest.reason}</p>
          {prod && wo.pauseRequest.by !== user!.id && <div className="flex flex-wrap gap-2"><Btn onClick={() => act({ type: "approvePause", id: wo.id }, "หยุดนับ SLA แล้ว")}>อนุมัติหยุดนับ</Btn>
            <Ask button="ไม่อนุมัติ" label="เหตุผลที่ไม่อนุมัติ" confirm="แจ้งช่าง" onSend={(reason) => act({ type: "declinePause", id: wo.id, reason }, "แจ้งช่างแล้ว")} /></div>}</>
        : HTTP && !wo.productionReadyAt && canRecord(db, wo, user!.id, now) && <Ask button="ขอหยุดนับ SLA" label="เหตุผลที่ต้องรอฝ่ายผลิต" confirm="ส่งให้ฝ่ายผลิตอนุมัติ" onSend={(reason) => act({ type: "requestPause", id: wo.id, reason }, "ส่งคำขอถึงฝ่ายผลิตแล้ว")} />}</div>}
  </>);
}

/** Requests a person can start: a technician asks for help, a reporter withdraws a wrong report. */
export function RequestButtons({ wo }: P) {
  const { user, act } = useApp(); const crew = canAskHelp(wo, user!.id); const cancel = wo.reporter === user!.id && isCancellable(wo.status) && !wo.cancelRequest;
  if (!crew && !cancel) return null;
  return <div className="mt-3 flex flex-wrap gap-2 border-t pt-3">
    {crew && <><Ask button="ขอคนช่วย" label="ต้องการคนช่วยเรื่องอะไร" confirm="ส่งคำขอ" onSend={(reason) => act({ type: "requestHelp", id: wo.id, kind: "help", reason }, "ส่งคำขอถึงหัวหน้าแล้ว")} />
      <Ask button="ขอส่งต่องาน" label="เหตุผลที่ขอส่งต่อ" confirm="ส่งคำขอ" onSend={(reason) => act({ type: "requestHelp", id: wo.id, kind: "handover", reason }, "ส่งคำขอถึงหัวหน้าแล้ว")} /></>}
    {cancel && <Ask button="แจ้งผิด ขอยกเลิกใบนี้" label="เหตุผลที่ขอยกเลิก" confirm="ส่งคำขอยกเลิก" onSend={(reason) => act({ type: "requestCancel", id: wo.id, reason }, "ส่งคำขอถึงหัวหน้าบำรุงแล้ว")} />}</div>;
}

export function CorrectAsset({ wo }: P) {
  const { user, db, now, act } = useApp(); const [open, setOpen] = useState(false); const [asset, setAsset] = useState(""); const [reason, setReason] = useState("");
  if (isVoid(wo.status) || wo.status === "Closed" || wo.type !== "BM" || !authorityFor(db, user!.id, now, ["supervisor"], wo)) return null;
  if (!open) return <Btn variant="ghost" className="mt-3 w-full" onClick={() => setOpen(true)}>แก้เครื่องที่แจ้งผิด</Btn>;
  return <div className="mt-3 space-y-3 rounded-lg border border-slate-300 bg-slate-50 p-3"><Field label="เครื่องที่ถูกต้อง"><Pick value={asset} onChange={setAsset} options={activeAssets().filter((a) => a.id !== wo.assetId).map((a) => [a.id, `${a.code} · ${a.name}`])} /></Field>
    <Field label="เหตุผลที่แก้ *"><input value={reason} onChange={(e) => setReason(e.target.value)} className={inputCls} /></Field>
    <div className="flex gap-2"><Btn disabled={!asset || !reason.trim()} onClick={async () => { if (await act({ type: "correctAsset", id: wo.id, assetId: asset, reason }, "แก้เครื่องแล้ว")) { setOpen(false); setAsset(""); setReason(""); } }}>บันทึกเครื่อง</Btn><Btn variant="ghost" onClick={() => setOpen(false)}>ไม่ทำ</Btn></div></div>;
}

export function CommentPanel({ wo }: P) {
  const { user, act } = useApp(); const [text, setText] = useState(""); const write = canComment(wo, user!.id);
  return <Card title={`ข้อความในใบงาน${wo.comments.length ? ` (${wo.comments.length})` : ""}`}>
    {wo.comments.length === 0 ? <p className="text-sm text-slate-500">{write ? "ยังไม่มีข้อความ ใช้ถามอาการเพิ่มหรือแจ้งความคืบหน้า" : "ไม่มีข้อความ"}</p> :
      <ul className="space-y-2">{wo.comments.map((c) => <li key={c.id} className={`max-w-[85%] rounded-lg px-3 py-2 text-sm ${c.by === user!.id ? "ml-auto bg-blue-50" : "bg-slate-100"}`}><span className="flex flex-wrap justify-between gap-x-3 text-xs text-slate-600"><b>{userName(c.by)}</b><time>{fmtDateTime(c.at)}</time></span><span className="whitespace-pre-wrap break-words">{c.text}</span></li>)}</ul>}
    {write && <div className="mt-3 flex items-end gap-2"><div className="flex-1"><Field label="เขียนข้อความ"><textarea rows={1} maxLength={500} value={text} onChange={(e) => setText(e.target.value)} className={`${inputCls} py-2.5`} /></Field></div>
      <Btn disabled={!text.trim()} onClick={async () => { if (await act({ type: "comment", id: wo.id, text })) setText(""); }}>ส่ง</Btn></div>}
  </Card>;
}
