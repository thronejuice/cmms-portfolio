import type { Period, Priority, SlaConfig, WorkOrder } from "./types";
import { isVoid } from "./workflow";

// Proposed SLA (trial values). All times in minutes, 24h continuous calendar.
export const SLA_DEFAULTS: SlaConfig[] = [
  { priority: "P1", label: "Critical", response: 5, arrival: 10, restoration: 60, warn: 50, escalate: 80 },
  { priority: "P2", label: "High", response: 10, arrival: 20, restoration: 120, warn: 50, escalate: 80 },
  { priority: "P3", label: "Normal", response: 30, arrival: 60, restoration: 240, warn: 50, escalate: 80 },
  { priority: "P4", label: "Low", response: 120, arrival: 240, restoration: 480, warn: 50, escalate: 80 },
];

export const ESCALATION_BREACH_TO: Record<Priority, string> = {
  P1: "Maintenance Manager", P2: "Maintenance Manager", P3: "Maintenance Supervisor", P4: "Maintenance Supervisor",
};

export const slaFor = (p: Priority) => SLA_DEFAULTS.find((s) => s.priority === p)!;
export const minsBetween = (a: string, b: string) => (new Date(b).getTime() - new Date(a).getTime()) / 60000;
export const sumPeriods = (ps: Period[], now: string) => ps.reduce((n, p) => n + minsBetween(p.start, p.end ?? now), 0);
export const downtimeMin = (wo: WorkOrder, now: string) => sumPeriods(wo.downtimes, now);

export type SlaState = "ok" | "warning" | "escalated" | "breached" | "met";
export type SlaMetric = "Response" | "Arrival" | "Restoration";
export interface SlaMeter { label: SlaMetric; target: number; elapsed: number; state: SlaState; done: boolean }

function meter(label: SlaMetric, target: number, elapsed: number, done: boolean, cfg: SlaConfig): SlaMeter {
  const pct = (elapsed / target) * 100;
  let state: SlaState = "ok";
  if (done) state = elapsed <= target ? "met" : "breached";
  else if (pct >= 100) state = "breached";
  else if (pct >= cfg.escalate) state = "escalated";
  else if (pct >= cfg.warn) state = "warning";
  return { label, target, elapsed: Math.round(elapsed), state, done };
}

/**
 * Response/Arrival run from reportedAt. Restoration sums `restoration` periods: from machine stop
 * (or from the report when the machine still runs) until production confirms, plus any reopened period.
 * Targets follow the current priority; the clock never restarts when priority changes.
 */
export function computeSla(wo: WorkOrder, now: string): SlaMeter[] {
  if (wo.sla) return wo.sla;
  if (wo.type !== "BM" || isVoid(wo.status)) return [];
  const cfg = slaFor(wo.priority);
  return [
    meter("Response", cfg.response, minsBetween(wo.reportedAt, wo.acknowledgedAt ?? now), !!wo.acknowledgedAt, cfg),
    meter("Arrival", cfg.arrival, minsBetween(wo.reportedAt, wo.arrivedAt ?? now), !!wo.arrivedAt, cfg),
    meter("Restoration", cfg.restoration, sumPeriods(wo.restoration, now), wo.restoration.every((p) => p.end), cfg),
  ];
}
export const isBreached = (wo: WorkOrder, now: string) => computeSla(wo, now).some((m) => m.state === "breached");

/** The running metric closest to (or furthest past) its target. */
export function worstMeter(wo: WorkOrder, now: string): SlaMeter | undefined {
  return computeSla(wo, now).filter((m) => !m.done).sort((a, b) => b.elapsed / b.target - a.elapsed / a.target)[0];
}
/** Most at risk first; jobs without an SLA go last. */
export function sortByRisk(wos: WorkOrder[], now: string): WorkOrder[] {
  const risk = new Map(wos.map((w) => { const m = worstMeter(w, now); return [w.id, m ? m.elapsed / m.target : -1]; }));
  return [...wos].sort((a, b) => risk.get(b.id)! - risk.get(a.id)! || a.priority.localeCompare(b.priority));
}

export const fmtMin = (raw: number) => {
  const m = Math.round(raw);
  return m >= 60 ? `${Math.floor(m / 60)} ชม. ${m % 60} นาที` : `${m} นาที`;
};
