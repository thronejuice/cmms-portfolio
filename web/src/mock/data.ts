// ALL DATA BELOW IS FICTIONAL (Demo Auto Parts Co.). No real company, people, assets or figures.
import type { Asset, AuditEntry, Db, Period, Priority, User, WoEvent, WoStatus, WorkLog, WorkOrder } from "@/lib/types";
import { slaFor } from "@/lib/sla";
import { STATUS_LABEL } from "@/lib/workflow";

export const NOW = "2026-11-23T10:00:00+07:00";
export const COMPANY = "Demo Auto Parts Co.";

export const USERS: User[] = [
  { id: "u1", name: "สมชาย ใจดี", role: "operator", employeeCode: "E1001" },
  { id: "u2", name: "วิภา ศรีสุข", role: "technician", employeeCode: "M2001", team: "Mechanical" },
  { id: "u3", name: "ณัฐ พรหมมา", role: "technician", employeeCode: "M2002", team: "Electrical" },
  { id: "u4", name: "ธนา วงศ์ไทย", role: "supervisor", employeeCode: "M3001" },
  { id: "u5", name: "ปราณี มั่นคง", role: "manager", employeeCode: "M4001" },
  { id: "u6", name: "อนุชา เรืองศรี", role: "prod_supervisor", employeeCode: "P3001" },
  { id: "u7", name: "ผู้ดูแลระบบ", role: "admin", employeeCode: "A0001" },
  { id: "u8", name: "มานี ตรวจดี", role: "viewer", employeeCode: "Q5001" },
];
export const userName = (id?: string) => USERS.find((u) => u.id === id)?.name ?? id ?? "-";

export const LINES = ["LN-01 ปั๊มขึ้นรูป", "LN-02 เชื่อม", "LN-03 CNC", "LN-04 ฉีดพลาสติก", "LN-05 ประกอบ"];

const A = (n: number, code: string, name: string, line: string, c: "A" | "B" | "C", mf: string, model: string, y: string): Asset =>
  ({ id: `a${n}`, code, name, line, area: "AREA-1", criticality: c, manufacturer: mf, model, installed: y });
export const ASSETS: Asset[] = [
  A(1, "DAP-A1-LN01-0001", "เครื่องปั๊ม 250T #1", LINES[0], "A", "Acme Press", "AP-250", "2019-03-01"),
  A(2, "DAP-A1-LN01-0002", "เครื่องปั๊ม 160T #2", LINES[0], "B", "Acme Press", "AP-160", "2020-06-15"),
  A(3, "DAP-A1-LN02-0001", "หุ่นยนต์เชื่อม R1", LINES[1], "A", "RoboWeld", "RW-6", "2021-01-10"),
  A(4, "DAP-A1-LN02-0002", "หุ่นยนต์เชื่อม R2", LINES[1], "A", "RoboWeld", "RW-6", "2021-01-10"),
  A(5, "DAP-A1-LN03-0001", "CNC Lathe #1", LINES[2], "B", "Nordic CNC", "NL-300", "2018-09-20"),
  A(6, "DAP-A1-LN03-0002", "CNC Mill #2", LINES[2], "B", "Nordic CNC", "NM-500", "2018-09-20"),
  A(7, "DAP-A1-LN04-0001", "เครื่องฉีดพลาสติก 350T", LINES[3], "A", "PlastoJet", "PJ-350", "2022-02-02"),
  A(8, "DAP-A1-LN04-0002", "Chiller หล่อเย็น", LINES[3], "B", "CoolTech", "CT-40", "2022-02-02"),
  A(9, "DAP-A1-LN05-0001", "สายพานลำเลียงประกอบ", LINES[4], "C", "ConveyX", "CX-12", "2020-11-11"),
  A(10, "DAP-A1-LN05-0002", "Air Compressor 37kW", LINES[4], "A", "AirPro", "AP-37", "2017-05-05"),
];
export const assetById = (id: string) => ASSETS.find((a) => a.id === id);

