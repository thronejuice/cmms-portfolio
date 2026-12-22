"use client";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useApp } from "@/components/AppProvider";
import { Btn, Card, Field, PageHeader, inputCls } from "@/components/ui";
import { changePassword } from "@/lib/http";
import { HTTP } from "@/lib/mode";

const MIN = 10;
export default function Password() {
  const { db, refresh, logout } = useApp(); const router = useRouter(); const first = db.me?.mustChangePassword;
  const [current, setCurrent] = useState(""); const [next, setNext] = useState(""); const [again, setAgain] = useState(""); const [error, setError] = useState(""); const [busy, setBusy] = useState(false); const [done, setDone] = useState(false);
  if (!HTTP) return <p className="text-slate-600">Demo ไม่ใช้รหัสผ่าน</p>;
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); if (next !== again) return setError("รหัสผ่านใหม่สองช่องไม่ตรงกัน");
    setBusy(true); setError("");
    try { await changePassword(current, next); setDone(true); setCurrent(""); setNext(""); setAgain(""); await refresh(); if (first) router.replace("/"); } catch (x) { setError(x instanceof Error ? x.message : String(x)); }
    setBusy(false);
  };
  return (<><PageHeader title={first ? "ตั้งรหัสผ่านของคุณ" : "เปลี่ยนรหัสผ่าน"} sub={first ? "รหัสที่ได้รับเป็นรหัสชั่วคราว ต้องเปลี่ยนก่อนใช้งาน" : "เครื่องอื่นที่เข้าสู่ระบบไว้จะถูกออกจากระบบ"} />
    <Card className="max-w-md"><form onSubmit={submit} className="space-y-4">
      <input type="text" autoComplete="username" value={db.me?.user.employeeCode ?? ""} readOnly hidden />
      <Field label={first ? "รหัสชั่วคราว" : "รหัสผ่านปัจจุบัน"}><input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} className={inputCls} /></Field>
      <Field label="รหัสผ่านใหม่" hint={`อย่างน้อย ${MIN} ตัวอักษร`}><input type="password" autoComplete="new-password" minLength={MIN} maxLength={128} value={next} onChange={(e) => setNext(e.target.value)} className={inputCls} /></Field>
      <Field label="รหัสผ่านใหม่อีกครั้ง"><input type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} className={inputCls} /></Field>
      {error && <p role="alert" className="rounded bg-red-50 p-2 text-sm text-red-800">{error}</p>}
      {done && <p role="status" className="rounded bg-green-50 p-2 text-sm text-green-800">เปลี่ยนรหัสผ่านแล้ว</p>}
      <div className="flex gap-2"><Btn type="submit" disabled={busy || !current || next.length < MIN || !again}>เปลี่ยนรหัสผ่าน</Btn>{first && <Btn type="button" variant="ghost" onClick={() => logout()}>ออก</Btn>}</div>
    </form></Card></>);
}
