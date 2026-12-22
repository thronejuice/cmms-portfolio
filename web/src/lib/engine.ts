import type {
  Acting, AttachmentKind, Db, MachineCondition, Notification, Priority, Role, WoStatus, WorkOrder,
} from "./types";
import { PARTS, USERS, assetById, covers, userName } from "./directory";
import { STATUS_LABEL, TRANSITIONS, UNOWNED, isActive, isCancellable, isVoid, type Transition } from "./workflow";
import { computeSla, isBreached } from "./sla";
import { fmtDateTime, plantDay } from "./time";

/**
 * All business rules, as pure functions over a Db value (no browser, no React).
 * In mock mode the browser runs them; the Go backend must enforce the same rules.
 */
export const UNKNOWN_CAUSE = "ไม่ทราบสาเหตุ";
export const MAX_ATTACHMENTS = 10;

export class RuleError extends Error {}
const fail = (msg: string): never => { throw new RuleError(msg); };
const need = (v: string | undefined, msg: string) => v?.trim() || fail(msg);
const time = (iso: string) => new Date(iso).getTime();

export type Command =
  | { type: "report"; assetId: string; symptom: string; machineCondition: MachineCondition; safetyRisk: boolean; happenedAt: string; impactNote?: string; affectedQty?: number; previousId?: string; photos?: { name: string; dataUrl: string }[]; /** The same for every retry of one report, so that it is opened once. */ key?: string }
  | { type: "transition"; id: string; to: WoStatus; reason?: string; duplicateOf?: string; breachReason?: string; unknownCauseReason?: string; machineStopped?: boolean; partsEta?: string }
  | { type: "assign"; id: string; lead: string; members: string[] }
  /** Triage and assignment in one step, for a job nobody has taken yet. */
  | { type: "dispatch"; id: string; priority: Priority; impactNote?: string; affectedQty?: number; lead: string; members: string[] }
  | { type: "triage"; id: string; priority: Priority; impactNote?: string; affectedQty?: number }
  | { type: "classify"; id: string; failureCategory?: string; rootCause?: string; repairAction?: string; diagnosis?: string }
  | { type: "workLog"; id: string; user: string; activity: string; start: string; end: string }
  /** The API has no parts list yet, so there the name and unit are typed in and `qty` replaces the earlier total. */
  | { type: "part"; id: string; code: string; qty: number; name?: string; unit?: string }
  | { type: "photo"; id: string; name: string; kind: AttachmentKind; dataUrl: string }
  | { type: "machineStopped"; id: string }
  | { type: "editStop"; id: string; stoppedAt: string; reason: string }
  | { type: "approveUnknownCause"; id: string; reason: string }
  | { type: "comment"; id: string; text: string }
  | { type: "requestHelp"; id: string; kind: "help" | "handover"; reason: string }
  | { type: "closeHelp"; id: string }
  | { type: "partsEta"; id: string; eta: string }
  | { type: "productionReady"; id: string }
  | { type: "requestCancel"; id: string; reason: string }
  | { type: "declineCancel"; id: string; reason: string }
  | { type: "requestPause"; id: string; reason: string }
  | { type: "approvePause"; id: string }
  | { type: "declinePause"; id: string; reason: string }
  | { type: "correctAsset"; id: string; assetId: string; reason: string }
  | { type: "duty"; on: boolean }
  | { type: "delegate"; principal: string; deputy: string; from: string; to: string }
  | { type: "cancelDelegation"; id: string }
  | { type: "read"; id?: string };

// ---- Who may do what ----------------------------------------------------
export interface Authority { role: Role; onBehalfOf?: string }
const activeActing = (a: Acting, now: string) => !a.cancelledAt && time(a.from) <= time(now) && time(now) < time(a.to);

/** With the API a role counts only on the lines it was given for, so pass the job when there is one. */
export function authorities(db: Db, userId: string, now: string, wo?: WorkOrder): Authority[] {
  if (db.me) return db.me.user.id === userId ? db.me.grants.filter((g) => !wo || covers(g.scopes, wo.assetId)) : [];
  const own = USERS.find((u) => u.id === userId);
  if (!own) return [];
  return [{ role: own.role }, ...db.actings.filter((a) => a.deputy === userId && activeActing(a, now))
    .map((a) => ({ role: USERS.find((u) => u.id === a.principal)!.role, onBehalfOf: a.principal }))];
}
export const authorityFor = (db: Db, userId: string, now: string, roles: Role[], wo?: WorkOrder) => authorities(db, userId, now, wo).find((a) => roles.includes(a.role));
const holders = (db: Db, role: Role, now: string) => USERS.filter((u) => authorityFor(db, u.id, now, [role])).map((u) => u.id);