const t = (d: string, hm: string) => `${d}T${hm}:00+07:00`;
const plus = (iso: string, m: number) => new Date(new Date(iso).getTime() + m * 60000).toISOString();
const ev = (at: string, status: WoStatus, actor: string, note?: string): WoEvent => ({ at, status, actor, note });
const log = (user: string, activity: string, start: string, end: string): WorkLog => ({ id: `${user}-${start}`, user, activity, start, end });

/** `stoppedAt` / `restoredAt` are expanded into the downtime and Restoration periods. */
const base = ({ stoppedAt, ...o }: Partial<WorkOrder> & Pick<WorkOrder, "no" | "assetId" | "title" | "priority" | "status" | "reportedAt"> & { stoppedAt?: string }): WorkOrder => {
  const period = (start: string): Period[] => [{ start, end: o.restoredAt }];
  return {
    id: o.no, type: "BM", symptom: o.title, reporter: "u1", machineCondition: "stopped", safetyRisk: false, members: [], detectedAt: stoppedAt ?? o.reportedAt,
    downtimes: stoppedAt ? period(stoppedAt) : [], restoration: (o.type ?? "BM") === "BM" ? period(stoppedAt ?? o.reportedAt) : [],
    events: [], comments: [], parts: [], workLogs: [], attachments: [], ...o,
  };
};

