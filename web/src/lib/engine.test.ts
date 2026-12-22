import { beforeEach, describe, expect, it } from "vitest";
import { ASSETS, NOW, WORK_ORDERS, seedDb } from "@/mock/data";
import { UNKNOWN_CAUSE, authorities, availableMoves, execute, repeatOf, runSlaAlerts, type Command } from "./engine";
import { todosFor } from "./todos";
import { computeSla, downtimeMin, sortByRisk } from "./sla";
import { computeKpi, handsOnMin } from "./kpi";
import { csvCell } from "./csv";
import { addMin } from "./time";
import type { Db } from "./types";

const [OP, TECH, TECH2, SUP, MGR, PROD, ADMIN, VIEW] = ["u1", "u2", "u3", "u4", "u5", "u6", "u7", "u8"];
let db: Db; let now: string;
const run = (actor: string, cmd: Command) => { const r = execute(db, cmd, actor, now); db = r.db; return r.id; };
const wait = (m: number) => { now = addMin(now, m); };
const wo = (id: string) => db.workOrders.find((w) => w.id === id)!;
const meter = (id: string, label: string) => computeSla(wo(id), now).find((m) => m.label === label)!;
const report = (x: Partial<Extract<Command, { type: "report" }>> = {}) => run(OP, { type: "report", assetId: "a5", symptom: "เครื่องหยุด", machineCondition: "stopped", safetyRisk: false, happenedAt: now, ...x })!;
const go = (actor: string, id: string, to: Extract<Command, { type: "transition" }>["to"], x = {}) => run(actor, { type: "transition", id, to, ...x });
const toTesting = (id: string) => { go(TECH, id, "Acknowledged"); for (const s of ["OnSite", "Diagnosing", "Repairing", "Testing"] as const) go(TECH, id, s); };
const classify = (id: string, rootCause = "Wear") => run(TECH, { type: "classify", id, failureCategory: "Mechanical", rootCause, repairAction: "Replace" });

beforeEach(() => { db = seedDb(); now = NOW; });

describe("reporting", () => {
  it("numbers per month and keeps a back-dated stop time", () => {
    const id = report({ happenedAt: addMin(now, -20) });
    expect(id).toBe("BM-202611-0015");
    expect(downtimeMin(wo(id), now)).toBe(20); expect(meter(id, "Restoration").elapsed).toBe(20); expect(meter(id, "Response").elapsed).toBe(0);
    now = "2026-12-01T00:30:00+07:00"; expect(report()).toBe("BM-202612-0001");
  });
  it("rejects a future stop time and viewers", () => {
    expect(() => report({ happenedAt: addMin(now, 1) })).toThrow("อนาคต");
    expect(() => run(VIEW, { type: "report", assetId: "a5", symptom: "x", machineCondition: "stopped", safetyRisk: false, happenedAt: now })).toThrow();
  });
  it("counts no downtime while the machine still runs, until it stops", () => {
    const id = report({ machineCondition: "abnormal", happenedAt: addMin(now, -60) }); wait(30);
    expect(downtimeMin(wo(id), now)).toBe(0); expect(meter(id, "Restoration").elapsed).toBe(30);
    go(SUP, id, "UnderTriage"); run(SUP, { type: "assign", id, lead: TECH, members: [] }); run(TECH, { type: "machineStopped", id }); wait(10);
    expect(downtimeMin(wo(id), now)).toBe(10); expect(meter(id, "Restoration").elapsed).toBe(40);
  });
});

