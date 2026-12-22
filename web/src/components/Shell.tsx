"use client";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { Activity, BarChart3, Bell, Boxes, CalendarClock, ClipboardList, Cog, FileText, Gauge, Inbox, ListChecks, MapPin, Menu, PlusCircle, ScrollText, ShoppingCart, Tags, Truck, UserCheck, Users, Wallet, Wrench, X } from "lucide-react";
import { useApp } from "./AppProvider";
import { ROLE_LABEL } from "@/lib/workflow";
import { HTTP } from "@/lib/mode";
import { fmtDateTime } from "@/lib/time";
import { COMPANY, USERS } from "@/lib/directory";
import clsx from "clsx";

const NAV = [
  { h: "/", t: "แดชบอร์ด", i: Gauge }, { h: "/report", t: "แจ้งซ่อม (BM)", i: PlusCircle }, { h: "/requests", t: "คำขอ/คัดกรอง", i: Inbox },
  { h: "/work-orders", t: "ใบสั่งงาน", i: Wrench }, { h: "/notifications", t: "แจ้งเตือน", i: Bell }, { h: "/assets", t: "เครื่องจักร", i: Cog },
  { h: "/analytics", t: "รายงาน/KPI", i: BarChart3 }, { h: "/delegations", t: "ผู้รักษาการ", i: UserCheck },
  { h: "/pm", t: "PM", i: CalendarClock }, { h: "/checklists", t: "Checklists", i: ListChecks }, { h: "/meters", t: "มิเตอร์", i: Activity }, { h: "/parts", t: "อะไหล่/คลัง", i: Boxes },
  { h: "/purchase-orders", t: "ใบสั่งซื้อ", i: ShoppingCart }, { h: "/vendors", t: "ผู้ขาย/ผู้รับเหมา", i: Truck }, { h: "/costs", t: "ต้นทุน", i: Wallet },
  { h: "/files", t: "เอกสาร", i: FileText }, { h: "/locations", t: "สถานที่", i: MapPin },
  { h: "/users", t: "ผู้ใช้/บทบาท", i: Users }, { h: "/settings/sla", t: "ตั้งค่า SLA", i: ClipboardList }, { h: "/settings/choices", t: "ตัวเลือกความเสีย", i: Tags }, { h: "/audit", t: "Audit log", i: ScrollText },
];