const D23 = "2026-11-23", D22 = "2026-11-22", D20 = "2026-11-20";
const CURRENT: WorkOrder[] = [
  base({ no: "BM-202611-0014", assetId: "a10", title: "คอมเพรสเซอร์ความดันตก เสียงผิดปกติ", priority: "P3", status: "Submitted",
    reportedAt: t(D23, "09:48"), machineCondition: "degraded", events: [ev(t(D23, "09:48"), "Submitted", "u1")] }),
  base({ no: "BM-202611-0013", assetId: "a1", title: "ปั๊มหยุดกลางจังหวะ มีเสียงดังผิดปกติ", priority: "P1", status: "Repairing",
    reportedAt: t(D23, "09:20"), stoppedAt: t(D23, "09:15"), acknowledgedAt: t(D23, "09:24"), arrivedAt: t(D23, "09:29"), triagedAt: t(D23, "09:22"), lead: "u2", failureCategory: "Mechanical",
    impactNote: "ไลน์ปั๊มหยุดทั้งไลน์", affectedQty: 120, diagnosis: "สงสัย clutch/brake",
    events: [ev(t(D23, "09:20"), "Submitted", "u1"), ev(t(D23, "09:21"), "UnderTriage", "u4"), ev(t(D23, "09:22"), "Assigned", "u4", "มอบหมาย วิภา ศรีสุข"),
      ev(t(D23, "09:24"), "Acknowledged", "u2"), ev(t(D23, "09:29"), "OnSite", "u2"), ev(t(D23, "09:31"), "Diagnosing", "u2"), ev(t(D23, "09:45"), "Repairing", "u2")],
    workLogs: [log("u2", "วิเคราะห์ clutch/brake", t(D23, "09:31"), t(D23, "09:45"))] }),
  base({ no: "BM-202611-0012", assetId: "a4", title: "หุ่นยนต์เชื่อม R2 error E-204 สายเชื่อมไม่ป้อน", priority: "P2", status: "WaitingParts",
    reportedAt: t(D23, "07:10"), stoppedAt: t(D23, "07:05"), acknowledgedAt: t(D23, "07:18"), arrivedAt: t(D23, "07:35"), triagedAt: t(D23, "07:14"), lead: "u3", failureCategory: "Electrical",
    parts: [{ code: "WF-MOT-01", name: "มอเตอร์ป้อนลวดเชื่อม", qty: 1, unit: "ชิ้น" }],
    events: [ev(t(D23, "07:10"), "Submitted", "u1"), ev(t(D23, "07:12"), "UnderTriage", "u4"), ev(t(D23, "07:14"), "Assigned", "u4", "มอบหมาย ณัฐ พรหมมา"),
      ev(t(D23, "07:18"), "Acknowledged", "u3"), ev(t(D23, "07:35"), "OnSite", "u3"), ev(t(D23, "07:38"), "Diagnosing", "u3"),
      ev(t(D23, "08:10"), "WaitingParts", "u3", "มอเตอร์ป้อนลวดเสีย รออะไหล่จากคลัง")] }),
  base({ no: "BM-202611-0011", assetId: "a7", title: "เครื่องฉีดอุณหภูมิ barrel สูงเกิน", priority: "P3", status: "Testing",
    reportedAt: t(D23, "06:40"), stoppedAt: t(D23, "06:38"), acknowledgedAt: t(D23, "06:55"), arrivedAt: t(D23, "07:20"), triagedAt: t(D23, "06:50"), lead: "u3", failureCategory: "Control/PLC", rootCause: "Sensor drift", repairAction: "Replace",
    events: [ev(t(D23, "06:40"), "Submitted", "u1"), ev(t(D23, "06:45"), "UnderTriage", "u4"), ev(t(D23, "06:50"), "Assigned", "u4", "มอบหมาย ณัฐ พรหมมา"), ev(t(D23, "06:55"), "Acknowledged", "u3"),
      ev(t(D23, "07:20"), "OnSite", "u3"), ev(t(D23, "08:12"), "Diagnosing", "u3"), ev(t(D23, "08:30"), "Repairing", "u3"), ev(t(D23, "09:40"), "Testing", "u3", "เปลี่ยน thermocouple แล้ว")],
    parts: [{ code: "TC-K-02", name: "Thermocouple type K", qty: 1, unit: "ชิ้น" }], workLogs: [log("u3", "เปลี่ยน thermocouple", t(D23, "08:30"), t(D23, "09:40"))] }),
  base({ no: "BM-202611-0010", assetId: "a9", title: "สายพานลำเลียงสะดุด", priority: "P4", status: "Restored",
    reportedAt: t(D22, "14:00"), stoppedAt: t(D22, "13:55"), acknowledgedAt: t(D22, "14:50"), arrivedAt: t(D22, "16:00"), restoredAt: t(D22, "17:30"), triagedAt: t(D22, "14:20"), lead: "u2",
    failureCategory: "Mechanical", rootCause: "Wear", repairAction: "Adjust",
    events: [ev(t(D22, "14:00"), "Submitted", "u1"), ev(t(D22, "14:10"), "UnderTriage", "u4"), ev(t(D22, "14:20"), "Assigned", "u4", "มอบหมาย วิภา ศรีสุข"), ev(t(D22, "14:50"), "Acknowledged", "u2"),
      ev(t(D22, "16:00"), "OnSite", "u2"), ev(t(D22, "16:05"), "Diagnosing", "u2"), ev(t(D22, "16:20"), "Repairing", "u2"), ev(t(D22, "17:10"), "Testing", "u2"), ev(t(D22, "17:30"), "Restored", "u6")],
    workLogs: [log("u2", "ปรับความตึงสายพาน", t(D22, "16:20"), t(D22, "17:10"))] }),
  base({ no: "BM-202611-0009", assetId: "a2", title: "เซนเซอร์ตำแหน่งแท่นปั๊มอ่านค่าเพี้ยน", priority: "P3", status: "Closed",
    reportedAt: t(D20, "10:00"), stoppedAt: t(D20, "09:50"), acknowledgedAt: t(D20, "10:10"), arrivedAt: t(D20, "10:40"), restoredAt: t(D20, "16:30"), closedAt: t(D20, "17:00"), triagedAt: t(D20, "10:05"), lead: "u3",
    failureCategory: "Sensor", rootCause: "Contamination", repairAction: "Clean", breachReason: "รอผู้เชี่ยวชาญ",
    events: [ev(t(D20, "10:00"), "Submitted", "u1"), ev(t(D20, "10:03"), "UnderTriage", "u4"), ev(t(D20, "10:05"), "Assigned", "u4", "มอบหมาย ณัฐ พรหมมา"), ev(t(D20, "10:10"), "Acknowledged", "u3"),
      ev(t(D20, "10:40"), "OnSite", "u3"), ev(t(D20, "10:45"), "Diagnosing", "u3"), ev(t(D20, "11:30"), "Repairing", "u3"), ev(t(D20, "11:40"), "WaitingProduction", "u3", "รอช่วงหยุดไลน์เพื่อถอดฝาครอบ"),
      ev(t(D20, "15:10"), "Repairing", "u3"), ev(t(D20, "16:05"), "Testing", "u3"), ev(t(D20, "16:30"), "Restored", "u6"), ev(t(D20, "17:00"), "Closed", "u4", "สาเหตุเกิน SLA: รอผู้เชี่ยวชาญ")] }),
  base({ no: "PM-202611-0031", type: "PM", assetId: "a5", title: "PM รายเดือน CNC Lathe #1 (หล่อลื่น/ตรวจแกนหมุน)", priority: "P3", reporter: "u4",
    status: "Assigned", reportedAt: t(D23, "08:00"), lead: "u2", events: [ev(t(D23, "08:00"), "Assigned", "u4")] }),
  base({ no: "IN-202611-0004", type: "Inspection", assetId: "a8", title: "ตรวจเช็ก Chiller ประจำสัปดาห์", priority: "P4", reporter: "u4",
    status: "Closed", reportedAt: t("2026-11-21", "09:00"), lead: "u3", events: [ev(t("2026-11-21", "11:00"), "Closed", "u4")] }),
];

