import { beforeEach, describe, expect, it, vi } from "vitest";

// The mode is fixed when a module loads, so set it before loading any.
vi.stubEnv("NEXT_PUBLIC_API_MODE", "http");
const { api } = await import("./api"); const { errorText, isSignedOut } = await import("./http"); const { availableMoves, canAssign } = await import("./engine");
const directory = await import("./directory"); const { safeNext } = await import("./next"); const { canOpenWith } = await import("./workflow");

const LN1 = { plant_id: "p", area_id: "a", line_id: "l1" }; const LN2 = { ...LN1, line_id: "l2" };
const asset = (id: string, at: typeof LN1) => ({ id, asset_code: id, qr_value: `qr-${id}`, name: id, criticality: "A", manufacturer: "", model: "", installed_on: null, is_active: true, line_code: at.line_id, line_name: "", area_code: "A1", plant_code: "P", ...at });
const row = (id: string, asset_id: string, more = {}) => ({
  id, no: `BM-${id}`, type: "BM", asset_id, symptom: "หยุด", priority: "P2", status: "Submitted", reporter_id: "op", reporter_name: "ผู้แจ้ง", reported_at: "2026-07-01T00:00:00Z", detected_at: "2026-07-01T00:00:00Z",
  sla: [{ metric: "response", target_minutes: 10, elapsed_minutes: 4, state: "ok", done: false }], crew: [], worker_ids: [], downtimes: [], cancel_request: null, help_request: null, pause_request: null, root_cause_id: "t1", ...more });
const me = { id: "u1", employee_code: "U1", name: "หัวหน้า", roles: ["supervisor"], permissions: ["wo.read", "org.read", "report.read"], scopes: [LN1], must_change_password: false, on_duty: false, csrf_token: "token", actings: [{ principal_id: "u9", principal_name: "ผู้จัดการ", roles: ["manager"], scopes: [LN2], ends_at: "2026-07-02T00:00:00Z" }] };

let sent: { method: string; path: string; body?: string; headers: Record<string, string> }[]; let answer: Record<string, unknown>;
beforeEach(() => {
  sent = [];
  answer = {
    "/me": me, "/assets": { items: [asset("m1", LN1), asset("m2", LN2)], total: 2 }, "/lines": { items: [] }, "/taxonomy": { items: [{ id: "t1", kind: "root_cause", name: "ไม่ทราบสาเหตุ", is_active: true, is_unknown: true }] },
    "/work-orders": { items: [row("1", "m1"), row("2", "m2")], total: 2 }, "/notifications": { items: [], total: 0, unread: 3 }, "/technicians": { items: [] },
  };
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const path = url.replace("/api/v1", "").split("?")[0]; sent.push({ method: init.method!, path, body: init.body as string, headers: init.headers as Record<string, string> });
    const out = answer[path]; if (out instanceof Response) return out.clone(); return out === undefined ? new Response(null, { status: 204 }) : Response.json(out);
  });
});

describe("the HTTP adapter", () => {
  it("offers a role only on the lines it was given for", async () => {
    const db = await api.getState(); const [mine, others] = db.workOrders; const now = "2026-07-01T00:04:00Z";
    expect(directory.ASSETS.map((a) => a.qr)).toEqual(["qr-m1", "qr-m2"]); expect(db.me?.unread).toBe(3); expect(directory.userName("op")).toBe("ผู้แจ้ง");
    expect(mine.rootCause).toBe("ไม่ทราบสาเหตุ"); expect(mine.sla?.[0]).toMatchObject({ label: "Response", target: 10, elapsed: 4 });
    expect(availableMoves(db, mine, "u1", now).map((m) => m.to)).toContain("UnderTriage");
    // On the other line this person only stands in for the manager.
    expect(availableMoves(db, others, "u1", now).map((m) => m.to)).not.toContain("UnderTriage"); expect(canAssign(db, others, "u1", now)).toBe(false);
  });
  it("sends the CSRF token and only the fields that belong to the step", async () => {
    await api.getState(); await api.run({ type: "transition", id: "1", to: "Rejected", reason: "ไม่ใช่งานซ่อม", duplicateOf: "", machineStopped: true, breachReason: "", unknownCauseReason: "" } as never, "u1");
    const last = sent.at(-1)!; expect(last.headers["X-CSRF-Token"]).toBe("token"); expect(JSON.parse(last.body!)).toEqual({ to: "Rejected", reason: "ไม่ใช่งานซ่อม", machine_stopped: false });
  });
  it("tells a lost connection, a refusal and a lost session apart", async () => {
    answer["/me"] = Response.json({ code: "unauthenticated", message: "กรุณาเข้าสู่ระบบ" }, { status: 401 });
    expect(isSignedOut(await api.getState().catch((e) => e))).toBe(true);
    answer["/me"] = new Response("<html>", { status: 502 }); await expect(api.getState()).rejects.toThrow("ระบบไม่ตอบสนอง");
    vi.stubGlobal("fetch", async () => { throw new TypeError("failed"); }); await expect(api.getState()).rejects.toThrow("เชื่อมต่อระบบไม่ได้");
    expect(errorText({ message: "ข้อมูลไม่ถูกต้อง", details: ["symptom: ต้องระบุ"] })).toBe("ข้อมูลไม่ถูกต้อง: ต้องระบุ");
  });
});

it("goes back only to a page of this site after signing in", () => {
  const go = (next?: string) => safeNext(next, "https://cmms.test");
  expect(go("/work-orders/1?x=1")).toBe("/work-orders/1?x=1");
  for (const bad of [undefined, "//evil.test/x", "https://evil.test", "/\\evil.test", "javascript:alert(1)", "/login", "http://["]) expect(go(bad)).toBe("/");
});
it("opens only the pages that work with the API, by permission", () => {
  expect(canOpenWith("/users", ["wo.read"], ["technician"])).toBe(false); expect(canOpenWith("/users", ["user.admin"], ["admin"])).toBe(true);
  expect(canOpenWith("/settings/choices", ["sla.read"], ["manager"])).toBe(false); expect(canOpenWith("/settings/choices", ["master.write"], ["admin"])).toBe(true);
  expect(canOpenWith("/work-orders/1", ["wo.read"], ["technician"])).toBe(true); expect(canOpenWith("/pm", ["wo.read", "user.admin"], ["admin"])).toBe(false);
});
it("shows only what a change touched in the audit log", async () => {
  const { changes } = await import("@/components/AuditLog");
  expect(changes({ status: "Testing", no: "1", lead: null }, { status: "Restored", no: "1", lead: "x" })).toEqual(["status: Testing\nlead: —", "status: Restored\nlead: x"]);
  expect(changes(null, { code: "A", note: null })).toEqual(["—", "code: A"]);
});
it("explains what is wrong with an SLA row", async () => {
  const { targetProblem } = await import("@/components/SlaAdmin"); const ok = { priority: "P1", response_minutes: 5, arrival_minutes: 10, restoration_minutes: 60, warning_percent: 50, escalation_percent: 80, breach_role: "manager" } as const;
  expect(targetProblem(ok)).toBeUndefined();
  for (const bad of [{ response_minutes: NaN }, { arrival_minutes: 2.5 }, { response_minutes: 11 }, { restoration_minutes: 43_201 }, { warning_percent: 80 }, { escalation_percent: 100 }]) expect(targetProblem({ ...ok, ...bad })).toBeTruthy();
});
