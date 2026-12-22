"use client";
import { useRouter } from "next/navigation";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, PageHeader } from "@/components/ui";
import { HTTP } from "@/lib/mode";
import { fmtDateTime } from "@/lib/time";

const TONE = { info: "border-blue-400", warning: "border-amber-500", critical: "border-red-600" };
const LABEL = { info: "ทั่วไป", warning: "เตือน", critical: "ด่วน" };
export default function Notifications() {
  const { user, db, act } = useApp(); const router = useRouter(); const mine = db.notifications.filter((n) => n.to === user!.id); const unread = mine.some((n) => !n.readAt);
  return (<><PageHeader title="แจ้งเตือน" sub={HTTP ? "ตรวจข้อความใหม่ทุก 15 วินาทีขณะเปิดแอป" : "แจ้งในระบบขณะเปิดแอปเท่านั้น (demo ตรวจทุก 15 วินาที)"} action={<Btn variant="ghost" disabled={!unread} onClick={() => act({ type: "read" })}>อ่านแล้วทั้งหมด</Btn>} />
    <Card>{mine.length === 0 && <p className="text-sm text-slate-500">ยังไม่มีแจ้งเตือน</p>}
      <ul className="space-y-2">{mine.map((n) => <li key={n.id}><button onClick={async () => { await act({ type: "read", id: n.id }); router.push(`/work-orders/${n.woId}`); }} className={`w-full rounded-lg border border-l-4 p-3 text-left hover:bg-slate-50 ${TONE[n.level]} ${n.readAt ? "opacity-60" : "bg-slate-50"}`}>
        <span className="flex flex-wrap justify-between gap-2 text-sm"><b>{!n.readAt && "● "}{n.title}</b><span className="text-xs text-slate-500">{LABEL[n.level]} · {fmtDateTime(n.at)}</span></span><span className="text-sm text-slate-600">{n.body}</span></button></li>)}</ul></Card></>);
}
