-- Lists are read newest first, one page at a time. With the machine and status in the index, skipped rows are never read.
CREATE INDEX work_orders_list_idx ON work_orders (reported_at DESC, id DESC) INCLUDE (asset_id, status);
DROP INDEX work_orders_reported_idx;
