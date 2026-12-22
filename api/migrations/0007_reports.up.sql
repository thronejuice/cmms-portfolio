INSERT INTO permissions (code, name) VALUES ('report.read', 'ดูรายงานและ KPI');
INSERT INTO role_permissions (role_code, permission_code) SELECT code, 'report.read' FROM roles WHERE code IN ('supervisor', 'manager', 'prod_supervisor', 'admin', 'viewer');

-- The keys from 0004 only cover periods that still run.
CREATE INDEX downtime_events_wo_idx ON downtime_events (wo_id);
CREATE INDEX restoration_periods_wo_idx ON restoration_periods (wo_id);
-- For finding the earlier job when a machine fails the same way again.
CREATE INDEX work_orders_repeat_idx ON work_orders (asset_id, failure_category_id, closed_at) WHERE status = 'Closed';
