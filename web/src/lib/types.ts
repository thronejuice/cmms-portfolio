import type { SlaMeter } from "./sla";
import type { Scope } from "./directory";

export type Role = "operator" | "technician" | "supervisor" | "manager" | "prod_supervisor" | "admin" | "viewer";
export type Priority = "P1" | "P2" | "P3" | "P4";
export type WoType = "BM" | "PM" | "Corrective" | "Inspection";
export type WoStatus =
  | "Submitted" | "UnderTriage" | "Rejected" | "Cancelled" | "Duplicate" | "Assigned" | "Acknowledged" | "OnSite"
  | "Diagnosing" | "Repairing" | "WaitingParts" | "WaitingProduction" | "Testing"
  | "Restored" | "Closed" | "Reopened";
export type MachineCondition = "stopped" | "abnormal" | "degraded";

export interface User {
  id: string; name: string; role: Role; employeeCode: string; team?: string;
  /** From the API: where a technician works. */
  scopes?: Scope[];
}
export interface Asset {
  id: string; code: string; name: string; line: string; area: string; criticality: "A" | "B" | "C";
  manufacturer: string; model: string; installed: string;
  /** From the API: its place, the text of its QR label, and whether it was taken out of use. */
  at?: { plant_id: string; area_id: string; line_id: string }; qr?: string; retired?: boolean;
}
/** A closed or still-running time interval. No `end` means it is still running. */
export interface Period { start: string; end?: string }
export interface WoEvent { at: string; status: WoStatus; actor: string; onBehalfOf?: string; note?: string }
export interface WorkLog { id: string; user: string; activity: string; start: string; end: string }
export type AttachmentKind = "before" | "after" | "other";
export interface Attachment { id: string; name: string; kind: AttachmentKind; dataUrl: string; by: string; at: string }
export interface Comment { id: string; by: string; at: string; text: string }
export interface PartUsed { code: string; name: string; qty: number; unit: string }

export interface WorkOrder {
  id: string; no: string; type: WoType; assetId: string; title: string; symptom: string;
  priority: Priority; status: WoStatus; reporter: string; lead?: string; members: string[];
  reportedAt: string; detectedAt?: string; acknowledgedAt?: string; arrivedAt?: string; restoredAt?: string; closedAt?: string;
  /** Supervisor has reviewed this report. Self-accepted urgent jobs are triaged after the fact. */
  triagedAt?: string;
  /** Real machine stoppages only. A running machine has none until it actually stops. */
  downtimes: Period[];
  /** What the Restoration SLA counts. A reopen adds a period, so healthy running time is never counted. */
  restoration: Period[];
  machineCondition: MachineCondition; safetyRisk: boolean; impactNote?: string; affectedQty?: number;
  failureCategory?: string; rootCause?: string; repairAction?: string; diagnosis?: string;
  unknownCauseReason?: string; exceptionApprovedBy?: string;
  duplicateOf?: string; previousId?: string; breachReason?: string;
  /** Reporter asked to withdraw this report; the supervisor decides. */
  cancelRequest?: { by: string; at: string; reason: string };
  /** A technician needs another pair of hands, or wants to pass the job on. The supervisor answers by assigning. */
  help?: { by: string; at: string; kind: "help" | "handover"; reason: string };
  /** When the parts are expected. Only while waiting for parts. */
  partsEta?: string;
  /** Production has released the machine. Only while waiting for production. */
  productionReadyAt?: string;
  comments: Comment[];
  events: WoEvent[]; parts: PartUsed[]; workLogs: WorkLog[]; attachments: Attachment[];
  /** From the API, which measures the SLA itself. The demo computes it from the periods above. */
  sla?: SlaMeter[]; breachTo?: "supervisor" | "manager";
  /** From the API: everyone who worked on the job, earlier and later jobs like it, and the number behind each linked id. */
  workers?: string[]; repeatOfId?: string; duplicates?: string[]; nos?: Record<string, string>;
  /** From the API: a technician asked production to stop the Restoration clock while the machine is not released. */
  pauseRequest?: { by: string; at: string; reason: string };
  pauses?: { start: string; end?: string; reason: string; approvedBy: string }[];
  /** A row of a list, without the timeline, records and photos. */
  partial?: boolean;
}

export interface SlaConfig { priority: Priority; label: string; response: number; arrival: number; restoration: number; warn: number; escalate: number }

/** `deputy` may act with the role of `principal` between from and to. */
export interface Acting { id: string; principal: string; deputy: string; from: string; to: string; createdBy: string; cancelledAt?: string }
export interface Notification { id: string; at: string; to: string; title: string; body: string; woId: string; level: "info" | "warning" | "critical"; readAt?: string }
export interface AuditEntry { id: string; at: string; actor: string; onBehalfOf?: string; entity: string; action: string; before?: string; after?: string; reason?: string }

export interface Db {
  workOrders: WorkOrder[]; onDuty: string[]; actings: Acting[]; notifications: Notification[]; audit: AuditEntry[];
  /** SLA alerts already sent, so a level is never sent twice. */
  slaSent: string[];
  /** Last demo time seen, so the demo clock never runs backwards after a reload. */
  clock: string; seq: number;
  /** From the API: who is signed in and what they may do. */
  me?: Me;
  /** From the API: the job that was asked for in full, also when it was not found. */
  opened?: string;
}

/** A role somebody holds on some lines, for themselves or for a person who is away. */
export interface Grant { role: Role; scopes: Scope[]; onBehalfOf?: string }
export interface Me { user: User; permissions: string[]; grants: Grant[]; mustChangePassword: boolean; unread: number }
