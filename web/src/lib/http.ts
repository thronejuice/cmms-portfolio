import type { components } from "./api-schema";
import type { CmmsApi, JobFilter } from "./api";
import type { Db, Me, Role, User, WorkOrder } from "./types";
import type { KpiFilter } from "./kpi";
import type { SlaMetric } from "./sla";
import { RuleError, UNKNOWN_CAUSE, type Command } from "./engine";
import { ASSETS, learnName, setDirectory } from "./directory";
import { addMin, plantDay } from "./time";

type Api = components["schemas"];
type Page<T> = { items: T[]; total: number };

/** The server refused the request. The message is written for people. */
export class ApiError extends RuleError { constructor(message: string, readonly status: number, readonly code: string) { super(message); } }
export const isSignedOut = (e: unknown) => e instanceof ApiError && e.code === "unauthenticated";
/** Keeps the server's words, without the field names that only programs need. */
export function errorText(e: Pick<Api["Error"], "message" | "details">) {
  const details = (e.details ?? []).map((d) => d.replace(/^[a-z_]+(, [a-z_]+)*: /, ""));
  return details.length ? `${e.message}: ${details.join(" · ")}` : e.message;
}

let csrf = "";
let ahead = 0; // how far the server clock is ahead of this device
export const serverNow = () => new Date(Date.now() + ahead).toISOString();

export async function call<T = void>(method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown, headers: Record<string, string> = {}): Promise<T> {
  const form = body instanceof FormData;
  if (body !== undefined && !form) headers["Content-Type"] = "application/json";
  if (method !== "GET") headers["X-CSRF-Token"] = csrf;
  let res: Response;
  try { res = await fetch(`/api/v1${path}`, { method, headers, body: form ? body : body === undefined ? undefined : JSON.stringify(body), cache: "no-store" }); }
  catch { throw new ApiError("เชื่อมต่อระบบไม่ได้ ตรวจอินเทอร์เน็ตแล้วลองใหม่", 0, "offline"); }
  const date = Date.parse(res.headers.get("Date") ?? ""); if (date) ahead = date - Date.now();
  if (res.status === 204) return undefined as T;
  const out = await res.json().catch(() => null);
  if (!res.ok) throw out?.code ? new ApiError(errorText(out), res.status, out.code) : new ApiError("ระบบไม่ตอบสนอง กรุณาลองใหม่", res.status, "unavailable");
  return out as T;
}
export const get = <T>(path: string) => call<T>("GET", path);
const query = (q: Record<string, string | number | undefined>) => new URLSearchParams(Object.entries(q).filter((e): e is [string, string] => e[1] !== undefined && e[1] !== "").map(([k, v]) => [k, String(v)])).toString();

/** Reads pages of 100 until there are `limit` items or no more. */
export async function all<T>(path: string, limit = Infinity): Promise<Page<T>> {
  const page = (n: number) => get<Page<T>>(`${path}${path.includes("?") ? "&" : "?"}page_size=100&page=${n}`);
  const first = await page(1); const pages = Math.ceil(Math.min(first.total, limit) / 100);
  const rest = await Promise.all(Array.from({ length: Math.max(0, pages - 1) }, (_, i) => page(i + 2)));
  return { items: [first, ...rest].flatMap((p) => p.items), total: first.total };
}

// ---- signing in

const RANK: Role[] = ["supervisor", "manager", "prod_supervisor", "technician", "admin", "operator", "viewer"];
const mainRole = (roles: Role[]) => RANK.find((r) => roles.includes(r)) ?? "viewer";
function toMe(m: Api["Me"], unread = 0): Me {
  csrf = m.csrf_token;
  return {
    user: { id: m.id, name: m.name, employeeCode: m.employee_code, role: mainRole(m.roles) }, permissions: m.permissions, mustChangePassword: m.must_change_password, unread,
    grants: [...m.roles.map((role) => ({ role, scopes: m.scopes as Me["grants"][0]["scopes"] })),
      ...m.actings.flatMap((a) => a.roles.map((role) => ({ role, scopes: a.scopes as Me["grants"][0]["scopes"], onBehalfOf: a.principal_id })))],
  };
}
export const signIn = async (employee_code: string, password: string) => { loadedAt = 0; toMe(await call<Api["Me"]>("POST", "/auth/login", { employee_code, password })); };
export const signOut = async () => { loadedAt = 0; await call("POST", "/auth/logout"); };
export const changePassword = (current_password: string, new_password: string) => call("POST", "/auth/change-password", { current_password, new_password });

