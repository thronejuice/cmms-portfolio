import type { Db, WorkOrder } from "./types";
import { NOW, seedDb } from "@/mock/data";
import { ASSETS, assetById } from "./directory";
import { RuleError, execute, isCrew, runSlaAlerts, type Command } from "./engine";
import { computeKpi, type Kpi, type KpiFilter, type KpiSummary } from "./kpi";
import { http, serverNow } from "./http";
import { HTTP } from "./mode";
import { isActive } from "./workflow";

/** `status` is one status, or `open` for every job that is not closed yet. `line` is a line as the directory shows it. */
export interface JobFilter { q?: string; status?: string; type?: string; priority?: string; line?: string; assetId?: string; technician?: string; limit?: number }

/** Swappable API layer. NEXT_PUBLIC_API_MODE=mock (default) uses in-browser data; "http" calls the Go API. */
export interface CmmsApi {
  /** Every job that is still open, and `open` in full whatever its status. */
  getState(open?: string): Promise<Db>;
  /** Runs one business command as `actor`; rejects with RuleError when a rule blocks it. Returns the new id, if any. */
  run(cmd: Command, actor: string): Promise<string | undefined>;
  /** Jobs of any status, newest first. */
  jobs(f: JobFilter): Promise<{ rows: WorkOrder[]; total: number }>;
  /** The last `days` days next to the same number of days before. */
  kpi(f: KpiFilter, now: string): Promise<{ current: Kpi; previous: KpiSummary }>;
}

const KEY = "cmms-portfolio-db-v3";
let memory: Db | null = null;

// Demo clock: starts at the fixed demo "now", advances in real time, and resumes from the last time seen after a reload.
let base = new Date(NOW).getTime(); let anchor = Date.now();
const demoNow = () => new Date(base + (Date.now() - anchor)).toISOString();
const setClock = (ms: number) => { base = ms; anchor = Date.now(); };

function load(): Db {
  let db = memory;
  // Always re-read storage so two tabs do not overwrite each other.
  try { const s = localStorage.getItem(KEY); if (s) db = JSON.parse(s); } catch {}
  db ??= seedDb();
  if (new Date(db.clock).getTime() > new Date(demoNow()).getTime()) setClock(new Date(db.clock).getTime());
  return db;
}
function save(db: Db) {
  db.clock = demoNow();
  try { localStorage.setItem(KEY, JSON.stringify(db)); }
  catch (e) { if (e instanceof DOMException && e.name === "QuotaExceededError") throw new RuleError("พื้นที่เก็บข้อมูลในเบราว์เซอร์เต็ม ลบรูปหรือกดเริ่มข้อมูลใหม่"); }
  memory = db;
}

export function fastForward(min: number) { const db = load(); setClock(new Date(demoNow()).getTime() + min * 60_000); save(db); }
export function resetMock() { try { localStorage.removeItem(KEY); } catch {} memory = null; setClock(new Date(NOW).getTime()); }

const mock: CmmsApi = {
  async getState() { const db = load(); const next = runSlaAlerts(db, demoNow()); if (next !== db) save(next); return next; },
  async run(cmd, actor) { const { db, id } = execute(load(), cmd, actor, demoNow()); save(db); return id; },
  async jobs({ q = "", status, type, priority, line, assetId, technician }) {
    const rows = load().workOrders.filter((w) => {
      const a = assetById(w.assetId);
      return (!type || w.type === type) && (!status || (status === "open" ? isActive(w.status) || w.status === "Restored" : w.status === status)) && (!priority || w.priority === priority) && (!line || a?.line === line)
        && (!assetId || w.assetId === assetId) && (!technician || isCrew(w, technician)) && `${w.no} ${w.title} ${a?.name} ${a?.code}`.toLowerCase().includes(q.trim().toLowerCase());
    });
    return { rows, total: rows.length };
  },
  async kpi(f, now) { const { workOrders } = load(); return { current: computeKpi(workOrders, ASSETS, f, now), previous: computeKpi(workOrders, ASSETS, { ...f, skip: f.days }, now) }; },
};

export const api: CmmsApi = HTTP ? http : mock;
export const nowIso = HTTP ? serverNow : demoNow;
