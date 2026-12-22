"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, inputCls } from "@/components/ui";
import { call, get, reloadDirectory } from "@/lib/http";
import { useLoad } from "@/lib/useLoad";

type Place = components["schemas"]["Place"]; type Kind = "plants" | "areas" | "lines";
const NAME: Record<Kind, string> = { plants: "โรงงาน", areas: "พื้นที่", lines: "ไลน์" };

/** Plants, areas and lines. Machines and people's access hang on them, so a place is closed instead of deleted. */
export function PlaceAdmin() {
  const { refresh, showError } = useApp();
  const [version, setVersion] = useState(0); const [open, setOpen] = useState(""); const [closed, setClosed] = useState(false);
  const { data, error } = useLoad(`places#${version}`, async () => { const [plants, areas, lines] = await Promise.all((["plants", "areas", "lines"] as const).map((k) => get<{ items: Place[] }>(`/${k}?include_inactive=true`))); return { plants: plants.items, areas: areas.items, lines: lines.items }; });
  const save = async (work: () => Promise<unknown>) => { try { await work(); reloadDirectory(); setOpen(""); setVersion((v) => v + 1); await refresh(); return true; } catch (e) { showError(e); return false; } };
  const shown = (list: Place[]) => list.filter((p) => closed || p.is_active);
  const add = (kind: Kind, parent?: Record<string, string>) => {
    const key = `new-${kind}-${parent ? Object.values(parent)[0] : ""}`;
    return open === key ? <PlaceForm kind={kind} onClose={() => setOpen("")} onSave={(v) => save(() => call("POST", `/${kind}`, { ...v, ...parent }))} />
      : <Btn variant={kind === "plants" ? "primary" : "ghost"} onClick={() => setOpen(key)}>เพิ่ม{NAME[kind]}</Btn>;
  };
  const row = (kind: Kind, p: Place) => open === p.id
    ? <PlaceForm kind={kind} place={p} onClose={() => setOpen("")} onSave={({ name }) => save(() => call("PATCH", `/${kind}/${p.id}`, { name }))} />
    : <div className="flex flex-wrap items-center gap-2"><span className={`min-w-0 flex-1 ${p.is_active ? "" : "text-slate-500"}`}><b className="font-mono">{p.code}</b> {p.name}{!p.is_active && " (ปิดใช้งาน)"}</span>
      <Btn variant="ghost" aria-label={`แก้ชื่อ ${p.code}`} onClick={() => setOpen(p.id)}>แก้ชื่อ</Btn>
      <Btn variant="ghost" aria-label={`${p.is_active ? "ปิดใช้งาน" : "เปิดใช้งาน"} ${p.code}`} onClick={() => save(() => call("PATCH", `/${kind}/${p.id}`, { is_active: !p.is_active }))}>{p.is_active ? "ปิดใช้งาน" : "เปิดใช้งาน"}</Btn></div>;
  return (<><PageHeader title="สถานที่" sub="โรงงาน → พื้นที่ → ไลน์ → เครื่องจักร" action={<label className="flex min-h-11 items-center gap-2 text-sm"><input type="checkbox" className="size-5" checked={closed} onChange={(e) => setClosed(e.target.checked)} />แสดงที่ปิดใช้งาน</label>} />
    {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
    {!data ? !error && <p className="text-slate-500">กำลังโหลด…</p> : <div className="space-y-4">
      {!data.plants.length && <p className="text-sm text-slate-600">ยังไม่มีโรงงาน เริ่มจากเพิ่มโรงงาน แล้วเพิ่มพื้นที่และไลน์ข้างใน จากนั้นจึงเพิ่มเครื่องจักรได้</p>}
      {shown(data.plants).map((p) => <Card key={p.id}>{row("plants", p)}
        <ul className="mt-3 space-y-3 border-l-2 border-slate-200 pl-4">{shown(data.areas.filter((a) => a.plant_id === p.id)).map((a) => <li key={a.id}>{row("areas", a)}
          <ul className="mt-2 space-y-2 border-l-2 border-slate-200 pl-4 text-sm">{shown(data.lines.filter((l) => l.area_id === a.id)).map((l) => <li key={l.id}>{row("lines", l)}</li>)}
            {a.is_active && <li>{add("lines", { area_id: a.id })}</li>}</ul></li>)}
          {p.is_active && <li>{add("areas", { plant_id: p.id })}</li>}</ul></Card>)}
      {add("plants")}</div>}</>);
}

function PlaceForm({ kind, place, onSave, onClose }: { kind: Kind; place?: Place; onSave: (v: { code: string; name: string }) => Promise<boolean>; onClose: () => void }) {
  const [code, setCode] = useState(place?.code ?? ""); const [name, setName] = useState(place?.name ?? ""); const [busy, setBusy] = useState(false);
  return (<form onSubmit={async (e) => { e.preventDefault(); setBusy(true); if (!(await onSave({ code: code.trim().toUpperCase(), name: name.trim() }))) setBusy(false); }} className="grid items-start gap-2 rounded-lg border border-blue-200 bg-blue-50 p-3 sm:grid-cols-[12rem_1fr]">
    {!place && <Field label={`รหัส${NAME[kind]}`} hint="A–Z และ 0–9 ไม่เกิน 8 ตัว แก้ภายหลังไม่ได้"><input autoFocus value={code} maxLength={8} pattern="[A-Za-z0-9]{1,8}" onChange={(e) => setCode(e.target.value)} className={`${inputCls} font-mono uppercase`} /></Field>}
    <Field label={`ชื่อ${NAME[kind]}`}><input autoFocus={!!place} value={name} maxLength={100} onChange={(e) => setName(e.target.value)} className={inputCls} /></Field>
    <div className="flex gap-2 sm:col-span-2"><Btn type="submit" disabled={busy || !name.trim() || (!place && !code.trim())}>บันทึก</Btn><Btn type="button" variant="ghost" onClick={onClose}>ยกเลิก</Btn></div></form>);
}