describe("taking a job", () => {
  it("lets an on-duty technician take an urgent job; the first one wins", () => {
    const id = report(); go(TECH2, id, "Acknowledged");
    expect(wo(id)).toMatchObject({ lead: TECH2, status: "Acknowledged" }); expect(wo(id).triagedAt).toBeUndefined();
    expect(() => go(TECH, id, "Acknowledged")).toThrow();
    run(SUP, { type: "triage", id, priority: "P2" }); expect(wo(id).triagedAt).toBeDefined();
  });
  it("blocks self-accept when off duty or when the machine still runs", () => {
    const urgent = report(), running = report({ assetId: "a6", machineCondition: "degraded" });
    run(TECH, { type: "duty", on: false });
    expect(() => go(TECH, urgent, "Acknowledged")).toThrow(); expect(() => go(TECH2, running, "Acknowledged")).toThrow();
  });
  it("lets only the assigned crew work on it", () => {
    const id = report(); go(TECH, id, "Acknowledged"); expect(() => go(TECH2, id, "OnSite")).toThrow("สิทธิ์");
    run(SUP, { type: "assign", id, lead: TECH, members: [TECH2] }); go(TECH2, id, "OnSite");
  });
});

describe("SLA", () => {
  it("uses the new priority's target from the original start time", () => {
    const id = report(); wait(12); expect(meter(id, "Response")).toMatchObject({ target: 30, state: "ok" });
    run(SUP, { type: "triage", id, priority: "P1" }); expect(meter(id, "Response")).toMatchObject({ target: 5, elapsed: 12, state: "breached" });
  });
  it("alerts at 50/80/100% exactly once, to the right people", () => {
    const id = report(); run(SUP, { type: "triage", id, priority: "P1" }); go(TECH, id, "Acknowledged"); go(TECH, id, "OnSite");
    const alerts = () => { const seen = db.notifications.length; db = runSlaAlerts(db, now); return db.notifications.slice(0, db.notifications.length - seen).filter((n) => n.woId === id).map((n) => n.to); };
    alerts(); wait(30); expect(alerts()).toEqual([TECH]); expect(alerts()).toEqual([]);
    wait(18); expect(alerts()).toEqual([SUP]); wait(12); expect(alerts()).toEqual([MGR]); wait(60); expect(alerts()).toEqual([]);
  });
  it("alerts everyone on duty while nobody has taken the job", () => {
    const id = report(); wait(15); db = runSlaAlerts(db, now);
    expect(db.notifications.filter((n) => n.woId === id && n.title.includes("Response")).map((n) => n.to).sort()).toEqual([TECH, TECH2]);
  });
});

describe("testing, reopening and closing", () => {
  it("sends a failed test back to the same technician", () => {
    const id = report(); toTesting(id); expect(() => go(PROD, id, "Repairing")).toThrow("ต้องระบุ");
    go(PROD, id, "Repairing", { reason: "ยังมีเสียง" }); expect(wo(id)).toMatchObject({ status: "Repairing", lead: TECH });
  });
  it("resumes the clock on reopen without counting healthy running time", () => {
    const id = report(); toTesting(id); wait(10); go(PROD, id, "Restored"); wait(100); expect(meter(id, "Restoration")).toMatchObject({ elapsed: 10, done: true });
    go(PROD, id, "Reopened", { reason: "หยุดอีก", machineStopped: true }); wait(5);
    expect(meter(id, "Restoration")).toMatchObject({ elapsed: 15, done: false }); expect(downtimeMin(wo(id), now)).toBe(15);
  });
  it("will not close without a full classification or a breach reason", () => {
    const id = report(); toTesting(id); wait(300); go(PROD, id, "Restored");
    expect(() => go(SUP, id, "Closed", { breachReason: "รออะไหล่" })).toThrow("สาเหตุราก");
    classify(id); expect(() => go(SUP, id, "Closed")).toThrow("เกิน SLA");
    go(SUP, id, "Closed", { breachReason: "รออะไหล่" }); expect(wo(id)).toMatchObject({ status: "Closed", breachReason: "รออะไหล่" });
  });
  it("unknown cause: supervisor reason on P3, manager approval on P1", () => {
    const p3 = report(); toTesting(p3); classify(p3, UNKNOWN_CAUSE); go(PROD, p3, "Restored");
    expect(() => go(SUP, p3, "Closed")).toThrow("เหตุผล"); go(SUP, p3, "Closed", { unknownCauseReason: "หายเอง" });
    const p1 = report({ assetId: "a6", safetyRisk: true }); toTesting(p1); classify(p1, UNKNOWN_CAUSE); go(PROD, p1, "Restored");
    expect(() => go(SUP, p1, "Closed", { unknownCauseReason: "x" })).toThrow("ผู้จัดการ");
    expect(() => run(SUP, { type: "approveUnknownCause", id: p1, reason: "x" })).toThrow();
    run(MGR, { type: "approveUnknownCause", id: p1, reason: "ส่งตรวจต่อ" }); go(SUP, p1, "Closed");
  });
  it("links duplicates and needs a reason to cancel", () => {
    const a = report(), b = report(); expect(() => go(SUP, b, "Duplicate")).toThrow(); go(SUP, b, "Duplicate", { duplicateOf: a });
    expect(wo(b)).toMatchObject({ status: "Duplicate", duplicateOf: a }); expect(() => go(SUP, a, "Cancelled")).toThrow("ต้องระบุ");
  });
});

