"use client";
import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import type { Db, Role, User, WorkOrder } from "@/lib/types";
import { USERS } from "@/mock/data";
import { api, demoNow, fastForward, resetMock } from "@/lib/api";
import { RuleError, authorities, type Command } from "@/lib/engine";

interface Ctx {
  user: User | null; login: (id: string) => void; logout: () => void;
  /** Own role plus any role currently held as a deputy. */
  roles: Role[];
  db: Db; wos: WorkOrder[]; now: string; ready: boolean;
  /** Runs a command as the current user. Shows the rule message and returns false when it is refused. */
  act: (cmd: Command, okMsg?: string) => Promise<{ id?: string } | false>;
  showError: (e: unknown) => void;
  skip: (min: number) => Promise<void>; reset: () => Promise<void>;
}
const C = createContext<Ctx>(null!);
export const useApp = () => useContext(C);
const POLL_MS = 15_000;

export function AppProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [state, setState] = useState<{ db: Db; now: string } | null>(null);
  const [toast, setToast] = useState<{ text: string; bad: boolean } | null>(null);
  const showError = useCallback((e: unknown) => {
    if (!(e instanceof Error)) return;
    if (!(e instanceof RuleError)) console.warn(e);
    setToast({ text: e.message, bad: true });
  }, []);
  const refresh = useCallback(async () => { try { const db = await api.getState(); setState({ db, now: demoNow() }); } catch (e) { showError(e); } }, [showError]);

  useEffect(() => {
    try { const id = localStorage.getItem("cmms-user"); if (id) setUser(USERS.find((u) => u.id === id) ?? null); } catch {}
    refresh();
    const t = setInterval(refresh, POLL_MS); return () => clearInterval(t);
  }, [refresh]);
  useEffect(() => { if (!toast) return; const t = setTimeout(() => setToast(null), toast.bad ? 7000 : 3000); return () => clearTimeout(t); }, [toast]);

  const login = (id: string) => { setUser(USERS.find((x) => x.id === id)!); setToast(null); try { localStorage.setItem("cmms-user", id); } catch {} };
  const logout = () => { setUser(null); try { localStorage.removeItem("cmms-user"); } catch {} };
  const act: Ctx["act"] = async (cmd, okMsg) => {
    try { const id = await api.run(cmd, user!.id); await refresh(); setToast(okMsg ? { text: okMsg, bad: false } : null); return { id }; }
    catch (e) { showError(e); return false; }
  };
  const skip = async (min: number) => { try { fastForward(min); } catch (e) { showError(e); } await refresh(); };
  const reset = async () => { resetMock(); await refresh(); };
  const roles = useMemo(() => (user && state ? [...new Set(authorities(state.db, user.id, state.now).map((a) => a.role))] : []), [user, state]);

  return (
    <C.Provider value={{ user, login, logout, roles, db: state?.db as Db, wos: state?.db.workOrders ?? [], now: state?.now ?? "", ready: !!state, act, showError, skip, reset }}>
      {children}
      {toast && (
        <div role={toast.bad ? "alert" : "status"} className={`fixed inset-x-4 bottom-4 z-50 mx-auto flex max-w-lg items-start justify-between gap-3 rounded-lg p-3 text-sm text-white shadow-lg ${toast.bad ? "bg-red-700" : "bg-green-700"}`}>
          <span>{toast.text}</span><button aria-label="ปิดข้อความ" onClick={() => setToast(null)} className="min-h-6 min-w-6">✕</button>
        </div>)}
    </C.Provider>
  );
}