// ---- machines, lines and choices

const REFRESH_MS = 5 * 60_000;
let loadedAt = 0; let loadedFor = "";
let terms: Api["Term"][] = []; let lineIds = new Map<string, string>();
async function loadDirectory(me: string) {
  if (loadedFor === me && Date.now() - loadedAt < REFRESH_MS) return;
  const [assets, lines, choices] = await Promise.all([all<Api["Asset"]>("/assets?include_inactive=true"), get<{ items: Api["Place"][] }>("/lines"), get<{ items: Api["Term"][] }>("/taxonomy?include_inactive=true")]);
  const manyPlants = new Set([...assets.items, ...lines.items].map((x) => x.plant_id)).size > 1;
  const label = (plant: string, code: string, name: string) => `${manyPlants ? `${plant}/` : ""}${code} ${name}`;
  terms = choices.items; lineIds = new Map(lines.items.map((l) => [label(l.plant_code, l.code, l.name), l.id]));
  const pick = (kind: Api["TermKind"]) => terms.filter((t) => t.kind === kind && t.is_active && !t.is_unknown).map((t) => t.name);
  setDirectory({
    assets: assets.items.map((a) => ({ id: a.id, code: a.asset_code, name: a.name, line: label(a.plant_code, a.line_code, a.line_name), area: a.area_code, criticality: a.criticality, manufacturer: a.manufacturer, model: a.model,
      installed: a.installed_on ?? "—", at: { plant_id: a.plant_id, area_id: a.area_id, line_id: a.line_id }, qr: a.qr_value, retired: !a.is_active })),
    lines: [...lineIds.keys()], failureCategories: pick("failure_category"), rootCauses: pick("root_cause"), repairActions: pick("repair_action"), breachReasons: pick("sla_breach_reason"),
  });
  loadedAt = Date.now(); loadedFor = me;
}
/** After a change to machines or places, the next refresh reads them again instead of waiting. */
export const reloadDirectory = () => { loadedAt = 0; };
const termName = (id: string | null) => { const t = terms.find((x) => x.id === id); return t?.is_unknown ? UNKNOWN_CAUSE : t?.name; };
/** Null clears the field. */
function termId(kind: Api["TermKind"], name?: string) {
  if (!name) return null;
  const t = terms.find((x) => x.kind === kind && (kind === "root_cause" && name === UNKNOWN_CAUSE ? x.is_unknown : x.name === name));
  if (!t) throw new RuleError(`ไม่พบตัวเลือก "${name}" โหลดหน้าใหม่แล้วลองอีกครั้ง`);
  return t.id;
}

// ---- jobs

const METRIC: Record<Api["SlaMeter"]["metric"], SlaMetric> = { response: "Response", arrival: "Arrival", restoration: "Restoration" };
const opt = <T>(v: T | null | undefined) => v ?? undefined;
type Asked = Api["WorkOrderRequest"] | null;
const asked = (r: Asked) => { if (!r) return undefined; learnName(r.requested_by, r.requested_by_name); return { by: r.requested_by, at: r.created_at, reason: r.reason }; };

