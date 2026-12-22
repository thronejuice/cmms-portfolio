"use client";
import { useCallback, useState, useSyncExternalStore } from "react";

/** Loads again whenever `key` changes, and keeps showing the last answer meanwhile. `wait` lets typing settle first. */
export function useLoad<T>(key: string | null, load: () => Promise<T>, wait = 0) {
  const [box] = useState(() => ({ load, answer: {} as { data?: T; error?: string } })); box.load = load;
  const subscribe = useCallback((changed: () => void) => {
    if (key === null) return () => {};
    let live = true; const show = (answer: typeof box.answer) => { if (live) { box.answer = answer; changed(); } };
    const t = setTimeout(() => box.load().then((data) => show({ data }), (e) => show({ ...box.answer, error: e instanceof Error ? e.message : String(e) })), wait);
    return () => { live = false; clearTimeout(t); };
  }, [key, wait, box]);
  const read = () => box.answer;
  return useSyncExternalStore(subscribe, read, read);
}
