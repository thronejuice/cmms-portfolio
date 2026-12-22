import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { ASSETS, NOW, USERS, seedDb } from "@/mock/data";
import { UNKNOWN_CAUSE, RuleError, availableMoves, execute, runSlaAlerts, type Command } from "./engine";
import { computeKpi } from "./kpi";
import { csvCell } from "./csv";
import { safeNext } from "./next";
import { computeSla, downtimeMin, fmtMin, slaFor } from "./sla";
import { addDays, addMin, dayStart, fromInput, plantDay, toInput } from "./time";
import { TRANSITIONS, UNOWNED, isActive, isCancellable, isVoid } from "./workflow";
import type { Db, Period, Priority, WoStatus, WorkOrder } from "./types";

/** Rules that hold after every possible action. docs/INVARIANTS.md explains them and lists what they have caught. */
const ms = (iso: string) => new Date(iso).getTime();
const STATUSES = Object.keys({ ...TRANSITIONS, Rejected: 0, Cancelled: 0, Duplicate: 0, Closed: 0 }) as WoStatus[];
const PRIORITIES: Priority[] = ["P1", "P2", "P3", "P4"];

function broken(db: Db, now: string): string[] {
  const out: string[] = []; const byId = new Map(db.workOrders.map((w) => [w.id, w]));
  const rule = (w: WorkOrder, ok: boolean, what: string) => { if (!ok) out.push(`${w.no} (${w.status}): ${what}`); };
  if (byId.size !== db.workOrders.length) out.push("two jobs share a number");
  if (new Set(db.slaSent).size !== db.slaSent.length) out.push("an SLA alert was sent twice");
  for (const w of db.workOrders) {
    if (w.type !== "BM") continue;
    const open = (ps: Period[]) => ps.filter((p) => !p.end).length; const end = (p: Period) => ms(p.end ?? now);
    const active = isActive(w.status); const owned = active && !UNOWNED.includes(w.status);
    // The history
    rule(w, w.events.at(-1)?.status === w.status, "the last event has another status");
    w.events.forEach((e, i) => {
      const from = w.events[i - 1]; if (!from) return;
      rule(w, ms(from.at) <= ms(e.at), "events are out of order");
      const legal = from.status === e.status || (e.status === "Assigned" ? UNOWNED.includes(from.status) : TRANSITIONS[from.status]?.some((t) => t.to === e.status));
      rule(w, !!legal, `${from.status} → ${e.status} is not in the workflow`);
    });
    // The clocks
    rule(w, open(w.restoration) === (active ? 1 : 0), `${open(w.restoration)} restoration clocks are running`);
    rule(w, open(w.downtimes) <= (active ? 1 : 0), `${open(w.downtimes)} downtime clocks are running`);
    for (const ps of [w.downtimes, w.restoration]) ps.forEach((p, i) => {
      rule(w, ms(p.start) <= end(p), "a period ends before it starts"); rule(w, !i || end(ps[i - 1]) <= ms(p.start), "periods overlap");
    });
    rule(w, w.downtimes.every((d) => w.restoration.some((r) => ms(r.start) <= ms(d.start) && end(d) <= end(r))), "downtime outside the time the machine was not right");
    rule(w, computeSla(w, now).every((m) => m.elapsed >= 0), "an SLA clock is negative");
    // Who has it
    rule(w, !owned || !!w.lead, "nobody leads it"); rule(w, !w.members.includes(w.lead ?? ""), "the lead is also a member");
    rule(w, !w.help || owned, "a call for help on a job nobody works on"); rule(w, !w.cancelRequest || isCancellable(w.status), "a request to cancel that cannot be granted");
    rule(w, !w.partsEta || w.status === "WaitingParts", "a parts date while not waiting"); rule(w, !w.productionReadyAt || w.status === "WaitingProduction", "production released a machine it does not hold");
    // How it ends
    rule(w, (w.status === "Duplicate") === !!w.duplicateOf, "duplicate without its job, or the reverse");
    let main: WorkOrder | undefined = w; for (let i = 0; main?.duplicateOf && i <= byId.size; i++) main = byId.get(main.duplicateOf);
    rule(w, !!main && !main.duplicateOf, "duplicates that point at each other");
    rule(w, (w.status === "Closed") === !!w.closedAt, "closing time does not match"); rule(w, (w.status === "Restored" || w.status === "Closed") === !!w.restoredAt, "restored time does not match");
    if (w.status === "Closed") {
      rule(w, !!(w.failureCategory && w.rootCause && w.repairAction), "closed without its findings");
      rule(w, w.breachReason !== undefined || computeSla(w, now).every((m) => m.state !== "breached"), "closed late without a reason");
      rule(w, w.rootCause !== UNKNOWN_CAUSE || !!w.unknownCauseReason, "closed with an unknown cause and no reason");
    }
    const hands = new Set(w.events.filter((e, i) => ["OnSite", "Diagnosing", "Repairing", "Testing"].includes(e.status) && w.events[i - 1]?.status !== e.status && w.events[i - 1]?.status !== "Testing").map((e) => e.actor));
    w.events.forEach((e, i) => { if ((e.status === "Restored" || e.status === "Closed") && w.events[i - 1]?.status !== e.status) rule(w, !hands.has(e.actor), `${e.actor} approved their own repair`); });
  }
  return out;
}

