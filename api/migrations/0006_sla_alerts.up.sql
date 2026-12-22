-- Each alert goes out once per clock, level and priority, whichever instance of the API gets there first.
CREATE TABLE sla_alerts (
  wo_id uuid REFERENCES work_orders, metric text CHECK (metric IN ('response', 'arrival', 'restoration')),
  priority text, level text CHECK (level IN ('warning', 'escalated', 'breached')),
  sent_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (wo_id, metric, priority, level));

-- Time that does not count towards restoration, because production agreed that it was holding the machine.
CREATE TABLE sla_pauses (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), wo_id uuid NOT NULL REFERENCES work_orders,
  started_at timestamptz NOT NULL, ended_at timestamptz CHECK (ended_at >= started_at),
  reason text NOT NULL, requested_by uuid NOT NULL REFERENCES users, approved_by uuid NOT NULL REFERENCES users, CHECK (requested_by <> approved_by));
CREATE UNIQUE INDEX sla_pauses_open_key ON sla_pauses (wo_id) WHERE ended_at IS NULL;
CREATE INDEX sla_pauses_wo_idx ON sla_pauses (wo_id);

ALTER TABLE work_order_requests DROP CONSTRAINT work_order_requests_kind_check,
  ADD CONSTRAINT work_order_requests_kind_check CHECK (kind IN ('cancel', 'help', 'handover', 'sla_pause'));
DROP INDEX work_order_requests_open_key;
CREATE UNIQUE INDEX work_order_requests_open_key ON work_order_requests (wo_id, (CASE WHEN kind = 'handover' THEN 'help' ELSE kind END)) WHERE status = 'open';

-- For the hourly clean-up.
CREATE INDEX login_attempts_at_idx ON login_attempts (at);
