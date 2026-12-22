import type { Db, User } from "./types";
import { api, fastForward, nowIso, resetMock } from "./api";
import { USERS } from "./directory";
import { RuleError, type Command } from "./engine";
import { isSignedOut, signIn, signOut, signedOut, takeWarning } from "./http";
import { HTTP } from "./mode";

/** What the whole app shows. It lives outside React, so timers and answers from the server need no effect to reach the screen. */
export interface AppState {
  /** Who the demo shows. With the API, the person comes with the data. */
  picked: User | null;
  data: { db: Db; now: string } | null;
  /** The last refresh failed, so what is on screen may be old. */
  stale: boolean;
  toast: { text: string; bad: boolean } | null;
}
export const START: AppState = { picked: null, data: null, stale: false, toast: null };
const POLL_MS = 15_000; const USER = "cmms-user";

let state = START; const listeners = new Set<() => void>();
export const getApp = () => state;
export const userOf = (s: AppState) => (HTTP ? s.data?.db.me?.user ?? null : s.picked);
function set(change: Partial<AppState>) { state = { ...state, ...change }; for (const tell of listeners) tell(); }

let hide: ReturnType<typeof setTimeout> | undefined;
export function showToast(toast: AppState["toast"]) {
  clearTimeout(hide); set({ toast });
  if (toast) hide = setTimeout(() => set({ toast: null }), toast.bad ? 7000 : 3000);
}
export function showError(e: unknown) {
  if (!(e instanceof Error)) return;
  if (!(e instanceof RuleError)) console.warn(e);
  showToast({ text: e.message, bad: true });
}

let opened: string | undefined; let turn = 0;
export async function refresh() {
  // An answer that was overtaken by a later request would bring back old data.
  const mine = ++turn; const current = () => mine === turn;
  try { const db = await api.getState(opened); if (current()) set({ data: { db, now: nowIso() }, stale: false }); }
  catch (e) {
    if (!current()) return;
    if (isSignedOut(e)) set({ data: { db: signedOut(), now: nowIso() }, stale: false });
    else if (HTTP) { console.warn(e); set({ stale: true }); } else showError(e);
  }
}

/** Keeps the data fresh while someone listens. `job` is the one whose page is open; it is loaded in full. */
export const watchApp = (job?: string) => (listener: () => void) => {
  listeners.add(listener); opened = job;
  if (!HTTP && !state.data) try { const id = localStorage.getItem(USER); const picked = USERS.find((u) => u.id === id); if (picked) set({ picked }); } catch {}
  if (!state.data || (HTTP && job)) refresh();
  const again = () => { if (!HTTP || document.visibilityState === "visible") refresh(); };
  const t = setInterval(again, POLL_MS); if (HTTP) document.addEventListener("visibilitychange", again);
  return () => { listeners.delete(listener); clearInterval(t); if (HTTP) document.removeEventListener("visibilitychange", again); };
};

/** The demo only asks who; the API also needs the password. */
export async function login(id: string, password?: string) {
  if (HTTP) { await signIn(id, password ?? ""); await refresh(); }
  else { set({ picked: USERS.find((x) => x.id === id)! }); try { localStorage.setItem(USER, id); } catch {} }
  showToast(null);
}
export async function logout() {
  if (!HTTP) { set({ picked: null }); try { localStorage.removeItem(USER); } catch {} return; }
  try { await signOut(); } catch (e) { if (!isSignedOut(e)) return showError(e); }
  turn++; set({ data: { db: signedOut(), now: nowIso() } });
}

/** Runs a command as the current user. Shows the rule message and returns false when it is refused. */
export async function act(cmd: Command, okMsg?: string): Promise<{ id?: string } | false> {
  try {
    const id = await api.run(cmd, userOf(state)!.id); await refresh();
    const warning = takeWarning(); showToast(warning ? { text: warning, bad: true } : okMsg ? { text: okMsg, bad: false } : null); return { id };
  } catch (e) {
    showError(e);
    // Somebody else may have changed the job, or the session may have ended: show how things are now.
    if (HTTP) await refresh();
    return false;
  }
}
export async function skip(min: number) { try { fastForward(min); } catch (e) { showError(e); } await refresh(); }
export async function reset() { resetMock(); await refresh(); }
