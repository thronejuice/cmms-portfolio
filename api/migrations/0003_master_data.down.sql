DELETE FROM role_permissions WHERE permission_code IN ('master.write', 'sla.read', 'sla.write');
DELETE FROM permissions WHERE code IN ('master.write', 'sla.read', 'sla.write');
DROP TABLE sla_targets, sla_versions, taxonomy_terms, asset_sequences, assets;
DROP FUNCTION sla_is_immutable();