// Deterministic closed history, so every KPI and chart is computed from real (fictional) work orders.
export const SLA_BREACH_REASONS = ["รออะไหล่", "รอผู้เชี่ยวชาญ", "รอผู้รับเหมา", "รอฝ่ายผลิตปล่อยเครื่อง", "อื่น ๆ"];
function rng(seed: number) { let s = seed; return () => ((s = (s * 1664525 + 1013904223) % 4294967296) / 4294967296); }
const r = rng(42);
type Row = [day: string, hm: string, asset: string, title: string, p: Priority, category: string, cause: string, action: string];
const HISTORY: Row[] = [
  // The 30 days before the default KPI window, so there is something to compare with.
  ["2026-09-26", "08:20", "a7", "แรงดันฉีดไม่คงที่", "P2", "Hydraulic", "Wear", "Adjust"],
  ["2026-09-28", "14:10", "a1", "คลัตช์จับช้า", "P1", "Pneumatic", "Wear", "Replace"],
  ["2026-09-30", "21:30", "a4", "หัวเชื่อมชนชิ้นงาน", "P2", "Control/PLC", "Operator error", "Reset"],
  ["2026-10-02", "10:05", "a6", "น้ำหล่อเย็นไม่ไหล", "P3", "Mechanical", "Contamination", "Clean"],
  ["2026-10-04", "03:40", "a10", "คอมเพรสเซอร์ตัดบ่อย", "P1", "Electrical", "Overload", "Replace"],
  ["2026-10-06", "16:25", "a9", "สายพานลื่น", "P4", "Mechanical", "Wear", "Adjust"],
  ["2026-10-08", "09:50", "a2", "เซนเซอร์นิ้วกดไม่ติด", "P3", "Sensor", "Contamination", "Clean"],
  ["2026-10-11", "19:15", "a3", "สายไฟแขนกลชำรุด", "P2", "Electrical", "Wear", "Replace"],
  ["2026-10-14", "07:55", "a5", "เสียงดังที่แกนหมุน", "P3", "Mechanical", "Lubrication", "Lubricate"],
  ["2026-10-16", "12:30", "a7", "ฮีตเตอร์โซน 2 ขาด", "P2", "Electrical", "Overload", "Replace"],
  ["2026-10-18", "22:05", "a8", "ปั๊มน้ำเสียงดัง", "P3", "Utility", "Wear", "Replace"],
  ["2026-10-20", "11:45", "a1", "น้ำมันรั่วที่ซีล", "P2", "Hydraulic", "Wear", "Replace"],
  ["2026-10-22", "05:20", "a4", "ลวดเชื่อมไม่ป้อน", "P2", "Mechanical", "Contamination", "Clean"],
  ["2026-10-25", "09:12", "a1", "แรงดันลมคลัตช์ตก", "P2", "Pneumatic", "Wear", "Replace"],
  ["2026-10-25", "22:40", "a3", "หุ่นยนต์เชื่อมหยุดกลางรอบ", "P2", "Electrical", "Electrical fault", "Reset"],
  ["2026-10-26", "13:05", "a7", "น้ำมันไฮดรอลิกรั่ว", "P2", "Hydraulic", "Wear", "Replace"],
  ["2026-10-28", "06:30", "a9", "สายพานหลุดแนว", "P4", "Mechanical", "Misalignment", "Adjust"],
  ["2026-10-28", "15:20", "a5", "แกนหมุนร้อน", "P3", "Mechanical", "Lubrication", "Lubricate"],
  ["2026-10-30", "10:45", "a10", "แรงดันลมต่ำ", "P1", "Pneumatic", "Contamination", "Clean"],
  ["2026-10-31", "02:15", "a4", "สายเชื่อมติด", "P2", "Mechanical", "Contamination", "Clean"],
  ["2026-11-01", "08:50", "a1", "เสียงดังที่เบรก", "P2", "Mechanical", "Wear", "Adjust"],
  ["2026-11-03", "19:10", "a6", "Error แกน Z", "P3", "Control/PLC", "Electrical fault", "Reset"],
  ["2026-11-05", "11:25", "a8", "อุณหภูมิน้ำสูง", "P3", "Utility", "Contamination", "Clean"],
  ["2026-11-06", "23:55", "a1", "เบรกลื่น", "P1", "Mechanical", "Wear", "Replace"],
  ["2026-11-09", "14:35", "a3", "สายสัญญาณขาดเป็นช่วง", "P2", "Electrical", "Wear", "Replace"],
  ["2026-11-12", "07:40", "a7", "ฮีตเตอร์ไม่ทำงาน", "P2", "Electrical", "Overload", "Replace"],
  ["2026-11-15", "16:05", "a2", "เซนเซอร์ไม่ตอบสนอง", "P3", "Sensor", "Contamination", "Clean"],
  ["2026-11-17", "09:30", "a9", "ลูกปืนสายพานเสียงดัง", "P4", "Mechanical", "Lubrication", "Lubricate"],
];
const seqByMonth: Record<string, number> = {};
const CLOSED: WorkOrder[] = HISTORY.map(([day, hm, assetId, title, priority, failureCategory, rootCause, repairAction], i) => {
  const month = day.slice(0, 7).replace("-", ""); const no = `BM-${month}-${String((seqByMonth[month] = (seqByMonth[month] ?? 0) + 1)).padStart(4, "0")}`;
  const cfg = slaFor(priority); const lead = ["Electrical", "Control/PLC", "Sensor"].includes(failureCategory) ? "u3" : "u2";
  const reportedAt = t(day, hm); const stoppedAt = plus(reportedAt, -Math.round(2 + r() * 8));
  const ack = Math.round(cfg.response * (0.4 + r() * 0.7)); const arrive = ack + Math.round((cfg.arrival - cfg.response) * (0.3 + r() * 0.8));
  const total = Math.max(arrive + 20, Math.round(cfg.restoration * (0.45 + r() * 0.65))); const work = total - arrive;
  const at = (m: number) => plus(reportedAt, m);
  const diag = arrive + 2, repair = arrive + Math.round(work * 0.3), test = arrive + Math.round(work * 0.88);
  const late = ack > cfg.response || arrive > cfg.arrival || (new Date(at(total)).getTime() - new Date(stoppedAt).getTime()) / 60000 > cfg.restoration;
  const breachReason = late ? SLA_BREACH_REASONS[i % 4] : undefined;
  return base({ no, assetId, title, priority, status: "Closed", failureCategory, rootCause, repairAction, lead, reportedAt, stoppedAt, breachReason,
    triagedAt: reportedAt, acknowledgedAt: at(ack), arrivedAt: at(arrive), restoredAt: at(total), closedAt: at(total + 30),
    events: [ev(reportedAt, "Submitted", "u1"), ev(at(ack), "Acknowledged", lead), ev(at(arrive), "OnSite", lead), ev(at(diag), "Diagnosing", lead), ev(at(repair), "Repairing", lead),
      ev(at(test), "Testing", lead), ev(at(total), "Restored", "u6"), ev(at(total + 30), "Closed", "u4", breachReason && `สาเหตุเกิน SLA: ${breachReason}`)],
    workLogs: [log(lead, repairAction, at(diag), at(test))] });
}).reverse();

