import type { AuditEntry, WorkOrder } from "./types";
import { assetById, userName } from "@/lib/directory";
import { computeSla, downtimeMin } from "./sla";
import { handsOnMin } from "./kpi";
import { STATUS_LABEL } from "./workflow";
import { toInput } from "./time";

type Cell = string | number | undefined;
/** Quotes when needed, and prefixes text that a spreadsheet would run as a formula. */
export const csvCell = (v: Cell) => {
  if (v === undefined) return "";
  const s = typeof v === "string" && /^[=+\-@\t\r]/.test(v) ? `'${v}` : String(v);
  return /[",\n\r]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
};
const t = (iso?: string) => (iso ? toInput(iso).replace("T", " ") : undefined);

export function workOrdersCsv(wos: WorkOrder[], now: string) {
  const head = ["เลขที่", "ประเภท", "รหัสเครื่อง", "เครื่อง", "ไลน์", "อาการ", "Priority", "สถานะ", "ผู้แจ้ง", "ช่างหลัก", "เวลาแจ้ง", "เครื่องหยุด", "รับทราบ", "ถึงหน้างาน", "กลับมาผลิต", "ปิดงาน",
    "Downtime (นาที)", "ซ่อมจริง (นาที)", "Response", "Arrival", "Restoration", "ประเภทความเสีย", "สาเหตุราก", "วิธีซ่อม", "สาเหตุเกิน SLA"];
  const rows = wos.map((w): Cell[] => {
    const a = assetById(w.assetId); const sla = computeSla(w, now);
    const verdict = (l: string) => { const m = sla.find((x) => x.label === l); return !m ? undefined : m.state === "breached" ? "เกิน" : m.done ? "ทัน" : "กำลังนับ"; };
    return [w.no, w.type, a?.code, a?.name, a?.line, w.title, w.priority, STATUS_LABEL[w.status], userName(w.reporter), w.lead && userName(w.lead), t(w.reportedAt), t(w.downtimes[0]?.start), t(w.acknowledgedAt), t(w.arrivedAt), t(w.restoredAt), t(w.closedAt),
      Math.round(downtimeMin(w, now)), Math.round(handsOnMin(w, now)), verdict("Response"), verdict("Arrival"), verdict("Restoration"), w.failureCategory, w.rootCause, w.repairAction, w.breachReason];
  });
  return toCsv([head, ...rows]);
}
const toCsv = (rows: Cell[][]) => rows.map((r) => r.map(csvCell).join(",")).join("\r\n");
/** Audit values are plain text, except some that hold a timestamp. */
export const auditValue = (v?: string) => (v && /^\d{4}-\d\d-\d\dT/.test(v) ? t(v) : v);
export const auditCsv = (rows: AuditEntry[]) => toCsv([["เวลา", "ผู้ทำ", "ทำแทน", "รายการ", "การกระทำ", "เดิม", "ใหม่", "เหตุผล"],
  ...rows.map((a): Cell[] => [t(a.at), userName(a.actor), a.onBehalfOf && userName(a.onBehalfOf), a.entity, a.action, auditValue(a.before), auditValue(a.after), a.reason])]);

export function downloadCsv(name: string, csv: string) {
  // BOM so Excel opens Thai text correctly.
  const url = URL.createObjectURL(new Blob(["\ufeff" + csv], { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a"); a.href = url; a.download = name; a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
