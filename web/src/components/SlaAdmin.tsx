"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { SLA_DEFAULTS, fmtMin } from "@/lib/sla";
import { call, get, serverNow } from "@/lib/http";
import { addMin, fmtDateTime, fromInput, toInput } from "@/lib/time";
import { useLoad } from "@/lib/useLoad";
import { ROLE_LABEL } from "@/lib/workflow";

type Api = components["schemas"]; type Version = Api["SlaVersion"]; type Target = Api["SlaTarget"]; type Place = Api["Place"];
const LABEL = Object.fromEntries(SLA_DEFAULTS.map((s) => [s.priority, s.label]));
export const SLA_HEAD = ["Priority", "ระดับ", "Response", "Arrival", "Restoration", "เตือน", "Escalate", "เกิน SLA แจ้ง"];
/** The table that comes with the system carries a date long ago instead of a real start. */
const since = (v: Version) => (v.created_by_name ? fmtDateTime(v.effective_from) : "เริ่มติดตั้งระบบ");
const Targets = ({ v }: { v: Version }) => <Table head={SLA_HEAD} rows={v.targets.map((s) => [s.priority, LABEL[s.priority], fmtMin(s.response_minutes), fmtMin(s.arrival_minutes), fmtMin(s.restoration_minutes), `${s.warning_percent}% → ช่าง`, `${s.escalation_percent}% → หัวหน้าบำรุง`, ROLE_LABEL[s.breach_role]])} />;