type Step = { pick: number; job: number; who: number; other: number; n: number; flag: boolean; wait: number };
const step: fc.Arbitrary<Step> = fc.record({ pick: fc.nat(31), job: fc.nat(3), who: fc.nat(USERS.length - 1), other: fc.nat(USERS.length - 1), n: fc.nat(11), flag: fc.boolean(), wait: fc.constantFrom(0, 0, 1, 7, 45, 300) });

/** Turns numbers into a command. Half of them take a step that somebody is allowed to take, so that runs get far. */
function command(db: Db, s: Step, now: string): [string, Command] | undefined {
  const actor = USERS[s.who].id, other = USERS[s.other].id; const jobs = db.workOrders.filter((w) => w.no > "BM-202611-0014"); const w = jobs[s.job % (jobs.length || 1)];
  if (!w || s.pick === 0) return [actor, { type: "report", assetId: ASSETS[s.n % ASSETS.length].id, symptom: "x", machineCondition: s.flag ? "stopped" : "abnormal", safetyRisk: s.n > 8, happenedAt: addMin(now, -s.n * 5) }];
  const id = w.id, reason = "x", ago = addMin(now, -s.n * 20);
  if (s.pick > 15) {
    const moves = USERS.flatMap((u) => availableMoves(db, w, u.id, now).map((t): [string, WoStatus] => [u.id, t.to])); const m = moves[(s.n * 8 + s.who) % (moves.length || 1)];
    return m && [m[0], { type: "transition", id, to: m[1], reason, breachReason: reason, unknownCauseReason: reason, machineStopped: s.flag, duplicateOf: jobs.find((x) => x.id !== id)?.id, partsEta: s.flag ? addMin(now, 30) : undefined }];
  }
  const sup = s.flag ? "u4" : actor;
  const all: Command[] = [
    { type: "assign", id, lead: other, members: ["u2", "u3"].slice(0, s.n % 3) }, { type: "dispatch", id, priority: PRIORITIES[s.n % 4], lead: other, members: [] }, { type: "triage", id, priority: PRIORITIES[s.n % 4] },
    { type: "classify", id, failureCategory: "Mechanical", rootCause: s.n % 2 ? "Wear" : UNKNOWN_CAUSE, repairAction: "Replace" }, { type: "workLog", id, user: other, activity: "x", start: addMin(ago, -10), end: ago }, { type: "machineStopped", id },
    { type: "editStop", id, stoppedAt: ago, reason }, { type: "approveUnknownCause", id, reason }, { type: s.n % 2 ? "closeHelp" : "requestHelp", id, kind: "help", reason } as Command, { type: "partsEta", id, eta: addMin(now, s.n) }, { type: "productionReady", id },
    { type: s.n % 2 ? "declineCancel" : "requestCancel", id, reason } as Command, { type: "correctAsset", id, assetId: ASSETS[s.n % ASSETS.length].id, reason }, { type: "delegate", principal: actor, deputy: other, from: now, to: addMin(now, 600) }, { type: "duty", on: s.flag },
  ];
  const cmd = all[s.pick - 1]; return [["requestHelp", "requestCancel", "delegate", "duty", "workLog"].includes(cmd.type) ? actor : cmd.type === "approveUnknownCause" ? "u5" : sup, cmd];
}

describe("whatever people do", () => {
  it("keeps every job consistent, and a refused action changes nothing", () => {
    fc.assert(fc.property(fc.array(step, { minLength: 5, maxLength: 60 }), (steps) => {
      let db = seedDb(), now = NOW; const log: string[] = [];
      for (const s of steps) {
        now = addMin(now, s.wait); const c = command(db, s, now); if (!c) continue;
        const before = JSON.stringify(db);
        try { const next = execute(db, c[1], c[0], now).db; if (JSON.stringify(db) !== before) throw new Error("the input was changed"); db = next; log.push(`${now} ${c[0]} ${JSON.stringify(c[1])}`); }
        catch (e) { if (!(e instanceof RuleError)) throw e; if (JSON.stringify(db) !== before) throw new Error("a refused action left a trace"); }
        db = runSlaAlerts(db, now); if (runSlaAlerts(db, now) !== db) throw new Error("the same alerts are due again");
        const wrong = broken(db, now); if (wrong.length) throw new Error(`${wrong[0]}\n${log.join("\n")}`);
      }
    }), { numRuns: Number(process.env.RUNS ?? 100) });
  }, 120_000);
});

