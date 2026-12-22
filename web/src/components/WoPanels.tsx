"use client";
import { useState } from "react";
import { useApp } from "./AppProvider";
import { Btn, Card, Field, Pick, fileCls, inputCls } from "./ui";
import { FAILURE_CATEGORIES, PARTS, REPAIR_ACTIONS, ROOT_CAUSES, SLA_BREACH_REASONS, assetById, technicians, userName } from "@/lib/directory";
import { MAX_ATTACHMENTS, UNKNOWN_CAUSE, availableMoves, canAssign, canRecord, closeBlockers, needsManagerException, authorityFor } from "@/lib/engine";
import { UNOWNED, isActive, isVoid, type Transition } from "@/lib/workflow";
import { fmtMin, isBreached, minsBetween } from "@/lib/sla";
import { addMin, fmtDateTime, fromInput, toInput } from "@/lib/time";
import { readPhoto } from "@/lib/photo";
import { crewLoad, waitingFor } from "@/lib/todos";
import { HTTP } from "@/lib/mode";
import { DropWarning, RequestBanners, RequestButtons } from "./WoRequests";
import type { AttachmentKind, Priority, WorkOrder } from "@/lib/types";

type P = { wo: WorkOrder };

export function ActionPanel({ wo }: P) {
  const { user, db, now, act, wos } = useApp();
  const [open, setOpen] = useState<Transition | null>(null); const [reason, setReason] = useState(""); const [dup, setDup] = useState(""); const [stopped, setStopped] = useState(true);
  const [breach, setBreach] = useState(""); const [unknown, setUnknown] = useState(""); const [eta, setEta] = useState("");
  const moves = availableMoves(db, wo, user!.id, now); const close = moves.find((m) => m.to === "Closed");
  const late = wo.type === "BM" && isBreached(wo, now); const blockers = closeBlockers(wo, now, { breachReason: breach, unknownCauseReason: unknown });
  const askUnknown = wo.rootCause === UNKNOWN_CAUSE && !needsManagerException(wo);
  const canApprove = wo.status === "Restored" && needsManagerException(wo) && !wo.exceptionApprovedBy && authorityFor(db, user!.id, now, ["manager"], wo);
  const start = (t: Transition) => { setReason(""); setDup(""); setStopped(true); setEta(""); if (t.reason || t.to === "Duplicate") setOpen(t); else run(t); };
  const run = async (t: Transition) => { if (await act({ type: "transition", id: wo.id, to: t.to, reason, duplicateOf: dup, machineStopped: stopped, breachReason: breach, unknownCauseReason: unknown, partsEta: t.to === "WaitingParts" && eta ? fromInput(eta) : undefined })) setOpen(null); };
  const current = open && moves.some((m) => m.to === open.to) ? open : null;
  const dispatch = wo.type === "BM" && UNOWNED.includes(wo.status) && !!authorityFor(db, user!.id, now, ["supervisor"], wo);
  const assignable = !dispatch && canAssign(db, wo, user!.id, now); const waiting = waitingFor(wo);

  return (
    <Card title="การดำเนินการ">
      <div className="mb-3 space-y-3 empty:hidden"><RequestBanners wo={wo} /></div>
      {dispatch && <DispatchForm key={wo.status} wo={wo} />}
      {moves.length > 0 && <div className="flex flex-wrap gap-2">{moves.map((t) => (
        <Btn key={t.to} variant={t.secondary ? "ghost" : "primary"} disabled={t.to === "Closed" && blockers.length > 0} onClick={() => start(t)}>{t.label}</Btn>))}</div>}
      {current && (
        <div className="mt-3 space-y-3 rounded-lg border border-slate-300 bg-slate-50 p-3">
          {(current.to === "Cancelled" || current.to === "Rejected") && <DropWarning wo={wo} />}
          {current.to === "Duplicate"
            ? <Field label="ซ้ำกับใบงาน"><Pick value={dup} onChange={setDup} options={wos.filter((w) => w.id !== wo.id && w.type === "BM" && isActive(w.status)).sort((a, b) => +(b.assetId === wo.assetId) - +(a.assetId === wo.assetId)).map((w) => [w.id, `${w.no} · ${assetById(w.assetId)?.name} · ${w.title}`])} /></Field>
            : <Field label={`${current.reason} *`}><input autoFocus value={reason} onChange={(e) => setReason(e.target.value)} className={inputCls} /></Field>}
          {current.to === "WaitingParts" && <Field label="คาดว่าจะได้อะไหล่เมื่อ" hint="ถ้ายังไม่รู้ เว้นไว้แล้วกลับมาใส่ทีหลังได้"><input type="datetime-local" min={toInput(now)} value={eta} onChange={(e) => setEta(e.target.value)} className={inputCls} /></Field>}
          {current.to === "Reopened" && <label className="flex min-h-11 items-center gap-2 text-sm"><input type="checkbox" className="size-5" checked={stopped} onChange={(e) => setStopped(e.target.checked)} />เครื่องหยุดอยู่ (เริ่มนับ downtime ใหม่)</label>}
          <div className="flex gap-2"><Btn disabled={current.to === "Duplicate" ? !dup : !reason.trim()} onClick={() => run(current)}>ยืนยัน: {current.label}</Btn><Btn variant="ghost" onClick={() => setOpen(null)}>ไม่ทำ</Btn></div>
        </div>)}
      {close && (blockers.length > 0 || late || askUnknown) && (
        <div className="mt-3 space-y-3 rounded-lg border border-amber-300 bg-amber-50 p-3">
          {late && <Field label="สาเหตุที่เกิน SLA *"><Pick value={breach} onChange={setBreach} options={SLA_BREACH_REASONS} /></Field>}
          {askUnknown && <Field label="เหตุผลที่ไม่ทราบสาเหตุราก *"><input value={unknown} onChange={(e) => setUnknown(e.target.value)} className={inputCls} /></Field>}
          {blockers.length > 0 && <div className="text-sm text-amber-900"><p className="font-medium">ก่อนปิดงานต้อง:</p><ul className="list-inside list-disc">{blockers.map((b) => <li key={b}>{b}</li>)}</ul></div>}
        </div>)}
      {canApprove && <ApproveUnknown wo={wo} />}
      {moves.length === 0 && !assignable && !dispatch && !canApprove && <p className="text-sm text-slate-500">{isVoid(wo.status) || wo.status === "Closed" ? "ใบงานนี้จบแล้ว" : `คุณไม่มีขั้นตอนที่ต้องทำกับใบนี้ตอนนี้${waiting ? ` กำลังรอ: ${waiting}` : ""}`}</p>}
      {assignable && <AssignForm key={`${wo.lead}-${wo.members.join()}`} wo={wo} />}
      <RequestButtons wo={wo} />
    </Card>
  );
}