export default function Shell({ children }: { children: React.ReactNode }) {
  const { user, login, logout, ready, stale, may, roles, db, now, act, skip, reset, refresh } = useApp();
  const path = usePathname(); const router = useRouter(); const [open, setOpen] = useState(false);
  const isLogin = path === "/login";
  const mustChange = !!db?.me?.mustChangePassword;
  useEffect(() => {
    if (ready && !user && !isLogin) router.replace(HTTP && path !== "/" ? `/login?next=${encodeURIComponent(path + window.location.search)}` : "/login");
    if (user && mustChange && path !== "/password") router.replace("/password");
  }, [ready, user, isLogin, router, path, mustChange]);
  if (isLogin) return <>{children}</>;
  if (!user || !ready) return <div className="p-8 text-slate-500">{stale ? <>เชื่อมต่อระบบไม่ได้ <button onClick={refresh} className="min-h-11 px-2 text-blue-700 underline">ลองใหม่</button></> : "กำลังโหลด…"}</div>;
  if (mustChange) return <main className="mx-auto max-w-md p-4">{path === "/password" ? children : null}</main>;
  const unread = db.me?.unread ?? db.notifications.filter((n) => n.to === user.id && !n.readAt).length;
  const onDuty = db.onDuty.includes(user.id);
  const actingFor = roles.filter((r) => r !== user.role);
  return (
    <div className="min-h-screen bg-slate-50 lg:flex">
      <header className="sticky top-0 z-20 flex items-center justify-between bg-blue-900 px-4 py-3 text-white lg:hidden">
        <button aria-label="เมนู" onClick={() => setOpen(!open)} className="min-h-11 min-w-11">{open ? <X /> : <Menu />}</button>
        <span className="font-semibold">CMMS</span>
        {may("/report") ? <Link href="/report" className="rounded bg-orange-500 px-3 py-2 text-sm font-semibold">แจ้งซ่อม</Link> : <span className="w-11" />}
      </header>
      <aside className={clsx("fixed inset-y-0 left-0 z-30 w-64 shrink-0 overflow-y-auto bg-blue-900 p-3 text-blue-50 transition lg:static lg:visible lg:translate-x-0", open ? "translate-x-0" : "invisible -translate-x-full")}>
        <div className="mb-4 flex items-start justify-between px-2 pt-2"><div><p className="text-xl font-bold">CMMS</p><p className="text-xs text-blue-200">{COMPANY}</p></div>
          <button aria-label="ปิดเมนู" onClick={() => setOpen(false)} className="min-h-11 min-w-11 lg:hidden"><X /></button></div>
        <nav className="space-y-0.5">{NAV.filter((n) => may(n.h)).map(({ h, t, i: I }) => (
          <Link key={h} href={h} onClick={() => setOpen(false)} className={clsx("flex min-h-11 items-center gap-3 rounded-lg px-3 text-sm", (h === "/" ? path === "/" : path.startsWith(h)) ? "bg-blue-700 font-semibold" : "hover:bg-blue-800")}><I size={18} />{t}</Link>))}
        </nav>
      </aside>
      <div className="min-w-0 flex-1">
        {stale && <p role="alert" className="border-b bg-red-700 px-4 py-2 text-sm text-white">เชื่อมต่อระบบไม่ได้ ข้อมูลบนจอเป็นของ {fmtDateTime(now)} ระบบกำลังลองใหม่ให้</p>}
        {!HTTP && <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-amber-50 px-4 py-1.5 text-xs text-amber-900">
          <span className="font-medium">DEMO<span className="hidden sm:inline"> · ข้อมูลสมมติทั้งหมด · เวลา demo</span> {fmtDateTime(now)}</span>
          <span className="flex gap-1">
            <button onClick={() => skip(15)} className="min-h-9 rounded border border-amber-300 px-2 hover:bg-amber-100">⏩ +15<span className="hidden sm:inline"> นาที</span></button>
            <button onClick={() => { if (window.confirm("ล้างงานที่ลองทำไว้ แล้วเริ่มข้อมูลตัวอย่างใหม่?")) reset(); }} className="min-h-9 rounded border border-amber-300 px-2 hover:bg-amber-100">เริ่ม<span className="hidden sm:inline">ข้อมูล</span>ใหม่</button>
          </span>
        </div>}
        <div className="flex flex-wrap items-center justify-end gap-2 border-b bg-white px-4 py-2 text-sm">
          {user.role === "technician" && <button onClick={() => act({ type: "duty", on: !onDuty })} aria-pressed={onDuty} className={clsx("min-h-11 rounded-lg border px-3", onDuty ? "border-green-600 bg-green-50 text-green-800" : "border-slate-300 text-slate-600")}>{onDuty ? "🟢 เข้ากะ" : "⚪ ออกกะ"}<span className="hidden sm:inline">{onDuty ? "อยู่ · กดเพื่อออก" : " · กดเพื่อเข้า"}</span></button>}
          {actingFor.length > 0 && <span className="rounded bg-violet-100 px-2 py-1 text-xs text-violet-900">รักษาการ: {actingFor.map((r) => ROLE_LABEL[r].split(" (")[0]).join(", ")}</span>}
          <Link href="/notifications" aria-label={`แจ้งเตือน ${unread} รายการที่ยังไม่อ่าน`} className="relative grid min-h-11 min-w-11 place-items-center rounded-lg hover:bg-slate-100"><Bell size={20} />{unread > 0 && <span className="absolute right-0 top-0 min-w-5 rounded-full bg-red-600 px-1 text-center text-xs font-bold text-white">{unread}</span>}</Link>
          {HTTP ? <Link href="/password" className="min-w-0 rounded-lg px-2 py-1 leading-tight hover:bg-slate-100" title="เปลี่ยนรหัสผ่าน"><span className="block truncate font-medium">{user.name}</span><span className="block text-xs text-slate-500">{ROLE_LABEL[user.role].split(" (")[0]}</span></Link> : <>
          <label className="sr-only" htmlFor="who">สลับผู้ใช้</label>
          <select id="who" value={user.id} onChange={(e) => login(e.target.value)} className="min-h-11 min-w-0 max-w-[9.5rem] rounded border border-slate-300 bg-white px-2 sm:max-w-none">
            {USERS.map((u) => <option key={u.id} value={u.id}>{u.name} · {ROLE_LABEL[u.role].split(" (")[0]}</option>)}</select></>}
          <button onClick={() => logout()} className="min-h-11 px-2 text-blue-700">ออก</button>
        </div>
        <main className="p-4 lg:p-6">{may(path) ? children : <p className="rounded-xl border bg-white p-6 text-slate-600">บทบาทของคุณไม่มีสิทธิ์เปิดหน้านี้</p>}</main>
      </div>
    </div>
  );
}