export const isCrew = (wo: WorkOrder, userId: string) => wo.lead === userId || wo.members.includes(userId);
/** The steps only a technician takes. A failed test also goes back to Repairing, but that is the decision of production. */
const tookStep = (wo: WorkOrder, userId: string) => wo.events.some((e, i) => {
  const from = wo.events[i - 1]?.status;
  return e.actor === userId && e.status !== from && (["OnSite", "Diagnosing", "Testing"].includes(e.status) || (e.status === "Repairing" && from !== "Testing"));
});
/** Anyone who worked on the repair may not confirm the machine or close the job, also after it was given to somebody else. */
export const didRepair = (wo: WorkOrder, userId: string) => isCrew(wo, userId) || tookStep(wo, userId) || wo.workLogs.some((l) => l.user === userId) || !!wo.workers?.includes(userId);
export const isUrgent = (wo: WorkOrder) => wo.type === "BM" && (wo.safetyRisk || wo.downtimes.some((d) => !d.end));

function authorityToMove(db: Db, wo: WorkOrder, t: Transition, userId: string, now: string): Authority | undefined {
  if (t.to === "Acknowledged" && UNOWNED.includes(wo.status))
    return isUrgent(wo) && db.onDuty.includes(userId) ? authorityFor(db, userId, now, ["technician"], wo) : undefined;
  if ((t.to === "Restored" || t.to === "Closed") && didRepair(wo, userId)) return undefined;
  const auth = authorities(db, userId, now, wo).find((a) => t.roles.includes(a.role) && (a.role !== "technician" || isCrew(wo, userId)));
  return auth;
}
export const availableMoves = (db: Db, wo: WorkOrder, userId: string, now: string) =>
  (TRANSITIONS[wo.status] ?? []).filter((t) => authorityToMove(db, wo, t, userId, now));

export const canAssign = (db: Db, wo: WorkOrder, userId: string, now: string) =>
  isActive(wo.status) && wo.status !== "Submitted" && !!authorityFor(db, userId, now, ["supervisor"], wo);
/** Crew and maintenance supervisor may record repair data until the job is closed. */
export const canRecord = (db: Db, wo: WorkOrder, userId: string, now: string) =>
  !isVoid(wo.status) && wo.status !== "Closed" && !UNOWNED.includes(wo.status) && (isCrew(wo, userId) || !!authorityFor(db, userId, now, ["supervisor"], wo));

/** Until the job ends, everyone except read-only users may write in its thread. */
export const canComment = (wo: WorkOrder, userId: string) => !isVoid(wo.status) && wo.status !== "Closed" && USERS.some((u) => u.id === userId && u.role !== "viewer");
export const canAskHelp = (wo: WorkOrder, userId: string) => isActive(wo.status) && !UNOWNED.includes(wo.status) && isCrew(wo, userId) && !wo.help;

/** What still blocks closing. `breachReason`/`unknownCauseReason` are what the supervisor is about to submit. */
export function closeBlockers(wo: WorkOrder, now: string, input: { breachReason?: string; unknownCauseReason?: string } = {}): string[] {
  if (wo.type !== "BM") return [];
  const out: string[] = [];
  if (!wo.failureCategory) out.push("ยังไม่ระบุประเภทความเสีย");
  if (!wo.rootCause) out.push("ยังไม่ระบุสาเหตุราก");
  if (!wo.repairAction) out.push("ยังไม่ระบุวิธีซ่อม");
  if (wo.rootCause === UNKNOWN_CAUSE) {
    if (needsManagerException(wo)) { if (!wo.exceptionApprovedBy) out.push("P1/P2 ที่ไม่ทราบสาเหตุ ต้องให้ผู้จัดการบำรุงอนุมัติ"); }
    else if (!input.unknownCauseReason?.trim()) out.push("ต้องระบุเหตุผลที่ไม่ทราบสาเหตุ");
  }
  if (isBreached(wo, now) && !input.breachReason?.trim()) out.push("เกิน SLA ต้องระบุสาเหตุ");
  return out;
}
export const needsManagerException = (wo: WorkOrder) => wo.rootCause === UNKNOWN_CAUSE && (wo.priority === "P1" || wo.priority === "P2");

/** Same asset and failure category as a job closed within the previous 7 days. */
export const REPEAT_DAYS = 7;
export const repeatOf = (wo: WorkOrder, all: WorkOrder[]) => !wo.failureCategory || isVoid(wo.status) ? undefined
  : all.find((p) => p.id !== wo.id && p.type === "BM" && p.assetId === wo.assetId && p.failureCategory === wo.failureCategory && p.status === "Closed" && p.closedAt
    && time(p.closedAt) <= time(wo.reportedAt) && time(wo.reportedAt) - time(p.closedAt) <= REPEAT_DAYS * 86400_000);

/** Reports closed as copies of this job. Nobody follows them if this job is dropped. */
export const duplicatesOf = (wo: WorkOrder, all: WorkOrder[]) => wo.duplicates ?? all.filter((w) => w.duplicateOf === wo.id).map((w) => w.id);

export function assetStatus(assetId: string, wos: WorkOrder[]): "stopped" | "maintenance" | "running" {
  const mine = wos.filter((w) => w.assetId === assetId && isActive(w.status));
  if (mine.some((w) => w.downtimes.some((d) => !d.end))) return "stopped";
  return mine.some((w) => ["OnSite", "Diagnosing", "Repairing", "WaitingParts", "WaitingProduction", "Testing"].includes(w.status)) ? "maintenance" : "running";
}