describe("acting supervisors", () => {
  const delegate = (principal: string, deputy: string) => run(principal, { type: "delegate", principal, deputy, from: now, to: addMin(now, 480) });
  it("grants the role for the window and records whom they act for", () => {
    delegate(PROD, OP); const id = report(); toTesting(id); go(OP, id, "Restored"); expect(wo(id).events.at(-1)).toMatchObject({ actor: OP, onBehalfOf: PROD });
    wait(480); expect(authorities(db, OP, now)).toHaveLength(1);
  });
  it("never lets someone confirm or close their own repair", () => {
    delegate(PROD, TECH); delegate(SUP, TECH); const id = report(); toTesting(id); expect(availableMoves(db, wo(id), TECH, now).map((t) => t.to)).not.toContain("Restored");
    go(PROD, id, "Restored"); classify(id); expect(() => go(TECH, id, "Closed")).toThrow("สิทธิ์");
  });
  it("does not let a deputy pass the authority on", () => {
    delegate(SUP, TECH); expect(() => run(TECH, { type: "delegate", principal: SUP, deputy: TECH2, from: now, to: addMin(now, 60) })).toThrow();
    run(ADMIN, { type: "delegate", principal: PROD, deputy: OP, from: now, to: addMin(now, 60) });
  });
});

describe("requests and hand-offs", () => {
  const heard = (user: string, id: string) => db.notifications.filter((n) => n.to === user && n.woId === id).map((n) => n.title);
  it("tells the reporter when the job is taken, reached and restored", () => {
    const id = report(); toTesting(id); go(PROD, id, "Restored");
    expect(heard(OP, id)).toEqual(["เครื่องกลับมาผลิตได้แล้ว", "ช่างถึงหน้างานแล้ว", "วิภา ศรีสุข รับงานของคุณแล้ว"]);
  });
  it("triages and assigns in one step, or not at all", () => {
    const id = report(); const cmd = { type: "dispatch", id, priority: "P2", lead: TECH2, members: [TECH] } satisfies Command;
    expect(() => run(SUP, { ...cmd, lead: "" })).toThrow("ช่างหลัก"); expect(wo(id)).toMatchObject({ status: "Submitted", priority: "P3" });
    expect(() => run(PROD, cmd)).toThrow(); run(SUP, cmd); expect(wo(id)).toMatchObject({ status: "Assigned", priority: "P2", lead: TECH2, members: [TECH] }); expect(wo(id).triagedAt).toBeDefined();
    expect(() => run(SUP, cmd)).toThrow("มีช่างรับแล้ว");
  });
  it("hands a job over: the supervisor reassigns and both technicians hear about it", () => {
    const id = report(); go(TECH, id, "Acknowledged"); expect(() => run(TECH2, { type: "requestHelp", id, kind: "help", reason: "x" })).toThrow();
    run(TECH, { type: "requestHelp", id, kind: "handover", reason: "งานไฟฟ้า" }); expect(todosFor(db, SUP, now).find((t) => t.wo.id === id)?.text).toBe("ช่างขอส่งต่องาน");
    run(SUP, { type: "assign", id, lead: TECH2, members: [] }); expect(wo(id).help).toBeUndefined(); expect(heard(TECH, id)[0]).toContain("ส่งต่อให้"); expect(heard(TECH2, id)[0]).toBe("คุณได้รับมอบหมายงาน");
  });
  it("lets production release the machine without starting the repair clock", () => {
    const id = report(); go(TECH, id, "Acknowledged"); for (const s of ["OnSite", "Diagnosing", "Repairing"] as const) go(TECH, id, s);
    go(TECH, id, "WaitingProduction", { reason: "รอปลดแม่พิมพ์" }); expect(todosFor(db, TECH, now).some((t) => t.wo.id === id)).toBe(false);
    expect(() => run(TECH, { type: "productionReady", id })).toThrow(); run(PROD, { type: "productionReady", id }); wait(10);
    expect(handsOnMin(wo(id), now)).toBe(0); expect(todosFor(db, TECH, now).find((t) => t.wo.id === id)?.text).toContain("พร้อมแล้ว");
    go(TECH, id, "Repairing"); expect(wo(id).productionReadyAt).toBeUndefined();
  });
  it("keeps the expected parts date only while waiting, and reminds when it is due", () => {
    const id = report(); go(TECH, id, "Acknowledged"); go(TECH, id, "OnSite"); go(TECH, id, "Diagnosing");
    expect(() => go(TECH, id, "WaitingParts", { reason: "ลูกปืน", partsEta: now })).toThrow("อนาคต"); go(TECH, id, "WaitingParts", { reason: "ลูกปืน", partsEta: addMin(now, 60) });
    expect(todosFor(db, TECH, now).some((t) => t.wo.id === id)).toBe(false); wait(60); expect(todosFor(db, TECH, now).some((t) => t.wo.id === id)).toBe(true);
    run(TECH, { type: "partsEta", id, eta: addMin(now, 30) }); go(TECH, id, "Repairing"); expect(wo(id).partsEta).toBeUndefined();
  });
  it("lets only the reporter ask to cancel, only before the repair starts", () => {
    const id = report(); expect(() => run(PROD, { type: "requestCancel", id, reason: "x" })).toThrow("ผู้แจ้ง"); run(OP, { type: "requestCancel", id, reason: "แจ้งผิด" });
    run(SUP, { type: "declineCancel", id, reason: "เครื่องเสียจริง" }); expect(heard(OP, id)[0]).toContain("ไม่ยกเลิก"); run(OP, { type: "requestCancel", id, reason: "แจ้งผิด" });
    go(TECH, id, "Acknowledged"); go(TECH, id, "OnSite"); go(TECH, id, "Diagnosing"); expect(wo(id).cancelRequest).toBeDefined(); go(TECH, id, "Repairing");
    expect(wo(id).cancelRequest).toBeUndefined(); expect(() => run(OP, { type: "requestCancel", id, reason: "x" })).toThrow("เริ่มซ่อมแล้ว");
  });
  it("corrects the machine with a reason and an audit entry", () => {
    const id = report(); expect(() => run(OP, { type: "correctAsset", id, assetId: "a6", reason: "x" })).toThrow(); expect(() => run(SUP, { type: "correctAsset", id, assetId: "a6", reason: "" })).toThrow("เหตุผล");
    run(SUP, { type: "correctAsset", id, assetId: "a6", reason: "เลือกผิด" }); expect(wo(id).assetId).toBe("a6"); expect(db.audit[0]).toMatchObject({ entity: id, reason: "เลือกผิด" });
  });
  it("sends a message to the people on the job, not to its author or a viewer's thread", () => {
    const id = report(); go(TECH, id, "Acknowledged"); run(OP, { type: "comment", id, text: "มีควันด้วย" });
    expect(heard(TECH, id)[0]).toContain("มีควันด้วย"); expect(heard(OP, id).some((t) => t.includes("ควัน"))).toBe(false); expect(() => run(VIEW, { type: "comment", id, text: "x" })).toThrow();
  });
});

