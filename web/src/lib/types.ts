export type Role = "operator" | "technician" | "supervisor" | "manager" | "prod_supervisor" | "admin" | "viewer";
export type Priority = "P1" | "P2" | "P3" | "P4";
export type WoType = "BM" | "PM" | "Corrective" | "Inspection";
export type WoStatus =
  | "Submitted" | "UnderTriage" | "Rejected" | "Cancelled" | "Duplicate" | "Assigned" | "Acknowledged" | "OnSite"
  | "Diagnosing" | "Repairing" | "WaitingParts" | "WaitingProduction" | "Testing"
  | "Restored" | "Closed" | "Reopened";
export type MachineCondition = "stopped" | "abnormal" | "degraded";

export interface User { id: string; name: string; role: Role; employeeCode: string; team?: string }
export interface Asset {
  id: string; code: string; name: string; line: string; area: string; criticality: "A" | "B" | "C";
  manufacturer: string; model: string; installed: string;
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
}
