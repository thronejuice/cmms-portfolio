DELETE FROM role_permissions WHERE permission_code IN ('breakdown.create', 'breakdown.triage', 'wo.read', 'duty.self');
DELETE FROM permissions WHERE code IN ('breakdown.create', 'breakdown.triage', 'wo.read', 'duty.self');
ALTER TABLE audit_logs DROP COLUMN line_id;
DROP TABLE duty_sessions, notifications, attachments, work_order_requests, work_order_events, restoration_periods, downtime_events, work_orders, number_sequences;
DROP FUNCTION work_order_events_append_only();
