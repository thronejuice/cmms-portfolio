-- Each later phase adds its own permissions in its own migration.
INSERT INTO roles (code, name) VALUES
  ('operator', 'พนักงานผลิต'), ('technician', 'ช่างซ่อมบำรุง'), ('supervisor', 'หัวหน้าบำรุง'), ('manager', 'ผู้จัดการบำรุง'),
  ('prod_supervisor', 'หัวหน้าฝ่ายผลิต'), ('admin', 'ผู้ดูแลระบบ'), ('viewer', 'ผู้ตรวจสอบ');
INSERT INTO permissions (code, name) VALUES
  ('org.read', 'ดูโรงงานและไลน์ในขอบเขตของตน'), ('user.admin', 'จัดการผู้ใช้และสิทธิ์'), ('audit.read', 'ดู audit log');
INSERT INTO role_permissions (role_code, permission_code) SELECT code, 'org.read' FROM roles;
INSERT INTO role_permissions (role_code, permission_code) VALUES ('admin', 'user.admin'), ('admin', 'audit.read'), ('manager', 'audit.read'), ('viewer', 'audit.read');
