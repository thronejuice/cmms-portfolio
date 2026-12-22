import type { Db } from "./types";
import { NOW, seedDb } from "@/mock/data";
import { RuleError, execute, runSlaAlerts, type Command } from "./engine";

/** Swappable API layer. NEXT_PUBLIC_API_MODE=mock (default) uses in-browser data; "http" will call the Go Fiber API. */
export interface CmmsApi {
  getState(): Promise<Db>;
  /** Runs one business command as `actor`; rejects with RuleError when a rule blocks it. Returns the new id, if any. */
  run(cmd: Command, actor: string): Promise<string | undefined>;
}

const KEY = "cmms-portfolio-db-v3";
let memory: Db | null = null;

// Demo clock: starts at the fixed demo "now", advances in real time, and resumes from the last time seen after a reload.
let base = new Date(NOW).getTime(); let anchor = Date.now();
export const demoNow = () => new Date(base + (Date.now() - anchor)).toISOString();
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
};

// Placeholder for the real backend: each command maps to one REST endpoint (docs/BACKEND_PLAN.md §7).
const http: CmmsApi = {
  async getState() { throw new Error("HTTP mode not implemented yet (Release 1 backend)"); },
  async run() { throw new Error("not implemented"); },
};

export const api: CmmsApi = process.env.NEXT_PUBLIC_API_MODE === "http" ? http : mock;