function ApproveUnknown({ wo }: P) {
  const { act } = useApp(); const [reason, setReason] = useState("");
  return <div className="mt-3 space-y-3 rounded-lg border border-violet-300 bg-violet-50 p-3"><Field label="อนุมัติให้ปิดโดยไม่ทราบสาเหตุราก: เหตุผล *"><input value={reason} onChange={(e) => setReason(e.target.value)} className={inputCls} /></Field>
    <Btn disabled={!reason.trim()} onClick={() => act({ type: "approveUnknownCause", id: wo.id, reason }, "อนุมัติแล้ว")}>อนุมัติข้อยกเว้น</Btn></div>;
}

function CrewFields({ wo, label, lead, setLead, members, setMembers }: { wo: WorkOrder; label: string; lead: string; setLead: (v: string) => void; members: string[]; setMembers: (v: string[]) => void }) {
  const { db } = useApp();
  return (<>
      <Field label={label}><Pick value={lead} onChange={(v) => { setLead(v); setMembers(members.filter((m) => m !== v)); }} options={crewLoad(db, wo.assetId).map(({ user: u, onDuty, jobs }) => [u.id, `${u.name}${u.team ? ` · ${u.team}` : ""} · ${onDuty ? "เข้ากะ" : "ออกกะ"} · งานเปิด ${jobs.length}`])} /></Field>
      <div className="flex flex-wrap items-center gap-x-4 text-sm"><span className="text-slate-600">ช่างร่วม:</span>{technicians(wo.assetId).filter((u) => u.id !== lead).map((u) => (
        <label key={u.id} className="flex min-h-11 items-center gap-2"><input type="checkbox" className="size-5" checked={members.includes(u.id)} onChange={(e) => setMembers(e.target.checked ? [...members, u.id] : members.filter((m) => m !== u.id))} />{u.name}</label>))}</div>
    </>);
}