export function toWorkOrder(w: Api["WorkOrderRow"] | Api["WorkOrderDetail"]): WorkOrder {
  const d = "events" in w ? w : undefined;
  learnName(w.reporter_id, w.reporter_name); for (const c of w.crew) learnName(c.user_id, c.name);
  for (const l of d?.work_logs ?? []) learnName(l.user_id, l.user_name); for (const c of d?.comments ?? []) learnName(c.user_id, c.user_name);
  const help = asked(w.help_request as Asked); const duplicates = d?.duplicates.map((x) => x.id);
  const linked: [string | null | undefined, string | null | undefined][] = [[w.duplicate_of_id, w.duplicate_of_no], [w.previous_id, w.previous_no], [w.repeat_of_id, w.repeat_of_no], ...(d?.duplicates ?? []).map((x): [string, string] => [x.id, x.no])];
  return {
    id: w.id, no: w.no, type: w.type, assetId: w.asset_id, title: w.symptom, symptom: w.symptom, priority: w.priority, status: w.status, reporter: w.reporter_id,
    lead: opt(w.lead_id), members: w.crew.filter((c) => c.role === "member").map((c) => c.user_id),
    reportedAt: w.reported_at, detectedAt: w.detected_at, acknowledgedAt: opt(w.acknowledged_at), arrivedAt: opt(w.arrived_at), restoredAt: opt(w.restored_at), closedAt: opt(w.closed_at), triagedAt: opt(w.triaged_at),
    downtimes: w.downtimes.map((p) => ({ start: p.started_at, end: opt(p.ended_at) })), restoration: [],
    machineCondition: w.machine_condition, safetyRisk: w.safety_risk, impactNote: opt(w.impact_note), affectedQty: opt(w.affected_qty),
    failureCategory: termName(w.failure_category_id), rootCause: termName(w.root_cause_id), repairAction: termName(w.repair_action_id), diagnosis: opt(w.diagnosis),
    unknownCauseReason: opt(w.unknown_cause_reason), exceptionApprovedBy: opt(w.exception_approved_by), breachReason: termName(w.breach_reason_id),
    duplicateOf: opt(w.duplicate_of_id), previousId: opt(w.previous_id), repeatOfId: opt(w.repeat_of_id), duplicates,
    nos: Object.fromEntries(linked.filter((x): x is [string, string] => !!x[0] && !!x[1])),
    cancelRequest: asked(w.cancel_request as Asked), pauseRequest: asked(w.pause_request as Asked),
    help: help && { ...help, kind: w.help_request!.kind === "handover" ? "handover" : "help" },
    partsEta: opt(w.parts_eta), productionReadyAt: opt(w.production_ready_at),
    sla: w.sla.map((m) => ({ label: METRIC[m.metric], target: m.target_minutes, elapsed: m.elapsed_minutes, state: m.state, done: m.done })),
    breachTo: d?.sla_target.breach_role, workers: "worker_ids" in w ? w.worker_ids : undefined, partial: !d || undefined,
    pauses: d?.sla_pauses.map((p) => ({ start: p.started_at, end: opt(p.ended_at), reason: p.reason, approvedBy: p.approved_by_name })),
    // The timeline names people instead of giving their id, and userName() shows an unknown id as it is.
    events: (d?.events ?? []).map((e) => ({ at: e.at, status: e.status, actor: e.actor_name, onBehalfOf: opt(e.on_behalf_of_name), note: opt(e.note) })),
    comments: (d?.comments ?? []).map((c) => ({ id: c.id, by: c.user_id, at: c.created_at, text: c.text })),
    parts: d?.parts ?? [], workLogs: (d?.work_logs ?? []).map((l) => ({ id: l.id, user: l.user_id, activity: l.activity, start: l.started_at, end: l.ended_at })),
    attachments: (d?.attachments ?? []).map((a) => ({ id: a.id, name: a.name, kind: a.kind, dataUrl: `/api/v1/attachments/${a.id}`, by: a.uploaded_by_name, at: a.created_at })),
  };
}

const EMPTY: Db = { workOrders: [], onDuty: [], actings: [], notifications: [], audit: [], slaSent: [], clock: "", seq: 0 };
export const signedOut = (): Db => ({ ...EMPTY });

async function getState(open?: string): Promise<Db> {
  const raw = await get<Api["Me"]>("/me"); const me = toMe(raw);
  if (me.mustChangePassword) return { ...EMPTY, me };
  const may = (p: string) => me.permissions.includes(p);
  // Finish this first: the jobs are read with its choices.
  await loadDirectory(me.user.id);
  const [jobs, inbox, actings, crew, job] = await Promise.all([
    all<Api["WorkOrderRow"]>("/work-orders?status=open,Restored"), get<Page<Api["Notification"]> & { unread: number }>("/notifications?page_size=100"),
    may("acting.manage") ? get<Page<Api["Acting"]>>("/actings?page_size=100") : undefined,
    may("report.read") || raw.actings.length ? get<{ items: Api["Technician"][] }>("/technicians") : undefined,
    open ? get<Api["WorkOrderDetail"]>(`/work-orders/${open}`).catch((e) => { if (e instanceof ApiError && (e.status === 404 || e.status === 400)) return undefined; throw e; }) : undefined,
  ]);
  const technicians = (crew?.items ?? []).filter((t) => t.user_id !== me.user.id);
  setDirectory({ users: [me.user, ...technicians.map((t): User => ({ id: t.user_id, name: t.name, employeeCode: t.employee_code, role: "technician", scopes: t.scopes as User["scopes"] }))] });
  for (const a of actings?.items ?? []) { learnName(a.principal_id, a.principal_name); learnName(a.deputy_id, a.deputy_name); }
  const rows = jobs.items.map(toWorkOrder); const full = job && toWorkOrder(job);
  // A job that changes hands between two pages can arrive twice.
  const byId = new Map([...rows, ...(full ? [full] : [])].map((w) => [w.id, w]));
  return {
    ...EMPTY, me: { ...me, unread: inbox.unread }, opened: open, workOrders: [...byId.values()],
    onDuty: [...technicians.filter((t) => t.on_duty).map((t) => t.user_id), ...(raw.on_duty ? [me.user.id] : [])],
    actings: (actings?.items ?? []).map((a) => ({ id: a.id, principal: a.principal_id, deputy: a.deputy_id, from: a.starts_at, to: a.ends_at, createdBy: a.created_by_name, cancelledAt: opt(a.cancelled_at) })),
    notifications: inbox.items.map((n) => ({ id: n.id, at: n.created_at, to: me.user.id, title: n.title, body: n.body, woId: n.wo_id, level: n.level, readAt: opt(n.read_at) })),
  };
}

