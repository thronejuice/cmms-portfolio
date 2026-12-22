"use client";
import { useParams, usePathname } from "next/navigation";
import { createContext, useContext, useMemo, useSyncExternalStore } from "react";
import type { Db, Role, User, WorkOrder } from "@/lib/types";
import { START, act, getApp, login, logout, refresh, reset, showError, showToast, skip, userOf, watchApp } from "@/lib/app-store";
import { authorities } from "@/lib/engine";
import { canOpen, canOpenWith } from "@/lib/workflow";

const actions = { login, logout, act, refresh, showError, skip, reset };
type Ctx = typeof actions & {
  user: User | null;
  /** Own role plus any role currently held as a deputy. */
  roles: Role[]; may: (path: string) => boolean;
  db: Db; wos: WorkOrder[]; now: string; ready: boolean;
  /** The last refresh failed, so what is on screen may be old. */
  stale: boolean;
};
const C = createContext<Ctx>(null!);
export const useApp = () => useContext(C);

export function AppProvider({ children }: { children: React.ReactNode }) {
  const path = usePathname(); const { id } = useParams<{ id?: string }>();
  const job = path.startsWith("/work-orders/") ? id : undefined;
  const app = useSyncExternalStore(useMemo(() => watchApp(job), [job]), getApp, () => START);
  const { data, stale, toast } = app; const user = userOf(app);
  const roles = useMemo(() => (user && data ? [...new Set(authorities(data.db, user.id, data.now).map((a) => a.role))] : []), [user, data]);
  const may = (to: string) => (data?.db.me ? canOpenWith(to, data.db.me.permissions, roles) : canOpen(to, roles));

  return (
    <C.Provider value={{ ...actions, user, roles, may, db: data?.db as Db, wos: data?.db.workOrders ?? [], now: data?.now ?? "", ready: !!data, stale }}>
      {children}
      {/* At the top, because the button to try again is usually at the bottom of a form. */}
      {toast && (
        <div role={toast.bad ? "alert" : "status"} className={`fixed inset-x-4 top-20 z-50 mx-auto flex max-w-lg items-start justify-between gap-3 rounded-lg p-3 text-sm text-white shadow-lg ${toast.bad ? "bg-red-700" : "bg-green-700"}`}>
          <span>{toast.text}</span><button aria-label="ปิดข้อความ" onClick={() => showToast(null)} className="min-h-6 min-w-6">✕</button>
        </div>)}
    </C.Provider>
  );
}