/** Triage and assignment in one form, for a job nobody has taken yet. */
function DispatchForm({ wo }: P) {
  const { act } = useApp(); const [p, setP] = useState<string>(wo.priority); const [impact, setImpact] = useState(wo.impactNote ?? ""); const [qty, setQty] = useState(wo.affectedQty?.toString() ?? "");
  const [lead, setLead] = useState(wo.lead ?? ""); const [members, setMembers] = useState(wo.members);
  return (
    <div className="mb-3 space-y-3 rounded-lg border border-blue-200 bg-blue-50 p-3">
      <div className="grid gap-3 sm:grid-cols-3"><Field label="Priority"><Pick value={p} onChange={setP} empty={null} options={["P1", "P2", "P3", "P4"]} /></Field>
        <Field label="ผลกระทบการผลิต"><input value={impact} onChange={(e) => setImpact(e.target.value)} className={inputCls} /></Field>
        <Field label="จำนวนที่กระทบ (ชิ้น)"><input type="number" min={0} value={qty} onChange={(e) => setQty(e.target.value)} className={inputCls} /></Field></div>
      <CrewFields wo={wo} label="มอบหมายช่างหลัก" lead={lead} setLead={setLead} members={members} setMembers={setMembers} />
      <Btn disabled={!lead} onClick={() => act({ type: "dispatch", id: wo.id, priority: p as Priority, impactNote: impact, affectedQty: qty === "" ? undefined : Math.max(0, Number(qty)), lead, members }, "คัดกรองและมอบหมายแล้ว")}>คัดกรองและมอบหมาย</Btn>
    </div>
  );
}

function AssignForm({ wo }: P) {
  const { act } = useApp(); const [lead, setLead] = useState(wo.lead ?? ""); const [members, setMembers] = useState(wo.members);
  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <CrewFields wo={wo} label={wo.lead ? "เปลี่ยนช่าง" : "มอบหมายช่างหลัก"} lead={lead} setLead={setLead} members={members} setMembers={setMembers} />
      <Btn disabled={!lead} onClick={() => act({ type: "assign", id: wo.id, lead, members }, "มอบหมายแล้ว")}>{wo.lead ? "บันทึกช่าง" : "มอบหมายช่าง"}</Btn>
    </div>
  );
}

export function TriagePanel({ wo }: P) {
  const { act } = useApp(); const [p, setP] = useState<string>(wo.priority); const [impact, setImpact] = useState(wo.impactNote ?? ""); const [qty, setQty] = useState(wo.affectedQty?.toString() ?? "");
  return (
    <Card title="คัดกรอง (หัวหน้าบำรุง)">
      <div className="space-y-3">
        <Field label="Priority" hint="เปลี่ยนแล้วใช้เป้า SLA ของระดับใหม่ นับจากเวลาเดิม"><Pick value={p} onChange={setP} empty={null} options={["P1", "P2", "P3", "P4"]} /></Field>
        <Field label="ผลกระทบการผลิต"><input value={impact} onChange={(e) => setImpact(e.target.value)} className={inputCls} /></Field>
        <Field label="จำนวนที่กระทบ (ชิ้น)"><input type="number" min={0} value={qty} onChange={(e) => setQty(e.target.value)} className={inputCls} /></Field>
        <Btn onClick={() => act({ type: "triage", id: wo.id, priority: p as Priority, impactNote: impact, affectedQty: qty === "" ? undefined : Math.max(0, Number(qty)) }, "บันทึกผลคัดกรองแล้ว")}>{wo.lead && !wo.triagedAt ? "ยืนยันคัดกรองย้อนหลัง" : "บันทึก"}</Btn>
      </div>
    </Card>
  );
}

