import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api } from "./api";
import { getApp, showToast, watchApp } from "./app-store";

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

test("a message leaves by itself, and a newer one gets its full time", () => {
  showToast({ text: "one", bad: false }); vi.advanceTimersByTime(2900);
  showToast({ text: "two", bad: true }); vi.advanceTimersByTime(6900); expect(getApp().toast?.text).toBe("two");
  vi.advanceTimersByTime(200); expect(getApp().toast).toBeNull();
});

test("the data is read again only while someone is watching", async () => {
  const read = vi.spyOn(api, "getState"); const told = vi.fn(); const stop = watchApp()(told);
  await vi.advanceTimersByTimeAsync(0); expect(read).toHaveBeenCalledTimes(1); expect(getApp().data).not.toBeNull(); expect(told).toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(15_000); expect(read).toHaveBeenCalledTimes(2);
  stop(); await vi.advanceTimersByTimeAsync(60_000); expect(read).toHaveBeenCalledTimes(2);
});
