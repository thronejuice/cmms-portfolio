"use client";
import { useState } from "react";
import type { components } from "@/lib/api-schema";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, Pick, Table, inputCls } from "@/components/ui";
import { call, get } from "@/lib/http";
import { useLoad } from "@/lib/useLoad";
import { ROLE_LABEL } from "@/lib/workflow";
import type { Role } from "@/lib/types";
import type { Scope } from "@/lib/directory";

type Api = components["schemas"]; type Account = Api["User"]; type Place = Api["Place"];
const PAGE = 50; const ROLES = Object.keys(ROLE_LABEL) as Role[]; const short = (r: string) => ROLE_LABEL[r as Role].split(" (")[0];

/** Accounts of the API: who they are, what they may do and where. */
export function UserAdmin() {
  const { user, showError } = useApp();
  const [q, setQ] = useState(""); const [page, setPage] = useState(1); const [version, setVersion] = useState(0);
  const [editing, setEditing] = useState<Account | "new" | null>(null); const [secret, setSecret] = useState<{ who: string; password: string } | null>(null);
  const path = `/users?page_size=${PAGE}&page=${page}&q=${encodeURIComponent(q.trim())}`;
  const { data, error } = useLoad(`${path}#${version}`, () => get<{ items: Account[]; total: number }>(path), 250);
  const { data: places } = useLoad("places", async () => { const [p, a, l] = await Promise.all(["/plants", "/areas", "/lines"].map((x) => get<{ items: Place[] }>(x))); return { plants: p.items, areas: a.items, lines: l.items }; });
  const where = (s: Api["Scope"]) => {
    const p = places?.plants.find((x) => x.id === s.plant_id)?.code ?? "นอกขอบเขตของคุณ";
    const inner = s.line_id ? places?.lines.find((x) => x.id === s.line_id)?.code : s.area_id ? places?.areas.find((x) => x.id === s.area_id)?.code : "ทั้งโรงงาน";
    return `${p} ${inner ?? ""}`;
  };
  const run = async (work: () => Promise<unknown>) => { try { await work(); setVersion((v) => v + 1); } catch (e) { showError(e); } };
  const reset = (u: Account) => window.confirm(`ออกรหัสผ่านใหม่ให้ ${u.name}? รหัสเดิมจะใช้ไม่ได้ทันที`) && run(async () => { const r = await call<{ temporary_password: string }>("POST", `/users/${u.id}/reset-password`); setSecret({ who: `${u.employee_code} ${u.name}`, password: r.temporary_password }); });
  return (<><PageHeader title="ผู้ใช้ / บทบาท" sub={data ? `${data.total} บัญชี` : "กำลังโหลด…"} action={<Btn onClick={() => { setEditing("new"); setSecret(null); }}>เพิ่มผู้ใช้</Btn>} />
    {secret && <Card className="mb-4 border-amber-300 bg-amber-50"><p className="text-sm">รหัสผ่านชั่วคราวของ <b>{secret.who}</b> แสดงครั้งเดียว ส่งให้เจ้าตัวโดยตรง ระบบจะให้ตั้งรหัสใหม่ตอนเข้าใช้ครั้งแรก</p>
      <p className="my-2 select-all font-mono text-lg">{secret.password}</p><Btn variant="ghost" onClick={() => setSecret(null)}>ส่งให้แล้ว ปิดข้อความนี้</Btn></Card>}
    {editing && places && <AccountForm key={editing === "new" ? "new" : editing.id} account={editing === "new" ? undefined : editing} places={places} onClose={() => setEditing(null)}
      onSaved={(created) => { setEditing(null); if (created) setSecret({ who: `${created.user.employee_code} ${created.user.name}`, password: created.temporary_password }); setVersion((v) => v + 1); }} />}
    <Card><input aria-label="ค้นหาผู้ใช้" value={q} onChange={(e) => { setQ(e.target.value); setPage(1); }} placeholder="ค้นหา รหัสพนักงาน / ชื่อ" className={`${inputCls} mb-3 max-w-sm`} />
      {error && <p role="alert" className="mb-3 rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
      <Table head={["รหัส", "ชื่อ", "บทบาท", "ขอบเขต", "สถานะ", ""]} rows={(data?.items ?? []).map((u) => [u.employee_code, u.name, u.roles.map(short).join(", "), u.scopes.length ? u.scopes.map(where).join(", ") : "ยังไม่กำหนด (มองไม่เห็นข้อมูล)",
        u.status === "inactive" ? "ปิดใช้งาน" : u.must_change_password ? "รอตั้งรหัสผ่าน" : "ใช้งาน",
        <span key="a" className="flex flex-wrap gap-2"><Btn variant="ghost" onClick={() => setEditing(u)}>แก้ไข</Btn>{u.id !== user!.id && <><Btn variant="ghost" onClick={() => reset(u)}>ออกรหัสใหม่</Btn>
          <Btn variant="ghost" onClick={() => run(() => call("PATCH", `/users/${u.id}`, { status: u.status === "active" ? "inactive" : "active" }))}>{u.status === "active" ? "ปิดใช้งาน" : "เปิดใช้งาน"}</Btn></>}</span>])} />
      {(data?.total ?? 0) > PAGE && <div className="mt-3 flex items-center gap-2 text-sm"><Btn variant="ghost" disabled={page === 1} onClick={() => setPage(page - 1)}>ก่อนหน้า</Btn>หน้า {page}<Btn variant="ghost" disabled={page * PAGE >= data!.total} onClick={() => setPage(page + 1)}>ถัดไป</Btn></div>}</Card></>);
}

type Created = { user: Account; temporary_password: string };
function AccountForm({ account, places, onSaved, onClose }: { account?: Account; places: { plants: Place[]; areas: Place[]; lines: Place[] }; onSaved: (created?: Created) => void; onClose: () => void }) {
  const { showError } = useApp(); const [busy, setBusy] = useState(false);
  const [code, setCode] = useState(""); const [name, setName] = useState(account?.name ?? ""); const [email, setEmail] = useState(account?.email ?? ""); const [roles, setRoles] = useState<string[]>(account?.roles ?? []);
  const [scopes, setScopes] = useState<Scope[]>((account?.scopes as Scope[] | undefined) ?? (places.plants.length === 1 ? [{ plant_id: places.plants[0].id, area_id: null, line_id: null }] : []));
  const change = (i: number, s: Partial<Scope>) => setScopes(scopes.map((x, j) => (j === i ? { ...x, ...s } : x)));
  const options = (list: Place[]) => list.map((p): [string, string] => [p.id, `${p.code} ${p.name}`]);
  const save = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); const body = { name: name.trim(), roles, scopes };
    try {
      if (account) { await call("PATCH", `/users/${account.id}`, { ...body, email: email.trim() }); onSaved(); }
      else onSaved(await call<Created>("POST", "/users", { ...body, employee_code: code.trim(), email: email.trim() || null }));
    } catch (x) { showError(x); setBusy(false); }
  };
  return (<Card title={account ? `แก้ไข ${account.employee_code}` : "เพิ่มผู้ใช้"} className="mb-4"><form onSubmit={save} className="space-y-3">
    <div className="grid gap-3 sm:grid-cols-3">{!account && <Field label="รหัสพนักงาน"><input value={code} onChange={(e) => setCode(e.target.value)} className={inputCls} /></Field>}
      <Field label="ชื่อ"><input value={name} onChange={(e) => setName(e.target.value)} className={inputCls} /></Field><Field label="อีเมล (ไม่บังคับ)"><input type="email" value={email} onChange={(e) => setEmail(e.target.value)} className={inputCls} /></Field></div>
    <fieldset className="text-sm"><legend className="mb-1 font-medium">บทบาท</legend><div className="flex flex-wrap gap-x-4">{ROLES.map((r) => <label key={r} className="flex min-h-11 items-center gap-2"><input type="checkbox" className="size-5" checked={roles.includes(r)} onChange={() => setRoles(roles.includes(r) ? roles.filter((x) => x !== r) : [...roles, r])} />{short(r)}</label>)}</div></fieldset>
    <fieldset className="text-sm"><legend className="mb-1 font-medium">เห็นข้อมูลที่ไหน</legend><div className="space-y-2">{scopes.map((s, i) => <div key={i} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto]">
      <Pick value={s.plant_id} onChange={(v) => change(i, { plant_id: v, area_id: null, line_id: null })} empty={null} options={options(places.plants)} />
      <Pick value={s.area_id ?? ""} onChange={(v) => change(i, { area_id: v || null, line_id: null })} empty="ทุกพื้นที่" options={options(places.areas.filter((a) => a.plant_id === s.plant_id))} />
      <Pick value={s.line_id ?? ""} onChange={(v) => change(i, { line_id: v || null, ...(v && { area_id: places.lines.find((l) => l.id === v)!.area_id }) })} empty="ทุกไลน์" options={options(places.lines.filter((l) => l.plant_id === s.plant_id && (!s.area_id || l.area_id === s.area_id)))} />
      <Btn type="button" variant="ghost" onClick={() => setScopes(scopes.filter((_, j) => j !== i))}>ลบ</Btn></div>)}
      <Btn type="button" variant="ghost" disabled={!places.plants.length} onClick={() => setScopes([...scopes, { plant_id: places.plants[0].id, area_id: null, line_id: null }])}>เพิ่มขอบเขต</Btn></div></fieldset>
    <div className="flex gap-2"><Btn type="submit" disabled={busy || !name.trim() || !roles.length || (!account && !code.trim())}>บันทึก</Btn><Btn type="button" variant="ghost" onClick={onClose}>ยกเลิก</Btn></div>
  </form></Card>);
}