describe("rare sequences", () => {
  // Random actions seldom get this far, so these begin with a job under repair.
  const begin = (condition: "stopped" | "abnormal") => {
    let db = seedDb(), now = NOW; const run = (who: string, cmd: Command) => { const r = execute(db, cmd, who, now); db = r.db; return r.id!; };
    const id = run("u1", { type: "report", assetId: "a5", symptom: "x", machineCondition: condition, safetyRisk: true, happenedAt: now });
    const go = (who: string, to: WoStatus, x = {}) => run(who, { type: "transition", id, to, reason: "x", ...x });
    return { id, run, go, wait: (m: number) => { now = addMin(now, m); }, job: () => db.workOrders.find((w) => w.id === id)!, check: () => expect(broken(db, now)).toEqual([]), now: () => now, state: () => db };
  };
  const REPAIR: WoStatus[] = ["Acknowledged", "OnSite", "Diagnosing", "Repairing", "Testing"];
  it("nobody approves a repair they had a hand in, also after it was given to somebody else", () => {
    fc.assert(fc.property(fc.integer({ min: 1, max: 4 }), fc.boolean(), (handover, logged) => {
      const j = begin("stopped");
      REPAIR.forEach((to, i) => { if (i === handover + 1) j.run("u4", { type: "assign", id: j.id, lead: "u3", members: [] }); j.go(i <= handover ? "u2" : "u3", to); });
      if (handover === 4) j.run("u4", { type: "assign", id: j.id, lead: "u3", members: [] });
      if (logged) j.run("u3", { type: "workLog", id: j.id, user: "u3", activity: "x", start: addMin(NOW, -20), end: addMin(NOW, -10) });
      for (const boss of ["u6", "u4"]) j.run(boss, { type: "delegate", principal: boss, deputy: "u2", from: NOW, to: addMin(NOW, 60) });
      expect(() => j.go("u2", "Restored")).toThrow(RuleError); j.go("u6", "Restored"); expect(availableMoves(j.state(), j.job(), "u2", NOW).map((t) => t.to)).not.toContain("Closed"); j.check();
    }));
  });
  it("a corrected stop stays inside the time the machine was not right", () => {
    fc.assert(fc.property(fc.constantFrom("stopped" as const, "abnormal" as const), fc.nat(200), fc.nat(400), (condition, healthy, back) => {
      const j = begin(condition); REPAIR.forEach((to) => j.go("u2", to)); j.wait(30); j.go("u6", "Restored"); j.wait(healthy); j.go("u6", "Reopened", { machineStopped: true }); j.wait(20);
      try { j.run("u4", { type: "editStop", id: j.id, stoppedAt: addMin(j.now(), -back), reason: "x" }); } catch (e) { if (!(e instanceof RuleError)) throw e; }
      j.check();
    }));
  });
});

describe("the workflow", () => {
  const next = (s: WoStatus): WoStatus[] => [...(TRANSITIONS[s] ?? []).map((t) => t.to), ...(UNOWNED.includes(s) && s !== "Submitted" ? ["Assigned" as const] : [])];
  const reach = (from: WoStatus) => { const seen = new Set([from]); for (const s of seen) next(s).forEach((t) => seen.add(t)); return seen; };
  it("reaches every status, always leaves a way to finish, and never leaves an ended job", () => {
    expect([...reach("Submitted")].sort()).toEqual([...STATUSES].sort());
    for (const s of STATUSES) if (isVoid(s) || s === "Closed") expect(next(s), s).toEqual([]); else expect(reach(s).has("Closed"), s).toBe(true);
  });
  it("cannot close a job without passing the test and the confirmation of production", () => {
    for (const gate of ["Testing", "Restored"] as const) { const seen = new Set<WoStatus>(["Submitted"]); for (const s of seen) next(s).filter((t) => t !== gate).forEach((t) => seen.add(t)); expect(seen.has("Closed")).toBe(false); }
  });
});

const minute = fc.integer({ min: 0, max: 3000 });
const when = fc.date({ min: new Date("2020-01-01"), max: new Date("2035-01-01"), noInvalidDate: true }).map((d) => d.toISOString());