// ---- Command execution --------------------------------------------------
export function execute(input: Db, cmd: Command, actor: string, now: string): { db: Db; id?: string } {
  const db = structuredClone(input);
  const nid = (p: string) => `${p}${++db.seq}`;
  const wo = "id" in cmd && cmd.type !== "cancelDelegation" && cmd.type !== "read" ? db.workOrders.find((w) => w.id === cmd.id) ?? fail("ไม่พบใบสั่งงาน") : (undefined as unknown as WorkOrder);

  const audit = (entity: string, action: string, auth?: Authority, x: { before?: string; after?: string; reason?: string } = {}) =>
    db.audit.unshift({ id: nid("au"), at: now, actor, onBehalfOf: auth?.onBehalfOf, entity, action, ...x });
  const event = (w: WorkOrder, auth?: Authority, note?: string) => w.events.push({ at: now, status: w.status, actor, onBehalfOf: auth?.onBehalfOf, note });
  const send = (to: (string | undefined)[], w: WorkOrder, title: string, level: Notification["level"] = "info") => notify(db, nid, now, to.filter((u) => u !== actor), w, title, level);
  const allow = (roles: Role[], msg: string) => authorityFor(db, actor, now, roles) ?? fail(msg);
  const recorder = () => { if (!canRecord(db, wo, actor, now)) fail("บันทึกได้เฉพาะช่างในใบงานนี้หรือหัวหน้าบำรุง และงานต้องยังไม่ปิด"); return isCrew(wo, actor) ? undefined : authorityFor(db, actor, now, ["supervisor"]); };

  switch (cmd.type) {
    case "report": {
      allow(["operator", "technician", "supervisor", "manager", "prod_supervisor", "admin"], "บทบาทนี้แจ้งซ่อมไม่ได้");
      need(cmd.assetId, "เลือกเครื่องก่อน"); const symptom = need(cmd.symptom, "ระบุอาการก่อน");
      if (time(cmd.happenedAt) > time(now)) fail("เวลาที่เครื่องหยุด/พบเหตุต้องไม่อยู่ในอนาคต");
      if ((cmd.photos?.length ?? 0) > MAX_ATTACHMENTS) fail(`แนบได้ไม่เกิน ${MAX_ATTACHMENTS} รูป`);
      const prefix = `BM-${plantDay(now).slice(0, 7).replace("-", "")}-`;
      const n = Math.max(0, ...db.workOrders.filter((w) => w.no.startsWith(prefix)).map((w) => Number(w.no.slice(prefix.length)))) + 1;
      const no = prefix + String(n).padStart(4, "0"); const stopped = cmd.machineCondition === "stopped";
      const w: WorkOrder = {
        id: no, no, type: "BM", assetId: cmd.assetId, title: symptom, symptom, priority: cmd.safetyRisk ? "P1" : "P3", status: "Submitted", reporter: actor, members: [],
        reportedAt: now, detectedAt: cmd.happenedAt, downtimes: stopped ? [{ start: cmd.happenedAt }] : [], restoration: [{ start: stopped ? cmd.happenedAt : now }],
        machineCondition: cmd.machineCondition, safetyRisk: cmd.safetyRisk, impactNote: cmd.impactNote?.trim() || undefined, affectedQty: cmd.affectedQty, previousId: cmd.previousId,
        events: [], comments: [], parts: [], workLogs: [], attachments: (cmd.photos ?? []).map((p) => ({ id: nid("f"), name: p.name, kind: "before", dataUrl: p.dataUrl, by: actor, at: now })),
      };
      event(w); db.workOrders.unshift(w); audit(no, "แจ้งซ่อม");
      send(holders(db, "supervisor", now), w, "แจ้งซ่อมใหม่ รอคัดกรอง", isUrgent(w) ? "critical" : "info");
      if (isUrgent(w)) send(db.onDuty, w, "งานด่วน ยังไม่มีคนรับ", "critical");
      return { db, id: no };
    }

    case "transition": {
      const t = TRANSITIONS[wo.status]?.find((x) => x.to === cmd.to) ?? fail(`เปลี่ยนจาก "${STATUS_LABEL[wo.status]}" เป็น "${STATUS_LABEL[cmd.to]}" ไม่ได้`);
      const auth = authorityToMove(db, wo, t, actor, now) ?? fail("คุณไม่มีสิทธิ์ทำขั้นตอนนี้กับใบงานนี้");
      let note = t.reason ? need(cmd.reason, `ต้องระบุ: ${t.reason}`) : undefined;
      const before = wo.status;
      if (cmd.to === "Duplicate") {
        const target = db.workOrders.find((w) => w.id === cmd.duplicateOf && w.id !== wo.id && w.type === "BM" && !isVoid(w.status)) ?? fail("เลือกใบงานหลักที่ซ้ำก่อน");
        wo.duplicateOf = target.id; note = `ซ้ำกับ ${target.no}`;
      }
      if (cmd.to === "WaitingParts" && cmd.partsEta) {
        if (time(cmd.partsEta) <= time(now)) fail("เวลาที่คาดว่าจะได้อะไหล่ต้องอยู่ในอนาคต");
        note += ` · คาดว่าได้ ${fmtDateTime(cmd.partsEta)}`;
      }
      wo.partsEta = cmd.to === "WaitingParts" ? cmd.partsEta : undefined; wo.productionReadyAt = undefined;
      if (cmd.to === "Closed") {
        const blockers = closeBlockers(wo, now, cmd);
        if (blockers.length) fail(`ยังปิดงานไม่ได้: ${blockers.join(" · ")}`);
        if (isBreached(wo, now) && wo.type === "BM") { wo.breachReason = cmd.breachReason; note = `สาเหตุเกิน SLA: ${cmd.breachReason}`; }
        if (wo.rootCause === UNKNOWN_CAUSE && !needsManagerException(wo)) wo.unknownCauseReason = cmd.unknownCauseReason;
        wo.closedAt = now; wo.triagedAt ??= now;
      }
      if (cmd.to === "Acknowledged") {
        if (UNOWNED.includes(before)) { if (wo.lead !== actor) wo.members = wo.members.filter((m) => m !== actor); wo.lead = actor; note = "ช่างรับงานเอง"; }
        wo.acknowledgedAt ??= now;
      }
      if (cmd.to === "OnSite") wo.arrivedAt ??= now;
      if (cmd.to === "Restored") wo.restoredAt = now;
      if (cmd.to === "Restored" || isVoid(cmd.to)) for (const p of [...wo.downtimes, ...wo.restoration]) p.end ??= now;
      if (cmd.to === "Reopened") {
        wo.restoredAt = undefined; wo.exceptionApprovedBy = undefined; wo.restoration.push({ start: now });
        if (cmd.machineStopped) wo.downtimes.push({ start: now });
      }
      wo.status = cmd.to; event(wo, auth, note);
      if (!isActive(cmd.to) || cmd.to === "Testing") wo.help = undefined;
      if (wo.cancelRequest && !isCancellable(cmd.to)) {
        if (!isVoid(cmd.to)) send([wo.cancelRequest.by], wo, "ยกเลิกใบไม่ได้แล้ว เพราะช่างเริ่มซ่อม", "warning");
        wo.cancelRequest = undefined;
      }
      audit(wo.no, "เปลี่ยนสถานะ", auth, { before: STATUS_LABEL[before], after: STATUS_LABEL[cmd.to], reason: note });
      announce(cmd.to, before); return { db };
    }

    case "assign": {
      const auth = allow(["supervisor"], "มอบหมายได้เฉพาะหัวหน้าบำรุง");
      if (!canAssign(db, wo, actor, now)) fail("เริ่มคัดกรองก่อน จึงจะมอบหมายได้");
      const tech = (id: string) => USERS.some((u) => u.id === id && u.role === "technician");
      if (!tech(cmd.lead)) fail("เลือกช่างหลักก่อน");
      const oldLead = wo.lead; const oldCrew = [wo.lead, ...wo.members].filter((x): x is string => !!x); const old = oldCrew.map(userName).join(", ") || "—";
      wo.lead = cmd.lead; wo.members = [...new Set(cmd.members)].filter((m) => m !== cmd.lead && tech(m));
      const crew = [wo.lead, ...wo.members].map(userName).join(", ");
      if (UNOWNED.includes(wo.status)) wo.status = "Assigned";
      wo.triagedAt ??= now; event(wo, auth, `มอบหมาย ${crew}`); audit(wo.no, "มอบหมายช่าง", auth, { before: old, after: crew });
      wo.help = undefined; const newCrew = [wo.lead, ...wo.members];
      send(oldCrew.filter((u) => !newCrew.includes(u)), wo, `งานนี้ส่งต่อให้ ${userName(wo.lead)} แล้ว คุณไม่ต้องทำต่อ`);
      send(newCrew.filter((u) => !oldCrew.includes(u) || (u === wo.lead && u !== oldLead)), wo, "คุณได้รับมอบหมายงาน", wo.priority === "P1" || wo.priority === "P2" ? "critical" : "info");
      return { db };
    }

    case "dispatch": {
      if (!UNOWNED.includes(wo.status)) fail("งานนี้มีช่างรับแล้ว");
      // Each step checks its own rules; nothing is saved unless all of them pass.
      const { id, priority, impactNote, affectedQty, lead, members } = cmd; let next = db;
      if (wo.status === "Submitted") next = execute(next, { type: "transition", id, to: "UnderTriage" }, actor, now).db;
      next = execute(next, { type: "triage", id, priority, impactNote, affectedQty }, actor, now).db;
      return execute(next, { type: "assign", id, lead, members }, actor, now);
    }

    case "triage": {
      const auth = allow(["supervisor"], "คัดกรองได้เฉพาะหัวหน้าบำรุง");
      if (isVoid(wo.status) || wo.status === "Closed") fail("ใบงานนี้จบแล้ว แก้ไม่ได้");
      if (cmd.priority !== wo.priority) {
        const note = `เปลี่ยน Priority ${wo.priority} → ${cmd.priority}`;
        audit(wo.no, "เปลี่ยน Priority", auth, { before: wo.priority, after: cmd.priority }); wo.priority = cmd.priority; event(wo, auth, note);
        wo.exceptionApprovedBy = undefined;
      }
      const impact = cmd.impactNote?.trim() || undefined;
      if (impact !== wo.impactNote || cmd.affectedQty !== wo.affectedQty) {
        const show = (n?: string, q?: number) => [n, q === undefined ? undefined : `${q} ชิ้น`].filter(Boolean).join(" · ") || "—";
        audit(wo.no, "แก้ผลกระทบการผลิต", auth, { before: show(wo.impactNote, wo.affectedQty), after: show(impact, cmd.affectedQty) });
        wo.impactNote = impact; wo.affectedQty = cmd.affectedQty;
      }
      // A self-accepted job already has an owner, so saving this review completes its triage.
      if (!UNOWNED.includes(wo.status) && !wo.triagedAt) { wo.triagedAt = now; event(wo, auth, "คัดกรองย้อนหลังแล้ว"); }
      return { db };
    }

    case "classify": {
      const auth = recorder(); const { failureCategory, rootCause, repairAction, diagnosis } = cmd;
      const show = (w: Pick<WorkOrder, "failureCategory" | "rootCause" | "repairAction" | "diagnosis">) => [w.failureCategory, w.rootCause, w.repairAction, w.diagnosis].map((v) => v || "—").join(" / ");
      const before = show(wo); if (rootCause !== wo.rootCause) wo.exceptionApprovedBy = wo.unknownCauseReason = undefined;
      Object.assign(wo, { failureCategory: failureCategory || undefined, rootCause: rootCause || undefined, repairAction: repairAction || undefined, diagnosis: diagnosis?.trim() || undefined });
      if (show(wo) !== before) audit(wo.no, "บันทึกผลวิเคราะห์/ซ่อม", auth, { before, after: show(wo) });
      if (needsManagerException(wo) && wo.status === "Restored") send(holders(db, "manager", now), wo, "ไม่ทราบสาเหตุราก รออนุมัติข้อยกเว้น", "warning");
      return { db };
    }

    case "workLog": {
      const auth = recorder(); const activity = need(cmd.activity, "ระบุงานที่ทำ");
      if (!isCrew(wo, cmd.user)) fail("เลือกช่างที่อยู่ในใบงานนี้");
      if (!auth && cmd.user !== actor && wo.lead !== actor) fail("บันทึกแทนคนอื่นได้เฉพาะช่างหลักหรือหัวหน้า");
      if (!(time(cmd.start) < time(cmd.end))) fail("เวลาสิ้นสุดต้องหลังเวลาเริ่ม");
      if (time(cmd.end) > time(now)) fail("เวลาทำงานต้องไม่อยู่ในอนาคต");
      if (wo.workLogs.some((l) => l.user === cmd.user && time(l.start) < time(cmd.end) && time(cmd.start) < time(l.end))) fail("เวลาซ้อนกับรายการเดิมของช่างคนนี้");
      wo.workLogs.push({ id: nid("wl"), user: cmd.user, activity, start: cmd.start, end: cmd.end });
      audit(wo.no, "บันทึกแรงงาน", auth, { after: `${userName(cmd.user)}: ${activity}` }); return { db };
    }

    case "part": {
      const auth = recorder(); const p = PARTS.find((x) => x.code === cmd.code) ?? fail("เลือกอะไหล่ก่อน");
      if (!(Number.isFinite(cmd.qty) && cmd.qty > 0)) fail("จำนวนต้องมากกว่า 0");
      const have = wo.parts.find((x) => x.code === p.code);
      if (have) have.qty += cmd.qty; else wo.parts.push({ code: p.code, name: p.name, qty: cmd.qty, unit: p.unit });
      audit(wo.no, "บันทึกอะไหล่", auth, { after: `${p.name} x${cmd.qty}` }); return { db };
    }

    case "photo": {
      const reporterOpen = wo.reporter === actor && isActive(wo.status); const auth = reporterOpen ? undefined : recorder();
      if (wo.attachments.length >= MAX_ATTACHMENTS) fail(`แนบได้ไม่เกิน ${MAX_ATTACHMENTS} รูปต่อใบ`);
      wo.attachments.push({ id: nid("f"), name: cmd.name, kind: cmd.kind, dataUrl: cmd.dataUrl, by: actor, at: now });
      audit(wo.no, "แนบรูป", auth, { after: cmd.name }); return { db };
    }

    case "machineStopped": {
      const auth = recorder();
      if (!isActive(wo.status)) fail("งานนี้คืนเครื่องแล้ว");
      if (wo.downtimes.some((d) => !d.end)) fail("เครื่องถูกบันทึกว่าหยุดอยู่แล้ว");
      wo.downtimes.push({ start: now }); event(wo, auth, "เครื่องหยุด (เริ่มนับ downtime)"); audit(wo.no, "บันทึกเครื่องหยุด", auth); return { db };
    }

    case "editStop": {
      const auth = allow(["supervisor"], "แก้เวลาเครื่องหยุดได้เฉพาะหัวหน้าบำรุง"); const reason = need(cmd.reason, "ระบุเหตุผลที่แก้เวลา");
      if (isVoid(wo.status) || wo.status === "Closed") fail("ใบงานนี้จบแล้ว แก้ไม่ได้");
      const d = wo.downtimes[0] ?? fail("ใบนี้ยังไม่มีเวลาเครื่องหยุด");
      if (time(cmd.stoppedAt) > time(now) || (d.end && time(cmd.stoppedAt) >= time(d.end))) fail("เวลาเครื่องหยุดต้องอยู่ก่อนเวลากลับมาผลิต และไม่อยู่ในอนาคต");
      const wrongSince = wo.restoration.findLast((r) => time(r.start) <= time(d.start));
      if (wo.type === "BM" && wo.machineCondition === "stopped") {
        if (time(cmd.stoppedAt) > time(wo.reportedAt)) fail("เครื่องที่แจ้งว่าหยุด ต้องหยุดก่อนหรือพร้อมเวลาแจ้ง");
        wo.restoration[0].start = cmd.stoppedAt; wo.detectedAt = cmd.stoppedAt;
      } else if (time(cmd.stoppedAt) < time(wrongSince?.start ?? wo.reportedAt)) fail("ก่อนหน้านั้นเครื่องยังเดินอยู่ เวลาหยุดต้องไม่ก่อนเวลาแจ้งหรือเวลาเปิดใหม่");
      audit(wo.no, "แก้เวลาเครื่องหยุด", auth, { before: d.start, after: cmd.stoppedAt, reason }); d.start = cmd.stoppedAt;
      event(wo, auth, `แก้เวลาเครื่องหยุด: ${reason}`); return { db };
    }

    case "approveUnknownCause": {
      const auth = allow(["manager"], "อนุมัติได้เฉพาะผู้จัดการบำรุง"); const reason = need(cmd.reason, "ระบุเหตุผล");
      if (wo.status !== "Restored" || !needsManagerException(wo)) fail("ใบนี้ไม่ต้องขอข้อยกเว้น");
      if (didRepair(wo, actor)) fail("ผู้ที่ซ่อมงานนี้อนุมัติเองไม่ได้");
      wo.exceptionApprovedBy = actor; wo.unknownCauseReason = reason; event(wo, auth, `อนุมัติปิดโดยไม่ทราบสาเหตุ: ${reason}`);
      audit(wo.no, "อนุมัติข้อยกเว้นสาเหตุราก", auth, { reason }); send(holders(db, "supervisor", now), wo, "ข้อยกเว้นอนุมัติแล้ว ปิดงานได้"); return { db };
    }

    case "comment": {
      if (!canComment(wo, actor)) fail("เขียนข้อความในใบนี้ไม่ได้"); const text = need(cmd.text, "พิมพ์ข้อความก่อน");
      const before = wo.comments.map((c) => c.by); wo.comments.push({ id: nid("c"), by: actor, at: now, text });
      send([wo.reporter, wo.lead, ...wo.members, ...before, ...holders(db, "supervisor", now)], wo, `${userName(actor)}: ${text.length > 60 ? `${text.slice(0, 60)}…` : text}`);
      return { db };
    }

    case "requestHelp": {
      if (!canAskHelp(wo, actor)) fail("ขอได้เฉพาะช่างในใบงานนี้ และยังไม่มีคำขอค้าง"); const reason = need(cmd.reason, "ระบุว่าต้องการอะไร");
      const label = cmd.kind === "help" ? "ขอคนช่วย" : "ขอส่งต่องาน";
      wo.help = { by: actor, at: now, kind: cmd.kind, reason }; event(wo, undefined, `${label}: ${reason}`); audit(wo.no, label, undefined, { reason });
      send(holders(db, "supervisor", now), wo, `${userName(actor)} ${label}`, "warning"); return { db };
    }

    case "closeHelp": {
      const h = wo.help ?? fail("ไม่มีคำขอค้าง"); const auth = h.by === actor ? undefined : allow(["supervisor"], "ปิดคำขอได้เฉพาะผู้ขอหรือหัวหน้าบำรุง");
      wo.help = undefined; event(wo, auth, "ปิดคำขอของช่าง"); audit(wo.no, "ปิดคำขอของช่าง", auth); send([h.by], wo, "หัวหน้าปิดคำขอของคุณ ทำงานเดิมต่อ"); return { db };
    }

    case "partsEta": {
      const auth = recorder(); if (wo.status !== "WaitingParts") fail("ระบุได้เฉพาะตอนรออะไหล่");
      if (!cmd.eta || time(cmd.eta) <= time(now)) fail("เวลาที่คาดว่าจะได้อะไหล่ต้องอยู่ในอนาคต");
      audit(wo.no, "แก้เวลาที่คาดว่าได้อะไหล่", auth, { before: wo.partsEta, after: cmd.eta }); wo.partsEta = cmd.eta;
      event(wo, auth, `คาดว่าได้อะไหล่ ${fmtDateTime(cmd.eta)}`); send([wo.lead, ...holders(db, "supervisor", now)], wo, `คาดว่าได้อะไหล่ ${fmtDateTime(cmd.eta)}`); return { db };
    }

    case "productionReady": {
      const auth = allow(["prod_supervisor"], "เฉพาะหัวหน้าฝ่ายผลิต");
      if (wo.status !== "WaitingProduction" || wo.productionReadyAt) fail("ใบนี้ไม่ได้รอฝ่ายผลิต");
      // The status stays until the technician is back, so waiting is not counted as hands-on repair time.
      wo.productionReadyAt = now; event(wo, auth, "ฝ่ายผลิตพร้อมแล้ว"); audit(wo.no, "ฝ่ายผลิตพร้อมแล้ว", auth);
      send([wo.lead, ...wo.members], wo, "ฝ่ายผลิตพร้อมแล้ว ซ่อมต่อได้", "warning"); return { db };
    }

    case "requestCancel": {
      if (wo.reporter !== actor) fail("ขอยกเลิกได้เฉพาะผู้แจ้ง"); if (!isCancellable(wo.status)) fail("ช่างเริ่มซ่อมแล้ว ขอยกเลิกไม่ได้");
      if (wo.cancelRequest) fail("ส่งคำขอยกเลิกไว้แล้ว"); const reason = need(cmd.reason, "ระบุเหตุผลที่ขอยกเลิก");
      wo.cancelRequest = { by: actor, at: now, reason }; event(wo, undefined, `ผู้แจ้งขอยกเลิก: ${reason}`); audit(wo.no, "ขอยกเลิกใบ", undefined, { reason });
      send([...holders(db, "supervisor", now), wo.lead], wo, "ผู้แจ้งขอยกเลิกใบ", "warning"); return { db };
    }

    case "declineCancel": {
      const auth = allow(["supervisor"], "ตอบคำขอได้เฉพาะหัวหน้าบำรุง"); const req = wo.cancelRequest ?? fail("ไม่มีคำขอยกเลิก"); const reason = need(cmd.reason, "ระบุเหตุผลที่ไม่ยกเลิก");
      wo.cancelRequest = undefined; event(wo, auth, `ไม่ยกเลิกใบ: ${reason}`); audit(wo.no, "ไม่อนุมัติการยกเลิก", auth, { reason });
      send([req.by, wo.lead], wo, `ไม่ยกเลิกใบ: ${reason}`); return { db };
    }

    case "requestPause": case "approvePause": case "declinePause":
      return fail("การหยุดนับ SLA ใช้ได้เมื่อต่อกับระบบจริงเท่านั้น");

    case "correctAsset": {
      const auth = allow(["supervisor"], "แก้เครื่องได้เฉพาะหัวหน้าบำรุง"); const reason = need(cmd.reason, "ระบุเหตุผลที่แก้เครื่อง");
      if (isVoid(wo.status) || wo.status === "Closed") fail("ใบงานนี้จบแล้ว แก้ไม่ได้");
      const next = assetById(cmd.assetId) ?? fail("เลือกเครื่องก่อน"); if (next.id === wo.assetId) fail("เป็นเครื่องเดิมอยู่แล้ว");
      const label = (id: string) => { const a = assetById(id); return a ? `${a.code} ${a.name}` : id; };
      audit(wo.no, "แก้เครื่องที่แจ้งผิด", auth, { before: label(wo.assetId), after: label(next.id), reason }); event(wo, auth, `แก้เครื่อง ${label(wo.assetId)} → ${label(next.id)}: ${reason}`);
      wo.assetId = next.id; send([wo.reporter, wo.lead, ...wo.members], wo, `แก้เครื่องเป็น ${next.name}`, "warning"); return { db };
    }

    case "duty": {
      allow(["technician"], "เฉพาะช่างเข้ากะได้");
      db.onDuty = db.onDuty.filter((u) => u !== actor); if (cmd.on) db.onDuty.push(actor);
      audit("กะ", cmd.on ? "เข้ากะ" : "ออกกะ"); return { db };
    }

    case "delegate": {
      const mine = USERS.find((u) => u.id === actor)!; const boss = USERS.find((u) => u.id === cmd.principal); const deputy = USERS.find((u) => u.id === cmd.deputy);
      if (!boss || !["supervisor", "prod_supervisor", "manager"].includes(boss.role)) return fail("ตั้งผู้แทนได้เฉพาะตำแหน่งหัวหน้าหรือผู้จัดการ");
      // Checked on the user's own role: a deputy must not be able to pass the authority on.
      if (mine.role !== "admin" && actor !== cmd.principal) fail("ตั้งผู้แทนได้เฉพาะของตัวเอง หรือให้ผู้ดูแลระบบตั้งให้");
      if (!deputy || deputy.id === boss.id || deputy.role === "viewer" || deputy.role === "admin") return fail("เลือกผู้รักษาการก่อน");
      if (!(time(cmd.from) < time(cmd.to)) || time(cmd.to) <= time(now)) fail("ช่วงเวลาไม่ถูกต้อง");
      db.actings.unshift({ id: nid("ac"), principal: boss.id, deputy: deputy.id, from: cmd.from, to: cmd.to, createdBy: actor });
      audit("ผู้รักษาการ", "ตั้งผู้รักษาการ", undefined, { after: `${deputy.name} แทน ${boss.name}` }); return { db };
    }

    case "cancelDelegation": {
      const a = db.actings.find((x) => x.id === cmd.id && !x.cancelledAt) ?? fail("ไม่พบรายการ");
      if (a.principal !== actor && USERS.find((u) => u.id === actor)?.role !== "admin") fail("ยกเลิกได้เฉพาะเจ้าของหรือผู้ดูแลระบบ");
      a.cancelledAt = now; audit("ผู้รักษาการ", "ยกเลิกผู้รักษาการ", undefined, { before: `${userName(a.deputy)} แทน ${userName(a.principal)}` }); return { db };
    }

    case "read":
      for (const n of db.notifications) if (n.to === actor && !n.readAt && (!cmd.id || n.id === cmd.id)) n.readAt = now;
      return { db };
  }

  function announce(to: WoStatus, before: WoStatus) {
    const crew = [wo.lead, ...wo.members]; const sup = holders(db, "supervisor", now); const prod = holders(db, "prod_supervisor", now);
    if (to === "Acknowledged" && UNOWNED.includes(before)) send(sup, wo, `${userName(actor)} รับงานเอง รอคัดกรองย้อนหลัง`);
    if (to === "WaitingParts") send(sup, wo, wo.partsEta ? `งานรออะไหล่ คาดว่าได้ ${fmtDateTime(wo.partsEta)}` : "งานรออะไหล่", "warning");
    if (to === "WaitingProduction") send(prod, wo, "ช่างรอฝ่ายผลิต", "warning");
    if (to === "Testing") send(prod, wo, "ซ่อมเสร็จ รอยืนยันเครื่อง", "warning");
    if (to === "Repairing" && before === "Testing") send(crew, wo, "ทดสอบไม่ผ่าน ซ่อมต่อ", "critical");
    if (to === "Restored") { send(sup, wo, "เครื่องกลับมาผลิตได้ รอปิดงาน"); if (needsManagerException(wo)) send(holders(db, "manager", now), wo, "ไม่ทราบสาเหตุราก รออนุมัติข้อยกเว้น", "warning"); }
    if (to === "Reopened") send([...sup, ...crew, ...(isUrgent(wo) ? db.onDuty : [])], wo, "เครื่องเสียอีก งานถูกเปิดใหม่", "critical");
    const forReporter: Partial<Record<WoStatus, string>> = { Acknowledged: `${userName(wo.lead)} รับงานของคุณแล้ว`, OnSite: "ช่างถึงหน้างานแล้ว", Restored: "เครื่องกลับมาผลิตได้แล้ว" };
    if (forReporter[to]) send([wo.reporter], wo, forReporter[to]);
    if (isVoid(to) || to === "Closed") send([wo.reporter], wo, `ใบแจ้งของคุณ: ${STATUS_LABEL[to]}`);
  }
}