/** A choice that was switched off later stays valid on the job that already has it. */
const withCurrent = (list: string[], current?: string) => (current && !list.includes(current) ? [...list, current] : list);
export function RepairPanel({ wo }: P) {
  const { user, db, now, act } = useApp(); const edit = canRecord(db, wo, user!.id, now) && wo.type === "BM";
  const [cat, setCat] = useState(wo.failureCategory ?? ""); const [cause, setCause] = useState(wo.rootCause ?? ""); const [fix, setFix] = useState(wo.repairAction ?? ""); const [diag, setDiag] = useState(wo.diagnosis ?? "");
  return (
    <Card title="ผลวิเคราะห์และการซ่อม">
      {edit ? (
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label="ประเภทความเสีย"><Pick value={cat} onChange={setCat} empty="ยังไม่ระบุ" options={withCurrent(FAILURE_CATEGORIES, wo.failureCategory)} /></Field>
          <Field label="สาเหตุราก"><Pick value={cause} onChange={setCause} empty="กำลังตรวจสอบ" options={withCurrent([...ROOT_CAUSES, UNKNOWN_CAUSE], wo.rootCause)} /></Field>
          <Field label="วิธีซ่อม"><Pick value={fix} onChange={setFix} empty="ยังไม่ระบุ" options={withCurrent(REPAIR_ACTIONS, wo.repairAction)} /></Field>
          <div className="sm:col-span-3"><Field label="สิ่งที่พบ"><textarea rows={2} value={diag} onChange={(e) => setDiag(e.target.value)} className={`${inputCls} py-2`} /></Field></div>
          <div><Btn onClick={() => act({ type: "classify", id: wo.id, failureCategory: cat, rootCause: cause, repairAction: fix, diagnosis: diag }, "บันทึกผลซ่อมแล้ว")}>บันทึกผลซ่อม</Btn></div>
        </div>
      ) : (
        <dl className="grid grid-cols-2 gap-2 text-sm">{[["ประเภทความเสีย", wo.failureCategory], ["สาเหตุราก", wo.rootCause], ["วิธีซ่อม", wo.repairAction], ["สิ่งที่พบ", wo.diagnosis]].map(([k, v]) => <div key={k} className="contents"><dt className="text-slate-500">{k}</dt><dd>{v ?? "ยังไม่ระบุ"}</dd></div>)}</dl>)}
      {wo.unknownCauseReason && <p className="mt-2 text-sm text-slate-600">ปิดโดยไม่ทราบสาเหตุ: {wo.unknownCauseReason}{wo.exceptionApprovedBy && ` (อนุมัติโดย ${userName(wo.exceptionApprovedBy)})`}</p>}
      <Labor key={[wo.lead, ...wo.members].join()} wo={wo} edit={edit} /><Parts wo={wo} edit={edit} />
    </Card>
  );
}

