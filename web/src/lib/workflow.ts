import type { Role, WoStatus } from "./types";

export const STATUS_LABEL: Record<WoStatus, string> = {
  Submitted: "แจ้งแล้ว", UnderTriage: "กำลังคัดกรอง", Rejected: "ปฏิเสธ", Cancelled: "ยกเลิก", Duplicate: "ใบซ้ำ", Assigned: "มอบหมายแล้ว",
  Acknowledged: "รับทราบ", OnSite: "ถึงหน้างาน", Diagnosing: "วิเคราะห์สาเหตุ", Repairing: "กำลังซ่อม",
  WaitingParts: "รออะไหล่", WaitingProduction: "รอฝ่ายผลิต", Testing: "ทดสอบเครื่อง",
  Restored: "กลับมาผลิตได้", Closed: "ปิดงาน", Reopened: "เปิดใหม่",
};

export const MAIN_FLOW: WoStatus[] = [
  "Submitted", "UnderTriage", "Assigned", "Acknowledged", "OnSite", "Diagnosing", "Repairing", "Testing", "Restored", "Closed",
];
/** Never became a repair job: excluded from SLA and KPIs. */
export const VOID: WoStatus[] = ["Rejected", "Cancelled", "Duplicate"];
/** Waiting for somebody to take the job. */
export const UNOWNED: WoStatus[] = ["Submitted", "UnderTriage", "Reopened"];
export const isVoid = (s: WoStatus) => VOID.includes(s);
/** Repair still in progress (the machine has not been handed back). */
export const isActive = (s: WoStatus) => !isVoid(s) && s !== "Restored" && s !== "Closed";

export interface Transition { to: WoStatus; roles: Role[]; label: string; reason?: string; secondary?: boolean }

const WAIT_PARTS: Transition = { to: "WaitingParts", roles: ["technician", "supervisor"], label: "รออะไหล่", reason: "รออะไหล่อะไร", secondary: true };
const SELF_ACCEPT: Transition = { to: "Acknowledged", roles: ["technician"], label: "รับงานนี้เอง" };
const VOIDING: Transition[] = [
  { to: "Duplicate", roles: ["supervisor"], label: "เป็นใบซ้ำ", secondary: true },
  { to: "Cancelled", roles: ["supervisor"], label: "ยกเลิกงาน", reason: "เหตุผลที่ยกเลิก", secondary: true },
];

/**
 * Validated workflow. The real backend (Go) must enforce the same table.
 * Moving to "Assigned" is not listed: it always goes through the `assign` command, which needs a technician.
 */
export const TRANSITIONS: Partial<Record<WoStatus, Transition[]>> = {
  Submitted: [{ to: "UnderTriage", roles: ["supervisor"], label: "เริ่มคัดกรอง", secondary: true }, SELF_ACCEPT, ...VOIDING],
  UnderTriage: [
    SELF_ACCEPT,
    { to: "Rejected", roles: ["supervisor"], label: "ปฏิเสธ (ไม่ใช่งานซ่อม)", reason: "เหตุผลที่ปฏิเสธ", secondary: true },
    ...VOIDING,
  ],
  Assigned: [{ to: "Acknowledged", roles: ["technician"], label: "รับทราบงาน" }, ...VOIDING],
  Acknowledged: [{ to: "OnSite", roles: ["technician"], label: "ถึงหน้างาน" }, ...VOIDING],
  OnSite: [{ to: "Diagnosing", roles: ["technician"], label: "เริ่มวิเคราะห์" }, ...VOIDING],
  Diagnosing: [{ to: "Repairing", roles: ["technician"], label: "เริ่มซ่อม" }, WAIT_PARTS, ...VOIDING],
  Repairing: [
    { to: "Testing", roles: ["technician"], label: "ซ่อมเสร็จ → ทดสอบ" },
    WAIT_PARTS,
    { to: "WaitingProduction", roles: ["technician", "supervisor"], label: "รอฝ่ายผลิต", reason: "รอฝ่ายผลิตเรื่องอะไร", secondary: true },
  ],
  WaitingParts: [{ to: "Repairing", roles: ["technician"], label: "ได้อะไหล่ → ซ่อมต่อ" }],
  WaitingProduction: [{ to: "Repairing", roles: ["technician"], label: "ซ่อมต่อ" }],
  Testing: [
    { to: "Restored", roles: ["prod_supervisor"], label: "ยืนยันกลับมาผลิตได้" },
    { to: "Repairing", roles: ["prod_supervisor", "supervisor"], label: "ทดสอบไม่ผ่าน → ซ่อมต่อ", reason: "ทดสอบไม่ผ่านเพราะอะไร", secondary: true },
  ],
  Restored: [
    { to: "Closed", roles: ["supervisor"], label: "อนุมัติปิดงาน" },
    { to: "Reopened", roles: ["prod_supervisor", "supervisor"], label: "เสียอีก → เปิดใหม่", reason: "อาการที่กลับมา", secondary: true },
  ],
  Reopened: [SELF_ACCEPT],
};

