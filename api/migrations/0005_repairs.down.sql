DELETE FROM role_permissions WHERE permission_code = 'acting.manage';
DELETE FROM permissions WHERE code = 'acting.manage';
INSERT INTO permissions (code, name) VALUES ('breakdown.triage', 'คัดกรองใบแจ้งซ่อม');
INSERT INTO role_permissions (role_code, permission_code) VALUES ('supervisor', 'breakdown.triage');
DROP TABLE work_order_comments, work_order_parts, work_logs, work_order_assignments;
ALTER TABLE work_orders DROP CONSTRAINT work_orders_closed_check, DROP CONSTRAINT work_orders_waiting_check,
  DROP COLUMN acknowledged_at, DROP COLUMN arrived_at, DROP COLUMN restored_at, DROP COLUMN closed_at, DROP COLUMN parts_eta, DROP COLUMN production_ready_at,
  DROP COLUMN failure_category_id, DROP COLUMN root_cause_id, DROP COLUMN repair_action_id, DROP COLUMN diagnosis,
  DROP COLUMN breach_reason_id, DROP COLUMN unknown_cause_reason, DROP COLUMN exception_approved_by;
DELETE FROM taxonomy_terms WHERE is_unknown;
ALTER TABLE taxonomy_terms DROP COLUMN is_unknown;
ALTER TABLE work_order_events DROP COLUMN on_behalf_of_id;
ALTER TABLE audit_logs DROP COLUMN on_behalf_of_id;
DROP TABLE acting_assignments;