function Labor({ wo, edit }: P & { edit: boolean }) {
  const { user, now, act } = useApp(); const crew = [wo.lead, ...wo.members].filter((x): x is string => !!x);
  const [who, setWho] = useState(crew.includes(user!.id) ? user!.id : crew[0] ?? ""); const [what, setWhat] = useState("");
  const [from, setFrom] = useState(() => toInput(addMin(now, -30))); const [to, setTo] = useState(() => toInput(now));
  const total = wo.workLogs.reduce((n, l) => n + minsBetween(l.start, l.end), 0);
  return (
    <div className="mt-4 border-t pt-3">
      <h4 className="mb-2 text-sm font-semibold">แรงงาน {total > 0 && <span className="font-normal text-slate-500">รวม {fmtMin(total)}</span>}</h4>
      <ul className="space-y-1 text-sm">{wo.workLogs.map((l) => <li key={l.id}>{userName(l.user)} · {l.activity} · <span className="text-slate-500">{fmtDateTime(l.start)} – {fmtDateTime(l.end)} ({fmtMin(minsBetween(l.start, l.end))})</span></li>)}</ul>
      {wo.workLogs.length === 0 && <p className="text-sm text-slate-500">ยังไม่มีบันทึก</p>}
      {edit && crew.length > 0 && (
        <div className="mt-2 grid items-end gap-2 sm:grid-cols-2">
          <Field label="ช่าง"><Pick value={who} onChange={setWho} empty={null} options={crew.map((c) => [c, userName(c)])} /></Field>
          <Field label="งานที่ทำ"><input value={what} onChange={(e) => setWhat(e.target.value)} className={inputCls} /></Field>
          <Field label="เริ่ม"><input type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} className={inputCls} /></Field>
          <Field label="สิ้นสุด"><input type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} className={inputCls} /></Field>
          <div><Btn variant="ghost" disabled={!what.trim() || !from || !to} onClick={async () => { if (await act({ type: "workLog", id: wo.id, user: who, activity: what, start: fromInput(from), end: fromInput(to) }, "เพิ่มแรงงานแล้ว")) setWhat(""); }}>เพิ่มแรงงาน</Btn></div>
        </div>)}
    </div>
  );
}

function Parts({ wo, edit }: P & { edit: boolean }) {
  const { act } = useApp(); const [code, setCode] = useState(""); const [qty, setQty] = useState("1"); const [name, setName] = useState(""); const [unit, setUnit] = useState("ชิ้น");
  const known = HTTP ? wo.parts.find((p) => p.code.toLowerCase() === code.trim().toLowerCase()) : undefined;
  return (
    <div className="mt-4 border-t pt-3">
      <h4 className="mb-2 text-sm font-semibold">อะไหล่ที่ใช้ <span className="font-normal text-slate-500">(บันทึกอย่างเดียว ไม่ตัดสต็อก)</span></h4>
      <p className="text-sm">{wo.parts.map((p) => `${p.name} x${p.qty} ${p.unit}`).join(", ") || <span className="text-slate-500">ยังไม่มี</span>}</p>
      {edit && HTTP && <div className="mt-2 grid items-end gap-2 sm:grid-cols-[8rem_1fr_6rem_6rem_auto]">
        <Field label="รหัสอะไหล่"><input value={code} maxLength={50} onChange={(e) => setCode(e.target.value)} className={inputCls} /></Field>
        <Field label="ชื่ออะไหล่"><input value={known?.name ?? name} disabled={!!known} maxLength={200} onChange={(e) => setName(e.target.value)} className={inputCls} /></Field>
        <Field label="หน่วย"><input value={known?.unit ?? unit} disabled={!!known} maxLength={30} onChange={(e) => setUnit(e.target.value)} className={inputCls} /></Field>
        <Field label="จำนวนรวม"><input type="number" min={0} step="any" value={qty} onChange={(e) => setQty(e.target.value)} className={inputCls} /></Field>
        <Btn variant="ghost" disabled={!code.trim() || !(known || name.trim()) || qty === "" || !(Number(qty) >= (known ? 0 : Number.MIN_VALUE))} onClick={async () => { if (await act({ type: "part", id: wo.id, code: known?.code ?? code.trim(), name: known?.name ?? name.trim(), unit: known?.unit ?? unit.trim(), qty: Number(qty) }, "บันทึกอะไหล่แล้ว")) { setCode(""); setName(""); } }}>{known ? (Number(qty) === 0 ? "ลบออก" : "แก้จำนวน") : "เพิ่มอะไหล่"}</Btn></div>}
      {edit && !HTTP && <div className="mt-2 grid items-end gap-2 sm:grid-cols-[1fr_6rem_auto]">
        <Field label="อะไหล่"><Pick value={code} onChange={setCode} options={PARTS.map((p) => [p.code, `${p.name} (${p.unit})`])} /></Field>
        <Field label="จำนวน"><input type="number" min={1} value={qty} onChange={(e) => setQty(e.target.value)} className={inputCls} /></Field>
        <Btn variant="ghost" disabled={!code || !(Number(qty) > 0)} onClick={async () => { if (await act({ type: "part", id: wo.id, code, qty: Number(qty) }, "เพิ่มอะไหล่แล้ว")) setCode(""); }}>เพิ่มอะไหล่</Btn></div>}
    </div>
  );
}

