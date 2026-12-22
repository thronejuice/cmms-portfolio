"use client";
import { useRouter } from "next/navigation";
import { use, useEffect, useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Field, inputCls } from "@/components/ui";
import { USERS } from "@/lib/directory";
import { HTTP } from "@/lib/mode";
import { safeNext } from "@/lib/next";
import { ROLE_LABEL } from "@/lib/workflow";

function SignIn({ next }: { next?: string }) {
  const { login, user, ready, stale } = useApp(); const router = useRouter();
  const [code, setCode] = useState(""); const [password, setPassword] = useState(""); const [busy, setBusy] = useState(false); const [error, setError] = useState("");
  useEffect(() => { if (user) router.replace(safeNext(next, window.location.origin)); }, [user, next, router]);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setError("");
    try { await login(code.trim(), password); } catch (x) { setError(x instanceof Error ? x.message : String(x)); setPassword(""); }
    setBusy(false);
  };
  return (
    <form onSubmit={submit} className="space-y-4">
      <Field label="รหัสพนักงาน"><input autoFocus autoComplete="username" autoCapitalize="characters" value={code} onChange={(e) => setCode(e.target.value)} className={inputCls} /></Field>
      <Field label="รหัสผ่าน"><input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} className={inputCls} /></Field>
      {(error || (stale && !ready)) && <p role="alert" className="rounded bg-red-50 p-2 text-sm text-red-800">{error || "เชื่อมต่อระบบไม่ได้"}</p>}
      <Btn type="submit" className="w-full" disabled={busy || !code.trim() || !password}>{busy ? "กำลังเข้าสู่ระบบ…" : "เข้าสู่ระบบ"}</Btn>
      <p className="text-xs text-slate-500">ลืมรหัสผ่าน ติดต่อผู้ดูแลระบบเพื่อขอรหัสชั่วคราว</p>
    </form>);
}

function PickUser() {
  const { login } = useApp(); const router = useRouter();
  return (<>
    <p className="mb-4 rounded bg-amber-50 p-2 text-xs text-amber-900">หน้าจอจำลอง ไม่ต้องใส่รหัสผ่าน — เลือกผู้ใช้ตัวอย่างเพื่อดูมุมมองของแต่ละบทบาท (ข้อมูลทั้งหมดเป็นข้อมูลสมมติ)</p>
    <div className="space-y-2">{USERS.map((u) => (
      <button key={u.id} onClick={() => { login(u.id); router.push("/"); }} className="flex min-h-14 w-full items-center justify-between rounded-lg border border-slate-200 px-4 text-left hover:border-blue-600 hover:bg-blue-50">
        <span><span className="block font-medium">{u.name}</span><span className="text-xs text-slate-500">{ROLE_LABEL[u.role]}</span></span>
        <span className="text-xs text-slate-400">{u.employeeCode}</span></button>))}
    </div></>);
}

export default function Login({ searchParams }: { searchParams: Promise<{ next?: string }> }) {
  const { next } = use(searchParams);
  return (
    <div className="flex min-h-screen items-center justify-center bg-blue-900 p-4">
      <div className="w-full max-w-md rounded-2xl bg-white p-6 shadow-xl">
        <h1 className="text-2xl font-bold text-blue-900">CMMS</h1>
        <p className="mb-4 text-sm text-slate-600">{HTTP ? "ระบบแจ้งซ่อมและซ่อมบำรุง" : "Maintenance Management · Portfolio Demo"}</p>
        {HTTP ? <SignIn next={next} /> : <PickUser />}
      </div>
    </div>
  );
}