function photoForm(p: { name: string; dataUrl: string }, kind: string) {
  const [head, data] = p.dataUrl.split(","); const type = /data:([^;]+)/.exec(head)?.[1] ?? "image/jpeg";
  const form = new FormData(); form.set("kind", kind);
  form.set("file", new Blob([Uint8Array.from(atob(data), (c) => c.charCodeAt(0))], { type }), p.name); return form;
}

async function run(cmd: Command): Promise<string | undefined> {
  if (cmd.type === "report") {
    const job = await call<Api["WorkOrderDetail"]>("POST", "/breakdowns", {
      asset_id: cmd.assetId, symptom: cmd.symptom, machine_condition: cmd.machineCondition, safety_risk: cmd.safetyRisk, happened_at: cmd.happenedAt, impact_note: cmd.impactNote || null, affected_qty: cmd.affectedQty ?? null, previous_id: cmd.previousId ?? null,
    } satisfies Api["BreakdownInput"], { "Idempotency-Key": cmd.key ?? crypto.randomUUID() });
    // On a retry the first photos may be there already. A photo that fails never hides that the job was opened.
    let missing = 0;
    for (const p of (cmd.photos ?? []).slice(job.attachments.length)) await call("POST", `/work-orders/${job.id}/attachments`, photoForm(p, "before")).catch(() => { missing++; });
    if (missing) lostPhotos = `แจ้งซ่อม ${job.no} แล้ว แต่ส่งรูปไม่สำเร็จ ${missing} รูป เปิดใบงานเพื่อแนบอีกครั้ง`;
    return job.id;
  }
  const job = "id" in cmd ? `/work-orders/${cmd.id}` : ""; const post = (step: string, body?: unknown) => call("POST", `${job}/${step}`, body);
  const triage = (c: { priority: Api["Priority"]; impactNote?: string; affectedQty?: number }) => ({ priority: c.priority, impact_note: c.impactNote || null, affected_qty: c.affectedQty ?? null });
  switch (cmd.type) {
    case "transition": return void await post("transitions", {
      to: cmd.to, reason: cmd.reason || undefined, duplicate_of_id: cmd.to === "Duplicate" ? cmd.duplicateOf || null : undefined, parts_eta: cmd.partsEta, machine_stopped: cmd.to === "Reopened" && !!cmd.machineStopped,
      breach_reason_id: cmd.to === "Closed" ? termId("sla_breach_reason", cmd.breachReason) : undefined, unknown_cause_reason: cmd.to === "Closed" ? cmd.unknownCauseReason || undefined : undefined,
    } satisfies Api["StatusChange"]);
    case "assign": return void await post("assignments", { lead_id: cmd.lead, member_ids: cmd.members });
    case "dispatch": return void await post("dispatch", { ...triage(cmd), lead_id: cmd.lead, member_ids: cmd.members });
    case "triage": return void await post("triage", triage(cmd));
    case "classify": return void await call("PUT", `${job}/classification`, { failure_category_id: termId("failure_category", cmd.failureCategory), root_cause_id: termId("root_cause", cmd.rootCause), repair_action_id: termId("repair_action", cmd.repairAction), diagnosis: cmd.diagnosis || null });
    case "workLog": return void await post("work-logs", { user_id: cmd.user, activity: cmd.activity, started_at: cmd.start, ended_at: cmd.end });
    case "part": return void await call("PUT", `${job}/parts`, { code: cmd.code, name: cmd.name, unit: cmd.unit, qty: cmd.qty });
    case "photo": return void await post("attachments", photoForm(cmd, cmd.kind));
    case "machineStopped": return void await post("machine-stopped");
    case "editStop": return void await post("correct-stop", { stopped_at: cmd.stoppedAt, reason: cmd.reason });
    case "approveUnknownCause": return void await post("approve-unknown-cause", { reason: cmd.reason });
    case "comment": return void await post("comments", { text: cmd.text });
    case "requestHelp": return void await post("request-help", { kind: cmd.kind, reason: cmd.reason });
    case "closeHelp": return void await post("close-help");
    case "partsEta": return void await call("PUT", `${job}/parts-eta`, { parts_eta: cmd.eta });
    case "productionReady": return void await post("production-ready");
    case "requestCancel": return void await post("request-cancel", { reason: cmd.reason });
    case "declineCancel": return void await post("decline-cancel", { reason: cmd.reason });
    case "requestPause": return void await post("request-pause", { reason: cmd.reason });
    case "approvePause": return void await post("approve-pause");
    case "declinePause": return void await post("decline-pause", { reason: cmd.reason });
    case "correctAsset": return void await post("correct-asset", { asset_id: cmd.assetId, reason: cmd.reason });
    case "duty": return void await call("PUT", "/me/duty", { on_duty: cmd.on });
    case "delegate": return void await call("POST", "/actings", { principal_id: cmd.principal, deputy_id: cmd.deputy, starts_at: cmd.from, ends_at: cmd.to });
    case "cancelDelegation": return void await call("POST", `/actings/${cmd.id}/cancel`);
    case "read": return void await call("POST", "/notifications/read", cmd.id ? { id: cmd.id } : {});
  }
}
let lostPhotos = "";
/** A report that was opened without some of its photos. Reading it clears it. */
export const takeWarning = () => { const w = lostPhotos; lostPhotos = ""; return w; };