const KIND: Record<AttachmentKind, string> = { before: "ก่อนซ่อม", after: "หลังซ่อม", other: "อื่น ๆ" };
export function PhotoPanel({ wo }: P) {
  const { user, db, now, act, showError } = useApp(); const [kind, setKind] = useState<AttachmentKind>(wo.reporter === user!.id ? "before" : "after");
  const edit = (canRecord(db, wo, user!.id, now) || (wo.reporter === user!.id && isActive(wo.status))) && wo.attachments.length < MAX_ATTACHMENTS;
  const add = async (files: FileList | null) => {
    for (const f of files ?? []) { try { if (!(await act({ type: "photo", id: wo.id, kind, ...(await readPhoto(f)) }, "แนบรูปแล้ว"))) return; } catch (e) { return showError(e); } }
  };
  return (
    <Card title={`รูปแนบ (${wo.attachments.length}/${MAX_ATTACHMENTS})`}>
      {wo.attachments.length === 0 && <p className="text-sm text-slate-500">ยังไม่มีรูป</p>}
      {/* eslint-disable-next-line @next/next/no-img-element -- data URLs, or photos that only a signed-in browser may load */}
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">{wo.attachments.map((a) => <figure key={a.id}><img src={a.dataUrl} alt={a.name} className="aspect-square w-full rounded-lg border object-cover" /><figcaption className="truncate text-xs text-slate-500">{KIND[a.kind]} · {userName(a.by)}</figcaption></figure>)}</div>
      {edit && <div className="mt-3 grid items-end gap-2 sm:grid-cols-2"><Field label="ชนิดรูป"><Pick value={kind} onChange={(v) => setKind(v as AttachmentKind)} empty={null} options={Object.entries(KIND)} /></Field>
        <Field label="เพิ่มรูป (JPG, PNG, WebP ไม่เกิน 10 MB)"><input type="file" accept="image/jpeg,image/png,image/webp" multiple onChange={(e) => { add(e.target.files).finally(() => { e.target.value = ""; }); }} className={fileCls} /></Field></div>}
    </Card>
  );
}

export function StopTimePanel({ wo }: P) {
  const { user, db, now, act } = useApp(); const [open, setOpen] = useState(false); const [at, setAt] = useState(""); const [reason, setReason] = useState("");
  const first = wo.downtimes[0]; const down = wo.downtimes.some((d) => !d.end);
  const canEdit = first && !isVoid(wo.status) && wo.status !== "Closed" && authorityFor(db, user!.id, now, ["supervisor"], wo);
  const canMark = !down && isActive(wo.status) && canRecord(db, wo, user!.id, now);
  if (!canEdit && !canMark) return null;
  return (
    <div className="mt-3 border-t pt-3">
      {canMark && <Btn variant="ghost" onClick={() => act({ type: "machineStopped", id: wo.id }, "เริ่มนับ downtime แล้ว")}>เครื่องหยุดแล้ว (เริ่มนับ downtime)</Btn>}
      {canEdit && !open && <Btn variant="ghost" onClick={() => { setAt(toInput(first.start)); setOpen(true); }}>แก้เวลาเครื่องหยุด</Btn>}
      {canEdit && open && <div className="space-y-2"><Field label="เครื่องหยุดเมื่อ"><input type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} className={inputCls} /></Field><Field label="เหตุผลที่แก้ *"><input value={reason} onChange={(e) => setReason(e.target.value)} className={inputCls} /></Field>
        <div className="flex gap-2"><Btn disabled={!at || !reason.trim()} onClick={async () => { if (await act({ type: "editStop", id: wo.id, stoppedAt: fromInput(at), reason }, "แก้เวลาแล้ว")) { setOpen(false); setReason(""); } }}>บันทึก</Btn><Btn variant="ghost" onClick={() => setOpen(false)}>ยกเลิก</Btn></div></div>}
    </div>
  );
}
