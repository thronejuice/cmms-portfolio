import { Card, PageHeader, Table } from "@/components/ui";
import { USERS } from "@/lib/directory";
import { UserAdmin } from "@/components/UserAdmin";
import { HTTP } from "@/lib/mode";
import { ROLE_LABEL } from "@/lib/workflow";
export default function Users() { return HTTP ? <UserAdmin /> : (<><PageHeader title="ผู้ใช้ / บทบาท" sub="RBAC ตามขอบเขต plant · area · line (ชื่อทั้งหมดสมมติ)" /><Card><Table head={["รหัส", "ชื่อ", "บทบาท", "ทีม"]} rows={USERS.map((u) => [u.employeeCode, u.name, ROLE_LABEL[u.role], u.team ?? "—"])} /></Card></>); }
