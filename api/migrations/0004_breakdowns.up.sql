CREATE TABLE number_sequences (kind text, period text, last_value int NOT NULL, PRIMARY KEY (kind, period));

CREATE TABLE work_orders (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_no text NOT NULL UNIQUE,
  type text NOT NULL DEFAULT 'BM' CHECK (type IN ('BM', 'PM', 'Corrective', 'Inspection')),
  asset_id uuid NOT NULL REFERENCES assets, symptom text NOT NULL,
  priority text NOT NULL CHECK (priority IN ('P1', 'P2', 'P3', 'P4')),
  status text NOT NULL DEFAULT 'Submitted' CHECK (status IN ('Submitted', 'UnderTriage', 'Rejected', 'Cancelled', 'Duplicate', 'Assigned', 'Acknowledged', 'OnSite',
    'Diagnosing', 'Repairing', 'WaitingParts', 'WaitingProduction', 'Testing', 'Restored', 'Closed', 'Reopened')),
  reporter_id uuid NOT NULL REFERENCES users, idempotency_key uuid,
  machine_condition text NOT NULL CHECK (machine_condition IN ('stopped', 'abnormal', 'degraded')), safety_risk boolean NOT NULL,
  impact_note text, affected_qty int CHECK (affected_qty >= 0),
  detected_at timestamptz NOT NULL, reported_at timestamptz NOT NULL, triaged_at timestamptz,
  -- The SLA agreed when the job was opened. Versions are immutable, so pointing at one is as good as a copy.
  sla_version_id uuid NOT NULL REFERENCES sla_versions,
  duplicate_of_id uuid REFERENCES work_orders, previous_id uuid REFERENCES work_orders,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (reporter_id, idempotency_key), CHECK (detected_at <= reported_at),
  CHECK ((status = 'Duplicate') = (duplicate_of_id IS NOT NULL)), CHECK (duplicate_of_id <> id));
CREATE INDEX work_orders_status_idx ON work_orders (status, priority);
CREATE INDEX work_orders_asset_idx ON work_orders (asset_id, reported_at);
CREATE INDEX work_orders_reported_idx ON work_orders (reported_at);

-- Real stoppages only. No end means the machine is still down.
CREATE TABLE downtime_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders,
  started_at timestamptz NOT NULL, ended_at timestamptz CHECK (ended_at >= started_at));
CREATE UNIQUE INDEX downtime_events_open_key ON downtime_events (wo_id) WHERE ended_at IS NULL;
-- What the restoration SLA counts. It also runs for a machine that is faulty but still producing.
CREATE TABLE restoration_periods (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders,
  started_at timestamptz NOT NULL, ended_at timestamptz CHECK (ended_at >= started_at));
CREATE UNIQUE INDEX restoration_periods_open_key ON restoration_periods (wo_id) WHERE ended_at IS NULL;

CREATE TABLE work_order_events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, wo_id uuid NOT NULL REFERENCES work_orders,
  at timestamptz NOT NULL DEFAULT clock_timestamp(), status text NOT NULL, actor_id uuid NOT NULL REFERENCES users, note text);
CREATE INDEX work_order_events_wo_idx ON work_order_events (wo_id, id);
CREATE FUNCTION work_order_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'work_order_events is append-only'; END $$;
CREATE TRIGGER work_order_events_append_only BEFORE UPDATE OR DELETE ON work_order_events FOR EACH ROW EXECUTE FUNCTION work_order_events_append_only();

CREATE TABLE work_order_requests (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders,
  kind text NOT NULL CHECK (kind IN ('cancel', 'help', 'handover')), requested_by uuid NOT NULL REFERENCES users, reason text NOT NULL,
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'declined', 'withdrawn')),
  created_at timestamptz NOT NULL DEFAULT now(), resolved_by uuid REFERENCES users, resolved_at timestamptz);
CREATE UNIQUE INDEX work_order_requests_open_key ON work_order_requests (wo_id, (kind = 'cancel')) WHERE status = 'open';

CREATE TABLE attachments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders,
  kind text NOT NULL CHECK (kind IN ('before', 'after', 'other')), name text NOT NULL, mime text NOT NULL, size int NOT NULL,
  sha256 bytea NOT NULL, storage_key text NOT NULL UNIQUE, uploaded_by uuid NOT NULL REFERENCES users, created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (wo_id, sha256));

CREATE TABLE notifications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users, wo_id uuid NOT NULL REFERENCES work_orders,
  title text NOT NULL, body text NOT NULL, level text NOT NULL CHECK (level IN ('info', 'warning', 'critical')),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(), read_at timestamptz);
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

CREATE TABLE duty_sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users,
  started_at timestamptz NOT NULL DEFAULT now(), ended_at timestamptz);
CREATE UNIQUE INDEX duty_sessions_open_key ON duty_sessions (user_id) WHERE ended_at IS NULL;

-- Entries about one line are shown only to people who may see that line.
ALTER TABLE audit_logs ADD COLUMN line_id uuid REFERENCES production_lines;

INSERT INTO permissions (code, name) VALUES
  ('breakdown.create', 'แจ้งซ่อม'), ('breakdown.triage', 'คัดกรองใบแจ้งซ่อม'), ('wo.read', 'ดูใบงานในขอบเขตของตน'), ('duty.self', 'เข้าและออกกะ');
INSERT INTO role_permissions (role_code, permission_code) SELECT code, 'wo.read' FROM roles;
INSERT INTO role_permissions (role_code, permission_code) SELECT code, 'breakdown.create' FROM roles WHERE code <> 'viewer';
INSERT INTO role_permissions (role_code, permission_code) VALUES ('supervisor', 'breakdown.triage'), ('technician', 'duty.self');