export const WORK_ORDERS: WorkOrder[] = [...CURRENT, ...CLOSED];
/** The sample history as audit entries, newest first, so the log is searchable from the start. */
const SEED_AUDIT: AuditEntry[] = WORK_ORDERS.flatMap((w) => w.events.map((e, i): AuditEntry => ({
  id: `au-${w.no}-${i}`, at: e.at, actor: e.actor, entity: w.no, action: e.status === "Submitted" ? "แจ้งซ่อม" : e.status === "Assigned" ? "มอบหมายช่าง" : "เปลี่ยนสถานะ",
  before: i ? STATUS_LABEL[w.events[i - 1].status] : undefined, after: STATUS_LABEL[e.status], reason: e.note,
}))).sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime());
export const seedDb = (): Db => structuredClone({ workOrders: WORK_ORDERS, onDuty: ["u2", "u3"], actings: [], notifications: [], audit: SEED_AUDIT, slaSent: [], clock: NOW, seq: 0 });

export const FAILURE_CATEGORIES = ["Mechanical", "Electrical", "Pneumatic", "Hydraulic", "Control/PLC", "Sensor", "Software", "Utility", "Other"];
export const ROOT_CAUSES = ["Wear", "Lubrication", "Misalignment", "Overload", "Contamination", "Operator error", "Electrical fault", "Sensor drift", "Design issue"];
export const REPAIR_ACTIONS = ["Replace", "Adjust", "Clean", "Lubricate", "Weld", "Reprogram", "Reset", "Inspect", "Other"];

