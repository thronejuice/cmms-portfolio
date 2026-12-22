import * as demo from "@/mock/data";
import { HTTP } from "./mode";
import type { Asset, User } from "./types";

/**
 * Machines, people and choices that every screen looks up. The demo has them built in; with the API they arrive after sign-in.
 * Importers always see the current value, so read these while rendering and never copy them at the top of a module.
 */
const start = <T,>(list: T[]): T[] => (HTTP ? [] : list);
export let ASSETS: Asset[] = start(demo.ASSETS);
export let LINES: string[] = start(demo.LINES);
export let USERS: User[] = start(demo.USERS);
export let FAILURE_CATEGORIES: string[] = start(demo.FAILURE_CATEGORIES);
export let ROOT_CAUSES: string[] = start(demo.ROOT_CAUSES);
export let REPAIR_ACTIONS: string[] = start(demo.REPAIR_ACTIONS);
export let SLA_BREACH_REASONS: string[] = start(demo.SLA_BREACH_REASONS);
export const PARTS = start(demo.PARTS);
export const SYMPTOM_TEMPLATES = demo.SYMPTOM_TEMPLATES;
export const COMPANY = HTTP ? "Breakdown Maintenance" : demo.COMPANY;

export interface Directory { assets: Asset[]; lines: string[]; users: User[]; failureCategories: string[]; rootCauses: string[]; repairActions: string[]; breachReasons: string[] }
export function setDirectory(d: Partial<Directory>) {
  ASSETS = d.assets ?? ASSETS; LINES = d.lines ?? LINES; USERS = d.users ?? USERS;
  FAILURE_CATEGORIES = d.failureCategories ?? FAILURE_CATEGORIES; ROOT_CAUSES = d.rootCauses ?? ROOT_CAUSES;
  REPAIR_ACTIONS = d.repairActions ?? REPAIR_ACTIONS; SLA_BREACH_REASONS = d.breachReasons ?? SLA_BREACH_REASONS;
}

/** Names that came along with a job. Most people may not list the users, but they may read who did what. */
const names = new Map<string, string>();
export const learnName = (id?: string | null, name?: string | null) => { if (id && name) names.set(id, name); };
export const userName = (id?: string) => (id ? USERS.find((u) => u.id === id)?.name ?? names.get(id) ?? id : "-");
export const assetById = (id: string) => ASSETS.find((a) => a.id === id);
/** Machines that can still be reported. */
export const activeAssets = () => ASSETS.filter((a) => !a.retired);

/** Technicians, optionally only those who work where this machine stands. */
export const technicians = (assetId?: string) => USERS.filter((u) => u.role === "technician" && (!assetId || !u.scopes || covers(u.scopes, assetId)));

export interface Scope { plant_id: string; area_id: string | null; line_id: string | null }
export function covers(scopes: Scope[], assetId: string) {
  const at = assetById(assetId)?.at;
  // An unknown machine is left to the server, which checks everything again.
  return !at || scopes.some((s) => s.plant_id === at.plant_id && (!s.area_id || s.area_id === at.area_id) && (!s.line_id || s.line_id === at.line_id));
}
