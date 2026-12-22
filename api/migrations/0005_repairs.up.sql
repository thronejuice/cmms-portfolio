-- A supervisor or manager who is away hands their role to a deputy for a while. A deputy cannot pass it on.
CREATE TABLE acting_assignments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), principal_id uuid NOT NULL REFERENCES users, deputy_id uuid NOT NULL REFERENCES users,
  starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, created_by uuid NOT NULL REFERENCES users,
  created_at timestamptz NOT NULL DEFAULT now(), cancelled_at timestamptz,
  CHECK (principal_id <> deputy_id), CHECK (starts_at < ends_at));
CREATE INDEX acting_assignments_deputy_idx ON acting_assignments (deputy_id, ends_at);
CREATE INDEX acting_assignments_principal_idx ON acting_assignments (principal_id, ends_at);
ALTER TABLE audit_logs ADD COLUMN on_behalf_of_id uuid REFERENCES users;
ALTER TABLE work_order_events ADD COLUMN on_behalf_of_id uuid REFERENCES users;

-- Closing a job with this cause needs a reason, or a manager's approval for P1 and P2.
ALTER TABLE taxonomy_terms ADD COLUMN is_unknown boolean NOT NULL DEFAULT false CHECK (NOT is_unknown OR kind = 'root_cause');
CREATE UNIQUE INDEX taxonomy_terms_unknown_key ON taxonomy_terms (is_unknown) WHERE is_unknown;
INSERT INTO taxonomy_terms (kind, name, sort_order, is_unknown) VALUES ('root_cause', 'ไม่ทราบสาเหตุ', 100, true)
  ON CONFLICT (kind, lower(name)) DO UPDATE SET is_unknown = true;

ALTER TABLE work_orders
  ADD COLUMN acknowledged_at timestamptz, ADD COLUMN arrived_at timestamptz, ADD COLUMN restored_at timestamptz, ADD COLUMN closed_at timestamptz,
  ADD COLUMN parts_eta timestamptz, ADD COLUMN production_ready_at timestamptz,
  ADD COLUMN failure_category_id uuid REFERENCES taxonomy_terms, ADD COLUMN root_cause_id uuid REFERENCES taxonomy_terms,
  ADD COLUMN repair_action_id uuid REFERENCES taxonomy_terms, ADD COLUMN diagnosis text,
  ADD COLUMN breach_reason_id uuid REFERENCES taxonomy_terms, ADD COLUMN unknown_cause_reason text, ADD COLUMN exception_approved_by uuid REFERENCES users,
  ADD CONSTRAINT work_orders_closed_check CHECK ((status = 'Closed') = (closed_at IS NOT NULL)),
  ADD CONSTRAINT work_orders_waiting_check CHECK ((parts_eta IS NULL OR status = 'WaitingParts') AND (production_ready_at IS NULL OR status = 'WaitingProduction'));

CREATE TABLE work_order_assignments (
  wo_id uuid REFERENCES work_orders, user_id uuid REFERENCES users, role text NOT NULL CHECK (role IN ('lead', 'member')), PRIMARY KEY (wo_id, user_id));
CREATE UNIQUE INDEX work_order_assignments_lead_key ON work_order_assignments (wo_id) WHERE role = 'lead';
CREATE INDEX work_order_assignments_user_idx ON work_order_assignments (user_id);

CREATE TABLE work_logs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders, user_id uuid NOT NULL REFERENCES users,
  activity text NOT NULL, started_at timestamptz NOT NULL, ended_at timestamptz NOT NULL,
  created_by uuid NOT NULL REFERENCES users, created_at timestamptz NOT NULL DEFAULT now(), CHECK (started_at < ended_at));
CREATE INDEX work_logs_wo_idx ON work_logs (wo_id);
CREATE TABLE work_order_parts (
  wo_id uuid REFERENCES work_orders, code text, name text NOT NULL, unit text NOT NULL, qty numeric(12, 3) NOT NULL CHECK (qty > 0), PRIMARY KEY (wo_id, code));
CREATE TABLE work_order_comments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders, user_id uuid NOT NULL REFERENCES users,
  body text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp());
CREATE INDEX work_order_comments_wo_idx ON work_order_comments (wo_id, created_at);

-- Who may do what to a job now depends on the job, its crew and acting roles, so the service decides and not a permission.
DELETE FROM role_permissions WHERE permission_code = 'breakdown.triage';
DELETE FROM permissions WHERE code = 'breakdown.triage';
INSERT INTO permissions (code, name) VALUES ('acting.manage', 'ตั้งผู้รักษาการ');
INSERT INTO role_permissions (role_code, permission_code) SELECT code, 'acting.manage' FROM roles WHERE code IN ('supervisor', 'manager', 'prod_supervisor', 'admin');

-- A job that never became a repair has no running clocks.
UPDATE downtime_events d SET ended_at = greatest(w.updated_at, d.started_at) FROM work_orders w WHERE w.id = d.wo_id AND d.ended_at IS NULL AND w.status IN ('Rejected', 'Cancelled', 'Duplicate');
UPDATE restoration_periods r SET ended_at = greatest(w.updated_at, r.started_at) FROM work_orders w WHERE w.id = r.wo_id AND r.ended_at IS NULL AND w.status IN ('Rejected', 'Cancelled', 'Duplicate');