export const PARTS = [
  { code: "BRG-6205", name: "ตลับลูกปืน 6205", stock: 12, min: 10, unit: "ชิ้น", cost: 120, loc: "คลัง A-01" },
  { code: "WF-MOT-01", name: "มอเตอร์ป้อนลวดเชื่อม", stock: 0, min: 1, unit: "ชิ้น", cost: 8500, loc: "คลัง B-03" },
  { code: "TC-K-02", name: "Thermocouple type K", stock: 3, min: 4, unit: "ชิ้น", cost: 650, loc: "คลัง A-07" },
  { code: "BLT-V-B52", name: "สายพาน V-Belt B52", stock: 8, min: 4, unit: "เส้น", cost: 210, loc: "คลัง A-02" },
  { code: "SOL-VLV-24", name: "โซลินอยด์วาล์ว 24V", stock: 2, min: 3, unit: "ชิ้น", cost: 1450, loc: "คลัง B-01" },
  { code: "OIL-HYD-46", name: "น้ำมันไฮดรอลิก VG46", stock: 6, min: 2, unit: "ถัง", cost: 3200, loc: "คลัง C-01" },
];
export const VENDORS = [
  { id: "v1", name: "Siam Industrial Supply (สมมติ)", type: "ผู้ขายอะไหล่", contact: "sales@example.com", phone: "02-000-0001" },
  { id: "v2", name: "Nordic CNC Service (สมมติ)", type: "ผู้รับเหมาซ่อม", contact: "service@example.com", phone: "02-000-0002" },
  { id: "v3", name: "RoboWeld Thailand (สมมติ)", type: "ผู้ผลิต/ตัวแทน", contact: "support@example.com", phone: "02-000-0003" },
];
export const POS = [
  { no: "PO-2611-001", vendor: "Siam Industrial Supply (สมมติ)", item: "มอเตอร์ป้อนลวดเชื่อม x2", total: 17000, status: "รออนุมัติ", requester: "ธนา วงศ์ไทย" },
  { no: "PO-2611-002", vendor: "Siam Industrial Supply (สมมติ)", item: "Thermocouple type K x10", total: 6500, status: "อนุมัติแล้ว", requester: "ธนา วงศ์ไทย" },
  { no: "PO-2610-014", vendor: "Nordic CNC Service (สมมติ)", item: "ค่าบริการ calibrate แกน CNC", total: 24000, status: "รับของแล้ว", requester: "ปราณี มั่นคง" },
];
export const METERS = [
  { id: "m1", asset: "a1", name: "ชั่วโมงเดินเครื่อง", value: 18420, unit: "ชม.", trigger: "ทุก 500 ชม. → PM หล่อลื่น", next: 18500 },
  { id: "m2", asset: "a10", name: "ชั่วโมงโหลด", value: 41230, unit: "ชม.", trigger: "ทุก 2,000 ชม. → เปลี่ยนไส้กรอง", next: 42000 },
  { id: "m3", asset: "a7", name: "จำนวนช็อต", value: 912400, unit: "ช็อต", trigger: "ทุก 1,000,000 ช็อต → ตรวจสกรู", next: 1000000 },
];
export const PM_PLANS = [
  { id: "pm1", asset: "a5", name: "PM รายเดือน CNC Lathe", freq: "ทุก 1 เดือน", next: "2026-11-23", checklist: "CL-CNC-M" },
  { id: "pm2", asset: "a10", name: "PM รายไตรมาส Compressor", freq: "ทุก 3 เดือน", next: "2026-12-05", checklist: "CL-AIR-Q" },
  { id: "pm3", asset: "a1", name: "ตรวจ clutch/brake ปั๊ม", freq: "ทุก 500 ชม.", next: "ตามมิเตอร์", checklist: "CL-PRESS-H" },
];
export const CHECKLISTS = [
  { code: "CL-CNC-M", name: "PM รายเดือน CNC", items: ["ตรวจระดับน้ำมันหล่อลื่น", "ทำความสะอาดแกนหมุน", "ตรวจ backlash", "ตรวจระบบน้ำหล่อเย็น"] },
  { code: "CL-AIR-Q", name: "PM รายไตรมาส Compressor", items: ["เปลี่ยนไส้กรองอากาศ", "ตรวจสายพาน", "ตรวจ safety valve", "ถ่ายน้ำ drain"] },
  { code: "CL-PRESS-H", name: "ตรวจ clutch/brake ปั๊ม", items: ["วัดระยะเบรก", "ตรวจแรงดันลม", "ตรวจเสียงผิดปกติ"] },
];
export const FILES = [
  { name: "คู่มือ AP-250 (ตัวอย่าง).pdf", asset: "a1", type: "Manual", size: "4.2 MB" },
  { name: "แผนผังไฟฟ้า RW-6 (ตัวอย่าง).pdf", asset: "a4", type: "Diagram", size: "1.8 MB" },
  { name: "ใบรับรอง Compressor (ตัวอย่าง).pdf", asset: "a10", type: "Certificate", size: "0.6 MB" },
];
export const LOCATIONS = [
  { name: "AREA-1 (โรงงานสมมติ)", children: LINES },
];
export const SYMPTOM_TEMPLATES = ["เครื่องหยุดทำงาน", "เสียงดังผิดปกติ", "ความร้อนสูง", "น้ำมัน/ลมรั่ว", "Error บนหน้าจอ", "ผลิตภัณฑ์ไม่ได้คุณภาพ"];