describe("to-do list", () => {
  const texts = (u: string) => todosFor(db, u, now).map((t) => [t.wo.no, t.text]);
  it("shows each role its next step in the sample data", () => {
    expect(texts(PROD)).toEqual([["BM-202611-0011", "ยืนยันว่าเครื่องกลับมาผลิตได้"]]); expect(texts(SUP)).toEqual([["BM-202611-0014", "คัดกรองและมอบหมายช่าง"], ["BM-202611-0010", "ตรวจและปิดงาน"]]);
    expect(texts(TECH)).toEqual([["BM-202611-0013", "ซ่อมให้เสร็จ แล้วส่งทดสอบ"], ["PM-202611-0031", "กดรับทราบงาน"]]); for (const u of [OP, ADMIN, VIEW]) expect(texts(u)).toEqual([]);
  });
  it("never offers people a step on their own repair", () => {
    run(PROD, { type: "delegate", principal: PROD, deputy: TECH2, from: now, to: addMin(now, 60) }); expect(texts(TECH2).some(([no]) => no === "BM-202611-0011")).toBe(false);
  });
  it("ranks the watch list by how close each job is to its SLA", () => { expect(sortByRisk(db.workOrders.filter((w) => ["BM-202611-0014", "BM-202611-0013", "BM-202611-0012", "BM-202611-0011"].includes(w.no)), now).map((w) => w.no.slice(-2))).toEqual(["12", "11", "13", "14"]); });
});

