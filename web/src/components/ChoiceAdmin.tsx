"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, inputCls } from "@/components/ui";
import { call, get, reloadDirectory } from "@/lib/http";
import { useLoad } from "@/lib/useLoad";

type Term = components["schemas"]["Term"]; type Kind = components["schemas"]["TermKind"];
export const CHOICE_KINDS: [Kind, string, string][] = [
  ["failure_category", "ประเภทความเสีย", "ช่างเลือกตอนบันทึกผลซ่อม"], ["root_cause", "สาเหตุราก", "ช่างเลือกตอนบันทึกผลซ่อม"],
  ["repair_action", "วิธีซ่อม", "ช่างเลือกตอนบันทึกผลซ่อม"], ["sla_breach_reason", "สาเหตุที่เกิน SLA", "หัวหน้าบำรุงเลือกตอนปิดงานที่เกิน SLA"]];

/** The choices behind the repair result and the reports. Old jobs point at them, so a choice is switched off instead of deleted. */
export function ChoiceAdmin() {
  const { refresh, showError } = useApp();
  const [version, setVersion] = useState(0); const [open, setOpen] = useState(""); const [closed, setClosed] = useState(false);
  const { data, error } = useLoad(`choices#${version}`, () => get<{ items: Term[] }>("/taxonomy?include_inactive=true"));
  const save = async (work: () => Promise<unknown>) => { try { await work(); reloadDirectory(); setOpen(""); setVersion((v) => v + 1); await refresh(); return true; } catch (e) { showError(e); return false; } };
  return (<><PageHeader title="ตัวเลือกความเสีย" sub="รายการที่ช่างและหัวหน้าเลือกในใบงาน และใช้จัดกลุ่มในรายงาน" action={<label className="flex min-h-11 items-center gap-2 text-sm"><input type="checkbox" className="size-5" checked={closed} onChange={(e) => setClosed(e.target.checked)} />แสดงที่ปิดใช้งาน</label>} />
    <p className="mb-4 text-sm text-slate-600">เปลี่ยนชื่อแล้ว ใบงานเก่าและรายงานจะแสดงชื่อใหม่ด้วย ถ้าความหมายเปลี่ยน ให้ปิดตัวเดิมแล้วเพิ่มตัวใหม่ ตัวที่ปิดยังอยู่ในใบงานเก่า</p>
    {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
    {!data ? !error && <p className="text-slate-500">กำลังโหลด…</p> : <div className="grid items-start gap-4 xl:grid-cols-2">{CHOICE_KINDS.map(([kind, title, sub]) => {
      const list = data.items.filter((t) => t.kind === kind); const usable = list.filter((t) => t.is_active && !t.is_unknown);
      return (<Card key={kind} title={title}><p className="-mt-2 mb-3 text-sm text-slate-500">{sub}</p>
        <ul className="space-y-2 text-sm">{list.filter((t) => closed || t.is_active).map((t) => <li key={t.id}>{open === t.id
          ? <ChoiceForm term={t} order={t.sort_order} onClose={() => setOpen("")} onSave={(v) => save(() => call("PATCH", `/taxonomy/${t.id}`, v))} />
          : <div className="flex flex-wrap items-center gap-2"><span className={`min-w-0 flex-1 break-words ${t.is_active ? "" : "text-slate-500"}`}>{t.name}{!t.is_active && " (ปิดใช้งาน)"}</span>
            {/* The closing rules depend on this one, and the last choice is needed to close a job. */}
            {t.is_unknown ? <span className="flex min-h-11 items-center text-slate-500">ของระบบ แก้ไม่ได้</span> : <>
              <Btn variant="ghost" aria-label={`แก้ไข ${t.name}`} onClick={() => setOpen(t.id)}>แก้ไข</Btn>
              <Btn variant="ghost" aria-label={`${t.is_active ? "ปิดใช้งาน" : "เปิดใช้งาน"} ${t.name}`} disabled={t.is_active && usable.length === 1} onClick={() => save(() => call("PATCH", `/taxonomy/${t.id}`, { is_active: !t.is_active }))}>{t.is_active ? "ปิดใช้งาน" : "เปิดใช้งาน"}</Btn></>}</div>}</li>)}
          <li>{open === kind ? <ChoiceForm order={Math.max(0, ...list.filter((t) => !t.is_unknown).map((t) => t.sort_order)) + 1} onClose={() => setOpen("")} onSave={(v) => save(() => call("POST", "/taxonomy", { kind, ...v }))} />
            : <Btn variant="ghost" aria-label={`เพิ่ม${title}`} onClick={() => setOpen(kind)}>เพิ่มตัวเลือก</Btn>}</li></ul></Card>);
    })}</div>}</>);
}

function ChoiceForm({ term, order, onSave, onClose }: { term?: Term; order: number; onSave: (v: { name: string; sort_order: number }) => Promise<boolean>; onClose: () => void }) {
  const [name, setName] = useState(term?.name ?? ""); const [at, setAt] = useState(String(order)); const [busy, setBusy] = useState(false); const n = Number(at);
  return (<form onSubmit={async (e) => { e.preventDefault(); setBusy(true); if (!(await onSave({ name: name.trim(), sort_order: n }))) setBusy(false); }} className="grid items-start gap-2 rounded-lg border border-blue-200 bg-blue-50 p-3 sm:grid-cols-[1fr_8rem]">
    <Field label="ชื่อตัวเลือก"><input autoFocus value={name} maxLength={100} onChange={(e) => setName(e.target.value)} className={inputCls} /></Field>
    <Field label="ลำดับ" hint="เลขน้อยอยู่บน"><input type="number" min={0} max={10000} step={1} value={at} onChange={(e) => setAt(e.target.value)} className={inputCls} /></Field>
    <div className="flex gap-2 sm:col-span-2"><Btn type="submit" disabled={busy || !name.trim() || at === "" || !Number.isInteger(n) || n < 0 || n > 10000}>บันทึก</Btn><Btn type="button" variant="ghost" onClick={onClose}>ยกเลิก</Btn></div></form>);
}