describe("clocks and reports", () => {
  it("SLA: elapsed is the time not yet restored, and the state only gets worse while a clock runs", () => {
    const rank = { ok: 0, warning: 1, escalated: 2, breached: 3, met: 0 };
    fc.assert(fc.property(fc.constantFrom(...PRIORITIES), minute, minute, fc.nat(600), (priority, back, a, b) => {
      const w = { ...seedDb().workOrders[0], priority, status: "Repairing" as const, reportedAt: NOW, restoration: [{ start: addMin(NOW, -back) }], acknowledgedAt: undefined, arrivedAt: undefined };
      const [x, y] = [computeSla(w, addMin(NOW, a)), computeSla(w, addMin(NOW, a + b))];
      x.forEach((m, i) => expect(rank[m.state]).toBeLessThanOrEqual(rank[y[i].state]));
      expect(x[2]).toMatchObject({ elapsed: a + back, target: slaFor(priority).restoration }); expect(x[2].state === "breached").toBe(a + back >= slaFor(priority).restoration);
    }));
  });
  it("KPIs: each job is counted once, on one day, in one period", () => {
    fc.assert(fc.property(fc.array(fc.integer({ min: 0, max: 59 * 1440 }), { maxLength: 12 }), when, fc.constantFrom(7, 14, 30), (ages, now, days) => {
      const wos = ages.map((m, i): WorkOrder => ({ ...seedDb().workOrders[0], id: `k${i}`, assetId: ASSETS[i % ASSETS.length].id, reportedAt: addMin(now, -m), restoration: [{ start: addMin(now, -m) }], downtimes: [{ start: addMin(now, -m), end: addMin(now, -m / 2) }] }));
      const cur = computeKpi(wos, ASSETS, { days }, now), prev = computeKpi(wos, ASSETS, { days, skip: days }, now);
      expect(cur.rows.filter((w) => prev.rows.includes(w))).toEqual([]);
      for (const k of [cur, prev]) { expect(k.daily.reduce((n, d) => n + d.breakdowns, 0)).toBe(k.count); expect(k.downtimeMin).toBeCloseTo(k.rows.reduce((n, w) => n + downtimeMin(w, now), 0)); }
    }));
  });
  it("plant time: what is typed comes back, and days follow each other", () => {
    fc.assert(fc.property(when, fc.integer({ min: -400, max: 400 }), (iso, n) => {
      expect(toInput(fromInput(toInput(iso)))).toBe(toInput(iso)); expect(ms(dayStart(plantDay(iso)))).toBeLessThanOrEqual(ms(iso)); expect(ms(iso)).toBeLessThan(ms(dayStart(addDays(plantDay(iso), 1))));
      expect(addDays(addDays(plantDay(iso), n), -n)).toBe(plantDay(iso));
    }));
    fc.assert(fc.property(fc.double({ min: 0, max: 1e6, noNaN: true }), (m) => { const [, h, r] = /^(?:(\d+) ชม\. )?(\d+) นาที$/.exec(fmtMin(m))!; expect(Number(h ?? 0) * 60 + Number(r)).toBe(Math.round(m)); expect(Number(r)).toBeLessThan(60); }));
  });
});

describe("text from people", () => {
  it("CSV: a cell comes back as typed and never starts a formula", () => {
    fc.assert(fc.property(fc.string({ unit: fc.constantFrom("=", "+", "-", "@", "\t", "\r", "\n", '"', ",", "'", "ก", "a", " ") }), (s) => {
      const c = csvCell(s); const quoted = c.startsWith('"') && /[",\n\r]/.test(s); const text = quoted ? c.slice(1, -1).replaceAll('""', '"') : c;
      expect(text === s || text === `'${s}`).toBe(true); expect(/^[=+\-@\t\r]/.test(text)).toBe(false); if (!quoted) expect(/[",\n\r]/.test(c)).toBe(false);
    }));
  });
  it("signing in never leads to another site", () => {
    const here = "https://cmms.example"; const piece = fc.constantFrom("/", "\\", ".", "..", "//", "evil.com", "https:", "@", "?", "#", "%2f", "\t", "\n", " ", "login", "cmms.example", ":");
    fc.assert(fc.property(fc.oneof(fc.string(), fc.webUrl(), fc.array(piece, { maxLength: 8 }).map((p) => p.join(""))), (next) => {
      const to = safeNext(next, here); expect(to.startsWith("/")).toBe(true); expect(new URL(to, here).origin).toBe(here);
    }), { numRuns: 3000 });
  });
});
