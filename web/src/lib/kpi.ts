import type { Asset, WoStatus, WorkOrder } from "./types";
import { computeSla, downtimeMin, minsBetween, sumPeriods, type SlaMetric } from "./sla";
import { isVoid } from "./workflow";
import { repeatOf } from "./engine";
import { addDays, addMin, plantDay } from "./time";

const HANDS_ON: WoStatus[] = ["Diagnosing", "Repairing"];
const avg = (ns: number[]) => (ns.length ? ns.reduce((a, b) => a + b, 0) / ns.length : null);

/** Minutes the job spent in the hands-on states; waiting and testing are excluded. */
export function handsOnMin(wo: WorkOrder, now: string) {
  return wo.events.reduce((sum, e, i) => (HANDS_ON.includes(e.status) ? sum + minsBetween(e.at, wo.events[i + 1]?.at ?? now) : sum), 0);
}

export interface KpiFilter { days: number; line?: string; assetId?: string; priority?: string; /** Move the window back by this many days, e.g. to compare with the period before. */ skip?: number }
function selectForKpi(wos: WorkOrder[], assets: Asset[], f: KpiFilter, now: string) {
  // Whole days at the plant, like the API, so that every job is on exactly one day of one period.
  const to = addDays(plantDay(now), -(f.skip ?? 0)); const from = addDays(to, 1 - f.days);
  const inScope = assets.filter((a) => (!f.line || a.line === f.line) && (!f.assetId || a.id === f.assetId));
  const ids = new Set(inScope.map((a) => a.id));
  return { assets: inScope, rows: wos.filter((w) => w.type === "BM" && !isVoid(w.status) && ids.has(w.assetId) && (!f.priority || w.priority === f.priority) && plantDay(w.reportedAt) >= from && plantDay(w.reportedAt) <= to) };
}

export function computeKpi(all: WorkOrder[], assets: Asset[], f: KpiFilter, now: string) {
  const { rows, assets: scope } = selectForKpi(all, assets, f, now);
  const slas = rows.map((w) => computeSla(w, now));
  // A running metric counts only once it is already breached; otherwise its result is not known yet.
  const compliance = (label: SlaMetric) => {
    const ms = slas.map((s) => s.find((m) => m.label === label)!).filter((m) => m.done || m.state === "breached");
    return ms.length ? Math.round((ms.filter((m) => m.state === "met").length / ms.length) * 100) : null;
  };
  const repaired = rows.filter((w) => w.restoredAt);
  const downtime = rows.reduce((n, w) => n + downtimeMin(w, now), 0);
  const count = (key: (w: WorkOrder) => string | undefined) => {
    const m = new Map<string, number>(); for (const w of rows) { const k = key(w); if (k) m.set(k, (m.get(k) ?? 0) + 1); }
    return [...m].map(([name, count]) => ({ name, count })).sort((a, b) => b.count - a.count);
  };
  const repeatAssets = new Set(rows.filter((w) => repeatOf(w, all)).map((w) => w.assetId));
  const assetById = new Map(assets.map((a) => [a.id, a]));
  const lines = [...new Set(scope.map((a) => a.line))];
  return {
    rows, count: rows.length, downtimeMin: downtime,
    mttrMin: avg(repaired.map((w) => handsOnMin(w, now))),
    /** Calendar-time approximation: (machines × period − downtime) / failures. */
    mtbfHours: rows.length ? (scope.length * f.days * 24 - downtime / 60) / rows.length : null,
    response: compliance("Response"), arrival: compliance("Arrival"), restoration: compliance("Restoration"),
    breaches: slas.filter((s) => s.some((m) => m.state === "breached")).length,
    avgResponse: avg(rows.filter((w) => w.acknowledgedAt).map((w) => minsBetween(w.reportedAt, w.acknowledgedAt!))),
    avgRestoration: avg(repaired.map((w) => sumPeriods(w.restoration, now))),
    repeatRate: scope.length ? (repeatAssets.size / scope.length) * 100 : null,
    byCategory: count((w) => w.failureCategory), byCause: count((w) => w.rootCause),
    byLine: lines.map((line) => ({ line: line.split(" ")[0], hours: +(rows.filter((w) => assetById.get(w.assetId)?.line === line).reduce((n, w) => n + downtimeMin(w, now), 0) / 60).toFixed(1) })),
    byAsset: scope.map((a) => ({ name: a.name, hours: +(rows.filter((w) => w.assetId === a.id).reduce((n, w) => n + downtimeMin(w, now), 0) / 60).toFixed(1), count: rows.filter((w) => w.assetId === a.id).length })).filter((a) => a.count).sort((a, b) => b.hours - a.hours),
    daily: Array.from({ length: f.days }, (_, i) => {
      const day = plantDay(addMin(now, -(f.days + (f.skip ?? 0) - 1 - i) * 1440)); const mine = rows.filter((w) => plantDay(w.reportedAt) === day);
      return { date: `${+day.slice(8)}/${+day.slice(5, 7)}`, breakdowns: mine.length, downtime: Math.round(mine.reduce((n, w) => n + downtimeMin(w, now), 0)) };
    }),
  };
}

type Computed = ReturnType<typeof computeKpi>;
/** The numbers without the charts. */
export type KpiSummary = Omit<Computed, "rows" | "byCategory" | "byCause" | "byLine" | "byAsset" | "daily">;
/** The API counts the jobs itself and sends no rows. */
export type Kpi = Omit<Computed, "rows"> & Partial<Pick<Computed, "rows">>;
