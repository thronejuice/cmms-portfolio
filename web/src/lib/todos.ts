import type { Db, Role, WoStatus, WorkOrder } from "./types";
import { authorities, didRepair, isCrew, isUrgent, needsManagerException } from "./engine";
import { UNOWNED, isActive } from "./workflow";
import { technicians, userName } from "./directory";

export interface Todo { wo: WorkOrder; text: string; urgent?: boolean }

const CREW_STEP: Partial<Record<WoStatus, string>> = {
  Assigned: "กดรับทราบงาน", Acknowledged: "ไปหน้างาน", OnSite: "เริ่มวิเคราะห์สาเหตุ", Diagnosing: "สรุปสาเหตุ แล้วเริ่มซ่อม", Repairing: "ซ่อมให้เสร็จ แล้วส่งทดสอบ",
};
const missingRecord = (w: WorkOrder) => w.type === "BM" && (!w.failureCategory || !w.rootCause || !w.repairAction);

function step(db: Db, w: WorkOrder, userId: string, role: Role, now: string): Omit<Todo, "wo"> | undefined {
  const own = didRepair(w, userId);
  if (role === "technician") {
    if (UNOWNED.includes(w.status)) return isUrgent(w) && db.onDuty.includes(userId) ? { text: "งานด่วน ยังไม่มีคนรับ", urgent: true } : undefined;
    if (!isCrew(w, userId)) return;
    if (w.status === "WaitingProduction" && w.productionReadyAt) return { text: "ฝ่ายผลิตพร้อมแล้ว ซ่อมต่อ" };
    if (w.status === "WaitingParts" && w.partsEta && new Date(w.partsEta) <= new Date(now)) return { text: "ถึงเวลาที่คาดว่าได้อะไหล่ ตรวจแล้วซ่อมต่อ" };
    if ((w.status === "Testing" || w.status === "Restored") && w.lead === userId && missingRecord(w)) return { text: "กรอกผลซ่อมให้ครบ" };
    return CREW_STEP[w.status] ? { text: CREW_STEP[w.status]! } : undefined;
  }
  if (role === "supervisor") {
    if (w.cancelRequest) return { text: "ตอบคำขอยกเลิกจากผู้แจ้ง" };
    if (w.help) return { text: w.help.kind === "help" ? "ช่างขอคนช่วย" : "ช่างขอส่งต่องาน", urgent: true };
    if (w.type === "BM" && UNOWNED.includes(w.status)) return { text: "คัดกรองและมอบหมายช่าง", urgent: isUrgent(w) };
    if (w.type === "BM" && isActive(w.status) && !w.triagedAt) return { text: "คัดกรองย้อนหลัง (ช่างรับงานเอง)" };
    if (w.status === "Restored" && !own && !(needsManagerException(w) && !w.exceptionApprovedBy)) return { text: missingRecord(w) ? "ติดตามผลซ่อมที่ยังไม่ครบ แล้วปิดงาน" : "ตรวจและปิดงาน" };
  }
  if (role === "prod_supervisor") {
    if (w.status === "Testing" && !own) return { text: "ยืนยันว่าเครื่องกลับมาผลิตได้", urgent: true };
    if (w.pauseRequest) return { text: "ช่างขอหยุดนับ SLA ช่วงรอฝ่ายผลิต", urgent: true };
    if (w.status === "WaitingProduction" && !w.productionReadyAt) return { text: "ช่างรอฝ่ายผลิตปล่อยเครื่อง", urgent: true };
  }
  if (role === "manager" && w.status === "Restored" && !own && needsManagerException(w) && !w.exceptionApprovedBy) return { text: "อนุมัติปิดงานที่ไม่ทราบสาเหตุราก" };
}

/** What this person has to do now, for their own role and any role they are acting in. Urgent first, then by priority and age. */
export function todosFor(db: Db, userId: string, now: string): Todo[] {
  return db.workOrders.flatMap((wo) => { for (const { role: r } of authorities(db, userId, now, wo)) { const t = step(db, wo, userId, r, now); if (t) return [{ wo, ...t }]; } return []; })
    .sort((a, b) => +!!b.urgent - +!!a.urgent || a.wo.priority.localeCompare(b.wo.priority) || new Date(a.wo.reportedAt).getTime() - new Date(b.wo.reportedAt).getTime());
}

const WAITING_FOR: Partial<Record<WoStatus, string>> = {
  Submitted: "หัวหน้าบำรุงคัดกรอง", UnderTriage: "หัวหน้าบำรุงมอบหมายช่าง", Reopened: "หัวหน้าบำรุงมอบหมายช่าง", WaitingParts: "อะไหล่", Testing: "หัวหน้าฝ่ายผลิตยืนยันเครื่อง", Restored: "หัวหน้าบำรุงปิดงาน",
};
/** Whose move it is, in one phrase, for people who have nothing to do on this job. */
export function waitingFor(w: WorkOrder): string | undefined {
  if (w.status === "WaitingProduction") return w.productionReadyAt ? "ช่างกลับมาซ่อมต่อ" : "หัวหน้าฝ่ายผลิตปล่อยเครื่อง";
  if (w.status === "Restored" && needsManagerException(w) && !w.exceptionApprovedBy) return "ผู้จัดการบำรุงอนุมัติข้อยกเว้น";
  return WAITING_FOR[w.status] ?? (isActive(w.status) ? `ช่าง${w.lead ? ` ${userName(w.lead)}` : ""}` : undefined);
}
export const crewLoad = (db: Db, assetId?: string) => technicians(assetId).map((u) => ({ user: u, onDuty: db.onDuty.includes(u.id), jobs: db.workOrders.filter((w) => isActive(w.status) && isCrew(w, u.id)).sort((a, b) => a.priority.localeCompare(b.priority)) }));