// ---- lists and reports

async function jobs(f: JobFilter) {
  const q = query({ q: f.q?.trim(), status: f.status === "open" ? "open,Restored" : f.status, priority: f.priority, line_id: f.line && lineIds.get(f.line), asset_id: f.assetId, technician_id: f.technician });
  const { items, total } = await all<Api["WorkOrderRow"]>(`/work-orders?${q}`, f.limit); return { rows: items.map(toWorkOrder), total };
}
const reportQuery = (f: KpiFilter, now: string) => query({ from: plantDay(addMin(now, -(f.days - 1) * 1440)), to: plantDay(now), line_id: f.line && lineIds.get(f.line), asset_id: f.assetId, priority: f.priority });
export const reportFile = (format: "csv" | "xlsx" | "pdf", f: KpiFilter, now: string) => `/api/v1/reports/export?format=${format}&${reportQuery(f, now)}`;

async function kpi(f: KpiFilter, now: string) {
  const r = await get<Api["KpiReport"]>(`/reports/kpis?${reportQuery(f, now)}`); const hours = (m: number) => +(m / 60).toFixed(1);
  const sum = (k: Api["Kpi"]) => ({
    count: k.breakdowns, downtimeMin: k.downtime_minutes, mttrMin: k.mttr_minutes, mtbfHours: k.mtbf_hours, response: k.response_percent, arrival: k.arrival_percent, restoration: k.restoration_percent, breaches: k.breached_jobs,
    avgResponse: k.avg_response_minutes, avgRestoration: k.avg_restoration_minutes, repeatRate: k.repeat_machine_percent,
  });
  return {
    previous: sum(r.previous),
    current: { ...sum(r.current), byCategory: r.by_category, byCause: r.by_cause, byLine: r.by_line.map((l) => ({ line: l.code, hours: hours(l.downtime_minutes) })),
      byAsset: r.by_asset.map((a) => ({ name: a.name, hours: hours(a.downtime_minutes), count: a.breakdowns })),
      daily: r.daily.map((d) => ({ date: `${+d.date.slice(8)}/${+d.date.slice(5, 7)}`, breakdowns: d.breakdowns, downtime: Math.round(d.downtime_minutes) })) },
  };
}

export const assetByQr = (value: string) => ASSETS.find((a) => a.qr === value);
export const http: CmmsApi = { getState, run, jobs, kpi };
