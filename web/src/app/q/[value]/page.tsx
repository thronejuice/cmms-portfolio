"use client";
import Link from "next/link";
import { redirect } from "next/navigation";
import { use } from "react";
import { useApp } from "@/components/AppProvider";
import { ASSETS } from "@/lib/directory";

/** Where the QR label on a machine leads. Operators go straight to the report form, others see the machine first. */
export default function Scanned({ params }: { params: Promise<{ value: string }> }) {
  const value = decodeURIComponent(use(params).value); const { user } = useApp();
  const asset = ASSETS.find((a) => (a.qr ?? a.code) === value); const id = asset?.id; const operator = user!.role === "operator";
  if (id) redirect(operator ? `/report?asset=${id}` : `/assets/${id}`);
  return <p className="text-slate-700">ไม่พบเครื่องจาก QR นี้ หรือเครื่องอยู่นอกไลน์ที่คุณดูแล <Link href="/assets" className="text-blue-700 underline">ดูรายการเครื่อง</Link></p>;
}