function notify(db: Db, nid: (p: string) => string, now: string, to: (string | undefined)[], w: WorkOrder, title: string, level: Notification["level"]) {
  for (const u of new Set(to)) if (u) db.notifications.unshift({ id: nid("n"), at: now, to: u, title, body: `${w.no} · ${w.title}`, woId: w.id, level });
}

/** SLA alerts: 50% → technician, 80% → supervisor, breach → manager (P1/P2) or supervisor (P3/P4). Each is sent once per priority. */
export function runSlaAlerts(input: Db, now: string): Db {
  let db = input;
  for (const w of input.workOrders) {
    if (!isActive(w.status)) continue;
    for (const m of computeSla(w, now)) {
      if (m.done || m.state === "ok" || m.state === "met") continue;
      const reached = (["warning", "escalated", "breached"] as const).slice(0, ["warning", "escalated", "breached"].indexOf(m.state) + 1);
      for (const level of reached) {
        const key = `${w.id}:${m.label}:${w.priority}:${level}`;
        if (db.slaSent.includes(key)) continue;
        if (db === input) db = structuredClone(input);
        db.slaSent.push(key);
        const to = level === "warning" ? (w.lead ? [w.lead, ...w.members] : db.onDuty)
          : holders(db, level === "breached" && (w.priority === "P1" || w.priority === "P2") ? "manager" : "supervisor", now);
        const title = level === "warning" ? `${m.label} SLA ใช้ไป 50%` : level === "escalated" ? `${m.label} SLA ใช้ไป 80%${w.lead ? "" : " ยังไม่มีคนรับ"}` : `เกิน ${m.label} SLA`;
        notify(db, (p) => `${p}${++db.seq}`, now, to, w, title, level === "breached" ? "critical" : "warning");
      }
    }
  }
  return db;
}
