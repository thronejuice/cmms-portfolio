"use client";
import { useEffect, useRef, useState } from "react";

/** Loads again whenever `key` changes, and keeps showing the last answer meanwhile. `wait` lets typing settle first. */
export function useLoad<T>(key: string | null, load: () => Promise<T>, wait = 0) {
  const [state, set] = useState<{ data?: T; error?: string }>({}); const latest = useRef(load); latest.current = load;
  useEffect(() => {
    if (key === null) return;
    let live = true;
    const t = setTimeout(() => latest.current().then((data) => live && set({ data }), (e) => live && set((s) => ({ ...s, error: e instanceof Error ? e.message : String(e) }))), wait);
    return () => { live = false; clearTimeout(t); };
  }, [key, wait]);
  return state;
}