describe("KPIs", () => {
  it("computes from work orders and excludes voided ones", () => {
    const f = { days: 30 }; const k = computeKpi(db.workOrders, ASSETS, f, now); expect(k.count).toBe(WORK_ORDERS.filter((w) => w.type === "BM" && w.reportedAt >= addMin(now, -30 * 1440)).length);
    expect(k.count + computeKpi(db.workOrders, ASSETS, { days: 30, skip: 30 }, now).count).toBe(WORK_ORDERS.filter((w) => w.type === "BM").length);
    expect(k.daily.reduce((n, d) => n + d.breakdowns, 0)).toBe(k.count); const id = report(); go(SUP, id, "Cancelled", { reason: "x" });
    expect(computeKpi(db.workOrders, ASSETS, f, now).count).toBe(k.count);
  });
  it("leaves waiting out of hands-on time", () => { expect(handsOnMin(wo("BM-202611-0009"), now)).toBe(45 + 10 + 55); });
  it("finds repeats: same machine and category within 7 days of closing", () => {
    expect(repeatOf(wo("BM-202611-0009"), db.workOrders)?.assetId).toBe("a2"); expect(repeatOf(wo("BM-202611-0010"), db.workOrders)?.assetId).toBe("a9"); expect(repeatOf(wo("BM-202611-0013"), db.workOrders)).toBeUndefined();
  });
  it("escapes CSV and neutralises formulas", () => { expect(csvCell('a,"b"')).toBe('"a,""b"""'); expect(csvCell("=1+1")).toBe("'=1+1"); expect(csvCell(-5)).toBe("-5"); });
});

it("seed data is consistent: events in order, breached closed jobs have a reason", () => {
  for (const w of WORK_ORDERS) {
    const ts = w.events.map((e) => new Date(e.at).getTime()); expect(ts, w.no).toEqual([...ts].sort((a, b) => a - b)); expect(w.events.at(-1)?.status, w.no).toBe(w.status);
    if (w.status === "Closed" && w.type === "BM") expect(!!w.breachReason, w.no).toBe(computeSla(w, NOW).some((m) => m.state === "breached"));
  }
});
