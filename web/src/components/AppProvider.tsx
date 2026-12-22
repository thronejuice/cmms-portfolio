"use client";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { Db, Role, User, WorkOrder } from "@/lib/types";
import { USERS } from "@/lib/directory";
import { api, fastForward, nowIso, resetMock } from "@/lib/api";
import { RuleError, authorities, type Command } from "@/lib/engine";
import { isSignedOut, signIn, signOut, signedOut, takeWarning } from "@/lib/http";
import { HTTP } from "@/lib/mode";
import { canOpen, canOpenWith } from "@/lib/workflow";

interface Ctx {
  user: User | null;
  /** The demo only asks who; the API also needs the password. */
  login: (id: string, password?: string) => Promise<void>; logout: () => Promise<void>;
  /** Own role plus any role currently held as a deputy. */
  roles: Role[]; may: (path: string) => boolean;
  db: Db; wos: WorkOrder[]; now: string; ready: boolean;
  /** The last refresh failed, so what is on screen may be old. */
  stale: boolean;
  /** Keeps one job loaded in full while its page is open. */
  openJob: (id?: string) => void;
  /** Runs a command as the current user. Shows the rule message and returns false when it is refused. */
  act: (cmd: Command, okMsg?: string) => Promise<{ id?: string } | false>;
  refresh: () => Promise<void>; showError: (e: unknown) => void;
  skip: (min: number) => Promise<void>; reset: () => Promise<void>;
}
const C = createContext<Ctx>(null!);
export const useApp = () => useContext(C);
const POLL_MS = 15_000;

export function AppProvider({ children }: { children: React.ReactNode }) {
  const [picked, setPicked] = useState<User | null>(null);
  const [state, setState] = useState<{ db: Db; now: string } | null>(null);
  const [stale, setStale] = useState(false);
  const [toast, setToast] = useState<{ text: string; bad: boolean } | null>(null);
  const opened = useRef<string>(undefined); const turn = useRef(0);
  const user = HTTP ? state?.db.me?.user ?? null : picked;
  const showError = useCallback((e: unknown) => {
    if (!(e instanceof Error)) return;
    if (!(e instanceof RuleError)) console.warn(e);
    setToast({ text: e.message, bad: true });
  }, []);
  const refresh = useCallback(async () => {
    // An answer that was overtaken by a later request would bring back old data.
    const mine = ++turn.current; const current = () => mine === turn.current;
    try { const db = await api.getState(opened.current); if (current()) { setState({ db, now: nowIso() }); setStale(false); } }
    catch (e) {
      if (!current()) return;
      if (isSignedOut(e)) { setState({ db: signedOut(), now: nowIso() }); setStale(false); }
      else if (HTTP) { console.warn(e); setStale(true); } else showError(e);
    }
  }, [showError]);

  useEffect(() => {
    if (!HTTP) try { const id = localStorage.getItem("cmms-user"); if (id) setPicked(USERS.find((u) => u.id === id) ?? null); } catch {}
    refresh();
    const again = () => { if (!HTTP || document.visibilityState === "visible") refresh(); };
    const t = setInterval(again, POLL_MS); if (HTTP) document.addEventListener("visibilitychange", again);
    return () => { clearInterval(t); document.removeEventListener("visibilitychange", again); };
  }, [refresh]);
  useEffect(() => { if (!toast) return; const t = setTimeout(() => setToast(null), toast.bad ? 7000 : 3000); return () => clearTimeout(t); }, [toast]);

  const login: Ctx["login"] = async (id, password) => {
    if (HTTP) { await signIn(id, password ?? ""); await refresh(); }
    else { setPicked(USERS.find((x) => x.id === id)!); try { localStorage.setItem("cmms-user", id); } catch {} }
    setToast(null);
  };
  const logout = async () => {
    if (!HTTP) { setPicked(null); try { localStorage.removeItem("cmms-user"); } catch {} return; }
    try { await signOut(); } catch (e) { if (!isSignedOut(e)) return showError(e); }
    turn.current++; setState({ db: signedOut(), now: nowIso() });
  };
  const openJob = useCallback((id?: string) => { opened.current = id; if (HTTP && id) refresh(); }, [refresh]);
  const act: Ctx["act"] = async (cmd, okMsg) => {
    try {
      const id = await api.run(cmd, user!.id); await refresh();
      const warning = takeWarning(); setToast(warning ? { text: warning, bad: true } : okMsg ? { text: okMsg, bad: false } : null); return { id };
    } catch (e) {
      showError(e);
      // Somebody else may have changed the job, or the session may have ended: show how things are now.
      if (HTTP) await refresh();
      return false;
    }
  };
  const skip = async (min: number) => { try { fastForward(min); } catch (e) { showError(e); } await refresh(); };
  const reset = async () => { resetMock(); await refresh(); };
  const roles = useMemo(() => (user && state ? [...new Set(authorities(state.db, user.id, state.now).map((a) => a.role))] : []), [user, state]);
  const may = (path: string) => (state?.db.me ? canOpenWith(path, state.db.me.permissions, roles) : canOpen(path, roles));

  return (
    <C.Provider value={{ user, login, logout, roles, may, db: state?.db as Db, wos: state?.db.workOrders ?? [], now: state?.now ?? "", ready: !!state, stale, openJob, act, refresh, showError, skip, reset }}>
      {children}
      {/* At the top, because the button to try again is usually at the bottom of a form. */}
      {toast && (
        <div role={toast.bad ? "alert" : "status"} className={`fixed inset-x-4 top-20 z-50 mx-auto flex max-w-lg items-start justify-between gap-3 rounded-lg p-3 text-sm text-white shadow-lg ${toast.bad ? "bg-red-700" : "bg-green-700"}`}>
          <span>{toast.text}</span><button aria-label="ปิดข้อความ" onClick={() => setToast(null)} className="min-h-6 min-w-6">✕</button>
        </div>)}
    </C.Provider>
  );
}
