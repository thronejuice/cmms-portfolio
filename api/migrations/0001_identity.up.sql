CREATE TABLE plants (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code text NOT NULL UNIQUE, name text NOT NULL, timezone text NOT NULL DEFAULT 'Asia/Bangkok',
  is_active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE areas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), plant_id uuid NOT NULL REFERENCES plants,
  code text NOT NULL, name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (plant_id, code), UNIQUE (id, plant_id));
CREATE TABLE production_lines (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), area_id uuid NOT NULL REFERENCES areas,
  code text NOT NULL, name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (area_id, code), UNIQUE (id, area_id));

CREATE TABLE users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  employee_code text NOT NULL UNIQUE CHECK (employee_code = upper(employee_code)),
  name text NOT NULL, email text, password_hash text NOT NULL,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  must_change_password boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());

CREATE TABLE roles (code text PRIMARY KEY, name text NOT NULL);
CREATE TABLE permissions (code text PRIMARY KEY, name text NOT NULL);
CREATE TABLE role_permissions (role_code text REFERENCES roles, permission_code text REFERENCES permissions, PRIMARY KEY (role_code, permission_code));
CREATE TABLE user_roles (user_id uuid REFERENCES users, role_code text CONSTRAINT user_roles_role_fk REFERENCES roles, PRIMARY KEY (user_id, role_code));

-- What a user may see. A NULL area or line means "all of them" at that level; no row at all means nothing.
-- The composite keys stop a scope from pairing a line with an area it does not belong to.
CREATE TABLE user_scopes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users,
  plant_id uuid NOT NULL CONSTRAINT user_scopes_plant_fk REFERENCES plants, area_id uuid, line_id uuid,
  CHECK (line_id IS NULL OR area_id IS NOT NULL),
  CONSTRAINT user_scopes_area_fk FOREIGN KEY (area_id, plant_id) REFERENCES areas (id, plant_id),
  CONSTRAINT user_scopes_line_fk FOREIGN KEY (line_id, area_id) REFERENCES production_lines (id, area_id),
  UNIQUE NULLS NOT DISTINCT (user_id, plant_id, area_id, line_id));

-- Only the hash of the session token is stored, so a leaked table cannot be used to sign in.
CREATE TABLE sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users,
  token_hash bytea NOT NULL UNIQUE, csrf_token text NOT NULL,
  ip text NOT NULL, user_agent text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL, revoked_at timestamptz);
CREATE INDEX sessions_user_idx ON sessions (user_id) WHERE revoked_at IS NULL;

CREATE TABLE login_attempts (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, employee_code text NOT NULL, ip text NOT NULL,
  succeeded boolean NOT NULL DEFAULT false, at timestamptz NOT NULL DEFAULT clock_timestamp());
CREATE INDEX login_attempts_code_idx ON login_attempts (employee_code, at);
CREATE INDEX login_attempts_ip_idx ON login_attempts (ip, at);

CREATE TABLE audit_logs (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, at timestamptz NOT NULL DEFAULT clock_timestamp(),
  actor_id uuid REFERENCES users, entity_type text NOT NULL, entity_id text NOT NULL, action text NOT NULL,
  before_json jsonb, after_json jsonb, ip text NOT NULL DEFAULT '');
CREATE INDEX audit_logs_at_idx ON audit_logs (at);
CREATE INDEX audit_logs_entity_idx ON audit_logs (entity_type, entity_id);

CREATE FUNCTION audit_logs_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'audit_logs is append-only'; END $$;
CREATE TRIGGER audit_logs_append_only BEFORE UPDATE OR DELETE ON audit_logs FOR EACH ROW EXECUTE FUNCTION audit_logs_append_only();