/** What applies to new jobs of a plant now, what comes next and what came before. Open jobs keep the version they started with. */
export function SlaAdmin() {
  const { db, now, showError } = useApp(); const edit = !!db.me?.permissions.includes("sla.write");
  const [picked, setPicked] = useState(""); const [version, setVersion] = useState(0); const [form, setForm] = useState(false); const [seen, setSeen] = useState("");
  const { data: plants } = useLoad("plants", () => get<{ items: Place[] }>("/plants")); const plant = picked || plants?.items[0]?.id;
  // A scheduled version takes over by itself, so look again with every refresh.
  const { data, error } = useLoad(plant ? `${plant}#${version}#${now}` : null, async () => { const [current, all] = await Promise.all([get<Version>(`/sla/effective?plant_id=${plant}`), get<{ items: Version[] }>("/sla/versions")]); return { plant, current, all: all.items, at: serverNow() }; });
  if (plants && !plants.items.length) return <><PageHeader title="ตั้งค่า SLA" /><Card><p className="text-sm">ยังไม่มีโรงงาน เพิ่มโรงงานที่หน้าสถานที่ก่อน</p></Card></>;
  const v = data?.plant === plant ? data?.current : undefined; const name = (id: string | null) => (id ? plants?.items.find((p) => p.id === id)?.code ?? "—" : "ทุกโรงงานที่ไม่มีตารางของตัวเอง");
  const list = (data?.all ?? []).filter((x) => !x.plant_id || x.plant_id === plant);
  // The version in force has started, even if the clocks differ by a second.
  const waiting = (x: Version) => x.id !== v?.id && new Date(x.effective_from) > new Date(data!.at);
  const state = (x: Version) => x.id === v?.id ? "ใช้อยู่" : waiting(x) ? "รอเริ่ม" : x.effective_until && new Date(x.effective_until) <= new Date(data!.at) ? "เลิกใช้" : "โรงงานนี้ใช้ตารางของตัวเอง";
  const cancel = async (x: Version) => { try { await call("DELETE", `/sla/versions/${x.id}`); } catch (e) { showError(e); } setVersion((n) => n + 1); };
  return (<><PageHeader title="ตั้งค่า SLA" sub={v ? `ใช้กับใบใหม่ตั้งแต่ ${since(v)} · ${name(v.plant_id)}` : "กำลังโหลด…"} action={<div className="flex flex-wrap gap-2">
      {(plants?.items.length ?? 0) > 1 && <div className="w-48"><Pick value={plant ?? ""} onChange={(x) => { setPicked(x); setForm(false); }} empty={null} options={plants!.items.map((p) => [p.id, `${p.code} ${p.name}`])} /></div>}
      {edit && v && !form && <Btn onClick={() => setForm(true)}>ตั้งค่าใหม่</Btn>}</div>} />
    {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
    {form && v && <SlaForm key={plant} from={v} plant={plants!.items.find((p) => p.id === plant)!} onClose={() => setForm(false)} onSaved={() => { setForm(false); setVersion((n) => n + 1); }} />}
    {v && <Card title="ตารางที่ใช้อยู่"><Targets v={v} /></Card>}
    {list.length > 0 && <Card title="เวอร์ชันทั้งหมด" className="mt-4"><Table head={["เริ่มใช้", "ใช้กับ", "สถานะ", "ตั้งโดย", ""]} rows={list.map((x) => [since(x), name(x.plant_id), state(x), x.created_by_name ?? "ค่าเริ่มต้นของระบบ",
      <span key="a" className="flex flex-wrap gap-2"><Btn variant="ghost" aria-expanded={seen === x.id} onClick={() => setSeen(seen === x.id ? "" : x.id)}>{seen === x.id ? "ซ่อน" : "ดูตาราง"}</Btn>{edit && waiting(x) && <Btn variant="ghost" onClick={() => cancel(x)}>ยกเลิกเวอร์ชันนี้</Btn>}</span>])} />
      {list.filter((x) => x.id === seen).map((x) => <div key={x.id} className="mt-3 rounded-lg border border-slate-200 p-2"><p className="px-3 py-1 text-sm font-medium">เริ่มใช้ {since(x)}</p><Targets v={x} /></div>)}</Card>}</>);
}

type Num = "response_minutes" | "arrival_minutes" | "restoration_minutes" | "warning_percent" | "escalation_percent";
const NUMS: [Num, string][] = [["response_minutes", "Response (นาที)"], ["arrival_minutes", "Arrival (นาที)"], ["restoration_minutes", "Restoration (นาที)"], ["warning_percent", "เตือน (%)"], ["escalation_percent", "Escalate (%)"]];
/** The first thing wrong with a row, before the server says so. */
export function targetProblem(t: Target) {
  if (NUMS.some(([k]) => !Number.isInteger(t[k]) || t[k] < 1)) return "ใส่จำนวนเต็มตั้งแต่ 1 ให้ครบทุกช่อง";
  if (t.response_minutes > t.arrival_minutes || t.arrival_minutes > t.restoration_minutes) return "ต้องเรียง Response ≤ Arrival ≤ Restoration";
  if (t.restoration_minutes > 30 * 24 * 60) return "Restoration ต้องไม่เกิน 30 วัน";
  if (t.warning_percent >= t.escalation_percent || t.escalation_percent > 99) return "เปอร์เซ็นต์เตือนต้องน้อยกว่า Escalate และไม่เกิน 99";
}

function SlaForm({ from, plant, onSaved, onClose }: { from: Version; plant: Place; onSaved: () => void; onClose: () => void }) {
  const { now, showError } = useApp(); const [targets, setTargets] = useState<Target[]>(from.targets); const [scope, setScope] = useState(from.plant_id ? "plant" : "");
  const [later, setLater] = useState(false); const [at, setAt] = useState(() => toInput(addMin(now, 24 * 60))); const [busy, setBusy] = useState(false);
  const change = (i: number, t: Partial<Target>) => setTargets(targets.map((x, j) => (j === i ? { ...x, ...t } : x))); const problems = targets.map(targetProblem);
  const save = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true);
    try { await call("POST", "/sla/versions", { plant_id: scope === "plant" ? plant.id : null, effective_from: later ? fromInput(at) : null, targets }); onSaved(); } catch (x) { showError(x); setBusy(false); }
  };
  return (<Card title="ตั้งค่า SLA เวอร์ชันใหม่" className="mb-4"><form onSubmit={save} className="space-y-4">
    <p className="text-sm text-slate-600">ใช้กับใบที่แจ้งหลังเวลาเริ่มเท่านั้น ใบที่เปิดอยู่ใช้ค่าเดิมจนปิด เวอร์ชันที่เริ่มแล้วแก้หรือลบไม่ได้ ต้องตั้งเวอร์ชันใหม่แทน</p>
    {targets.map((t, i) => <fieldset key={t.priority} className="rounded-lg border border-slate-200 p-3"><legend className="px-1 text-sm font-semibold">{t.priority} {LABEL[t.priority]}</legend>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">{NUMS.map(([k, label]) => <Field key={k} label={label}><input type="number" min={1} step={1} aria-label={`${t.priority} ${label}`} value={Number.isNaN(t[k]) ? "" : t[k]} onChange={(e) => change(i, { [k]: e.target.valueAsNumber })} className={inputCls} /></Field>)}
        <Field label="เกิน SLA แจ้ง"><Pick value={t.breach_role} onChange={(x) => change(i, { breach_role: x as Target["breach_role"] })} empty={null} options={(["supervisor", "manager"] as const).map((r) => [r, ROLE_LABEL[r].split(" (")[0]])} /></Field></div>
      {problems[i] && <p role="alert" className="mt-2 text-sm text-red-700">{problems[i]}</p>}</fieldset>)}
    <div className="grid gap-3 sm:grid-cols-3"><Field label="ใช้กับ *"><Pick value={scope} onChange={setScope} options={[["plant", `เฉพาะ ${plant.code} ${plant.name}`], ["all", "ทุกโรงงานที่ไม่มีตารางของตัวเอง"]]} /></Field>
      <Field label="เริ่มใช้"><Pick value={later ? "later" : "now"} onChange={(x) => setLater(x === "later")} empty={null} options={[["now", "ทันทีที่บันทึก"], ["later", "กำหนดเวลา"]]} /></Field>
      {later && <Field label="วันเวลาที่เริ่ม"><input type="datetime-local" min={toInput(now)} value={at} onChange={(e) => setAt(e.target.value)} className={inputCls} /></Field>}</div>
    {scope === "all" && from.plant_id && <p className="rounded bg-amber-50 p-2 text-sm text-amber-900">{plant.code} มีตารางของตัวเอง เวอร์ชันนี้จึงไม่มีผลกับ {plant.code}</p>}
    <div className="flex gap-2"><Btn type="submit" disabled={busy || !scope || problems.some(Boolean) || (later && !at)}>บันทึกเวอร์ชันใหม่</Btn><Btn type="button" variant="ghost" onClick={onClose}>ยกเลิก</Btn></div>
  </form></Card>);
}
