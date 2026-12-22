CREATE TABLE assets (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  -- Printed on the machine, so neither changes when the machine moves to another line.
  asset_code text NOT NULL UNIQUE, qr_value text NOT NULL UNIQUE,
  name text NOT NULL, line_id uuid NOT NULL REFERENCES production_lines,
  criticality text NOT NULL CHECK (criticality IN ('A', 'B', 'C')),
  manufacturer text NOT NULL DEFAULT '', model text NOT NULL DEFAULT '', serial_no text NOT NULL DEFAULT '', installed_on date,
  is_active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX assets_line_idx ON assets (line_id);
CREATE TABLE asset_sequences (line_id uuid PRIMARY KEY REFERENCES production_lines, last_value int NOT NULL);

-- The fixed choices people pick from when recording a repair or explaining a missed SLA.
CREATE TABLE taxonomy_terms (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind text NOT NULL CHECK (kind IN ('failure_category', 'root_cause', 'repair_action', 'sla_breach_reason')),
  name text NOT NULL, sort_order int NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, kind));
CREATE UNIQUE INDEX taxonomy_terms_name_key ON taxonomy_terms (kind, lower(name));

-- A version is one complete table of P1–P4 and is never edited, only followed by a newer one.
-- A plant without a version of its own uses the versions with no plant.
CREATE TABLE sla_versions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), plant_id uuid REFERENCES plants,
  effective_from timestamptz NOT NULL DEFAULT clock_timestamp(),
  created_by uuid REFERENCES users, created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (plant_id, effective_from));
CREATE TABLE sla_targets (
  version_id uuid REFERENCES sla_versions ON DELETE CASCADE, priority text CHECK (priority IN ('P1', 'P2', 'P3', 'P4')),
  response_minutes int NOT NULL CHECK (response_minutes > 0), arrival_minutes int NOT NULL, restoration_minutes int NOT NULL,
  warning_percent int NOT NULL CHECK (warning_percent > 0), escalation_percent int NOT NULL CHECK (escalation_percent < 100),
  breach_role text NOT NULL REFERENCES roles CHECK (breach_role IN ('supervisor', 'manager')),
  PRIMARY KEY (version_id, priority),
  CHECK (response_minutes <= arrival_minutes AND arrival_minutes <= restoration_minutes), CHECK (warning_percent < escalation_percent));
CREATE FUNCTION sla_is_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'an SLA version cannot be edited'; END $$;
CREATE TRIGGER sla_versions_immutable BEFORE UPDATE ON sla_versions FOR EACH ROW EXECUTE FUNCTION sla_is_immutable();
CREATE TRIGGER sla_targets_immutable BEFORE UPDATE ON sla_targets FOR EACH ROW EXECUTE FUNCTION sla_is_immutable();

INSERT INTO taxonomy_terms (kind, name, sort_order)
SELECT kind, name, ord FROM (VALUES
  ('failure_category', ARRAY['Mechanical', 'Electrical', 'Pneumatic', 'Hydraulic', 'Control/PLC', 'Sensor', 'Software', 'Utility', 'Other']),
  ('root_cause', ARRAY['Wear', 'Lubrication', 'Misalignment', 'Overload', 'Contamination', 'Operator error', 'Electrical fault', 'Sensor drift', 'Design issue']),
  ('repair_action', ARRAY['Replace', 'Adjust', 'Clean', 'Lubricate', 'Weld', 'Reprogram', 'Reset', 'Inspect', 'Other']),
  ('sla_breach_reason', ARRAY['รออะไหล่', 'รอผู้เชี่ยวชาญ', 'รอผู้รับเหมา', 'รอฝ่ายผลิตปล่อยเครื่อง', 'อื่น ๆ'])
) AS t (kind, names), unnest(names) WITH ORDINALITY AS n (name, ord);

-- Proposed starting values, to be confirmed by the people on site.
WITH v AS (INSERT INTO sla_versions (effective_from) VALUES ('2000-01-01Z') RETURNING id)
INSERT INTO sla_targets SELECT v.id, t.* FROM v, (VALUES
  ('P1', 5, 10, 60, 50, 80, 'manager'), ('P2', 10, 20, 120, 50, 80, 'manager'),
  ('P3', 30, 60, 240, 50, 80, 'supervisor'), ('P4', 120, 240, 480, 50, 80, 'supervisor')) AS t;

INSERT INTO permissions (code, name) VALUES
  ('master.write', 'จัดการผังโรงงาน เครื่องจักร และรายการตัวเลือก'), ('sla.read', 'ดูการตั้งค่า SLA'), ('sla.write', 'แก้การตั้งค่า SLA');
INSERT INTO role_permissions (role_code, permission_code) VALUES
  ('admin', 'master.write'), ('admin', 'sla.write'), ('admin', 'sla.read'), ('manager', 'sla.read'), ('supervisor', 'sla.read');
