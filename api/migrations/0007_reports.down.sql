DROP INDEX downtime_events_wo_idx, restoration_periods_wo_idx, work_orders_repeat_idx;
DELETE FROM role_permissions WHERE permission_code = 'report.read';
DELETE FROM permissions WHERE code = 'report.read';
