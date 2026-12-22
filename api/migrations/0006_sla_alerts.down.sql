DROP INDEX login_attempts_at_idx;
DELETE FROM work_order_requests WHERE kind = 'sla_pause';
DROP INDEX work_order_requests_open_key;
CREATE UNIQUE INDEX work_order_requests_open_key ON work_order_requests (wo_id, (kind = 'cancel')) WHERE status = 'open';
ALTER TABLE work_order_requests DROP CONSTRAINT work_order_requests_kind_check,
  ADD CONSTRAINT work_order_requests_kind_check CHECK (kind IN ('cancel', 'help', 'handover'));
DROP TABLE sla_pauses, sla_alerts;