/** The reporter can ask to withdraw a report only while the supervisor may still cancel it. */
export const isCancellable = (s: WoStatus) => !!TRANSITIONS[s]?.some((t) => t.to === "Cancelled");

export const ROLE_LABEL: Record<Role, string> = {
  operator: "พนักงานผลิต", technician: "ช่างซ่อมบำรุง", supervisor: "หัวหน้าบำรุง (Maintenance Supervisor)",
  manager: "ผู้จัดการบำรุง (Maintenance Manager)", prod_supervisor: "หัวหน้าฝ่ายผลิต", admin: "ผู้ดูแลระบบ", viewer: "ผู้ตรวจสอบ (อ่านอย่างเดียว)",
};

// ---- Menu / page access -------------------------------------------------
const ALL: Role[] = ["operator", "technician", "supervisor", "manager", "prod_supervisor", "admin", "viewer"];
const MAINT: Role[] = ["technician", "supervisor", "manager", "admin", "viewer"];
const MGMT: Role[] = ["supervisor", "manager", "admin", "viewer"];
export const PAGE_ROLES: Record<string, Role[]> = {
  "/": ALL, "/notifications": ALL, "/work-orders": ALL, "/assets": ALL,
  "/report": ALL.filter((r) => r !== "viewer"), "/requests": ["supervisor", "manager", "viewer"],
  "/pm": MAINT, "/checklists": MAINT, "/meters": MAINT, "/parts": MAINT,
  "/purchase-orders": MGMT, "/vendors": MGMT, "/costs": MGMT,
  "/files": [...MAINT, "prod_supervisor"], "/locations": [...MAINT, "prod_supervisor"], "/analytics": [...MGMT, "prod_supervisor"],
  "/delegations": ["supervisor", "prod_supervisor", "manager", "admin"],
  "/users": ["admin"], "/settings/sla": ["admin", "manager", "supervisor"], "/settings/choices": ["admin"], "/audit": ["admin", "manager", "viewer"],
};
const pageOf = (path: string, pages: object) => Object.keys(pages).filter((p) => p === path || (p !== "/" && path.startsWith(p + "/"))).sort((a, b) => b.length - a.length)[0];
export function canOpen(path: string, roles: Role[]) {
  const key = pageOf(path, PAGE_ROLES);
  return !key || PAGE_ROLES[key].some((r) => roles.includes(r));
}

/** The pages that work with the API, and the permission each one needs. The other modules exist only in the demo. */
const PAGE_PERMISSION: Record<string, string | null> = {
  "/": null, "/password": null, "/q": null, "/notifications": null, "/work-orders": "wo.read", "/assets": "org.read", "/report": "breakdown.create", "/requests": null,
  "/analytics": "report.read", "/delegations": "acting.manage", "/users": "user.admin", "/settings/sla": "sla.read", "/audit": "audit.read", "/locations": "master.write", "/settings/choices": "master.write",
};
export function canOpenWith(path: string, permissions: string[], roles: Role[]) {
  const key = pageOf(path, PAGE_PERMISSION); if (!key) return false;
  if (key === "/requests") return canOpen(key, roles);
  const needed = PAGE_PERMISSION[key]; return !needed || permissions.includes(needed);
}
