"use client";
import { CHOICE_KINDS, ChoiceAdmin } from "@/components/ChoiceAdmin";
import { Card, PageHeader } from "@/components/ui";
import { HTTP } from "@/lib/mode";
import { FAILURE_CATEGORIES, REPAIR_ACTIONS, ROOT_CAUSES, SLA_BREACH_REASONS } from "@/mock/data";
const DEMO = [FAILURE_CATEGORIES, ROOT_CAUSES, REPAIR_ACTIONS, SLA_BREACH_REASONS];
export default function Choices() { return HTTP ? <ChoiceAdmin /> : (<><PageHeader title="ตัวเลือกความเสีย" sub="รายการที่ช่างและหัวหน้าเลือกในใบงาน · demo ดูได้อย่างเดียว" />
  <div className="grid items-start gap-4 sm:grid-cols-2">{CHOICE_KINDS.map(([kind, title], i) => <Card key={kind} title={title}><ul className="list-inside list-disc text-sm">{DEMO[i].map((x) => <li key={x}>{x}</li>)}</ul></Card>)}</div></>); }
