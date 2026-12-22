import { expect, press, signIn, signedIn, test } from "./helpers";

test("sign-in: a wrong password, a link that waits, and signing out", async ({ page }) => {
  await page.goto("/analytics"); await expect(page).toHaveURL(/\/login\?next=%2Fanalytics$/);
  await signIn(page, "Q5001", "not-the-password"); await expect(page.locator("p[role=alert]")).toBeVisible();
  await signIn(page, "Q5001"); await expect(page.getByRole("heading", { name: "รายงาน / KPI" })).toBeVisible();
  await expect(page).toHaveURL(/\/analytics$/);
  await page.getByRole("button", { name: /ออก/ }).click(); await expect(page).toHaveURL(/\/login/);
  await page.goto("/work-orders"); await expect(page).toHaveURL(/\/login/);
});

test("nobody is sent to another site after signing in", async ({ page }) => {
  await page.goto("/login?next=//example.com/x"); await signIn(page, "Q5001"); await signedIn(page); expect(new URL(page.url()).pathname).toBe("/");
});

test("each role gets its own pages, and the demo tools are gone", async ({ as }) => {
  const operator = await as("E1001"); await signedIn(operator);
  await expect(operator.getByRole("link", { name: "Audit" })).toHaveCount(0); await expect(operator.getByText("+15 นาที")).toHaveCount(0); await expect(operator.locator("#who")).toHaveCount(0);
  for (const path of ["/analytics", "/users", "/audit", "/parts", "/pm"]) { await operator.goto(path); await expect(operator.getByText(/ไม่มีสิทธิ์|ไม่ได้เปิด/)).toBeVisible(); }
  const viewer = await as("Q5001"); await signedIn(viewer); await viewer.goto("/audit"); await expect(viewer.getByRole("cell", { name: "login", exact: true }).first()).toBeVisible();
  await viewer.goto("/report"); await expect(viewer.getByText(/ไม่มีสิทธิ์/)).toBeVisible();
});

test("a new person signs in with a temporary password and must replace it", async ({ as, page }) => {
  const admin = await as("A0001"); await signedIn(admin); await admin.goto("/users"); const code = `T${Date.now() % 1e8}`;
  await press(admin, "เพิ่มผู้ใช้"); await admin.getByLabel("รหัสพนักงาน").fill(code); await admin.getByLabel("ชื่อ", { exact: true }).fill("ทดสอบ ระบบ"); await admin.getByLabel("ช่าง", { exact: false }).first().check(); await press(admin, "บันทึก");
  const temporary = await admin.locator("p.font-mono").innerText();
  await page.goto("/login"); await signIn(page, code, temporary); await expect(page.getByRole("heading", { name: "ตั้งรหัสผ่านของคุณ" })).toBeVisible();
  await page.goto("/work-orders"); await expect(page.getByRole("heading", { name: "ตั้งรหัสผ่านของคุณ" })).toBeVisible();
  await page.getByLabel("รหัสชั่วคราว").fill(temporary); await page.getByLabel("รหัสผ่านใหม่", { exact: false }).first().fill("a-new-password"); await page.getByLabel("รหัสผ่านใหม่อีกครั้ง").fill("a-new-password"); await press(page, "เปลี่ยนรหัสผ่าน"); await signedIn(page);
  // Switched off, the account stops working at once.
  await admin.getByLabel("ค้นหาผู้ใช้").fill(code); await expect(admin.getByRole("row")).toHaveCount(2); await press(admin, "ปิดใช้งาน"); await expect(admin.getByRole("button", { name: "เปิดใช้งาน" })).toBeVisible();
  await page.reload(); await expect(page).toHaveURL(/\/login/);
});

test("the QR label of a machine opens its report form", async ({ as }) => {
  const boss = await as("M3001"); await signedIn(boss); await boss.goto("/assets"); await boss.locator("tbody a").first().click(); await expect(boss.locator("figure svg")).toBeVisible();
  const id = new URL(boss.url()).pathname.split("/").pop()!;
  const asset = await (await boss.request.get(`/api/v1/assets/${id}`)).json();
  const operator = await as("E1001"); await signedIn(operator); await operator.goto(`/q/${asset.qr_value}`);
  await expect(operator).toHaveURL(new RegExp(`/report\\?asset=${id}`)); await expect(operator.getByRole("combobox", { name: "เครื่องจักร *" })).toHaveValue(id);
  await operator.goto("/q/unknown"); await expect(operator.getByText("ไม่พบเครื่องจาก QR นี้")).toBeVisible();
});

test("reports, SLA and acting supervisors", async ({ as }) => {
  const manager = await as("M4001"); await signedIn(manager); await manager.goto("/analytics");
  for (const kind of ["XLSX", "PDF", "CSV"]) { const file = manager.waitForEvent("download"); await manager.getByRole("link", { name: kind, exact: true }).click(); expect((await file).suggestedFilename()).toContain(kind.toLowerCase()); }
  await manager.goto("/settings/sla"); await expect(manager.getByRole("cell", { name: "P1" })).toBeVisible();
  await manager.goto("/delegations"); await manager.locator("select").last().selectOption({ index: 1 }); await press(manager, "บันทึก"); await expect(manager.getByRole("cell", { name: "มีผลอยู่" }).first()).toBeVisible();
  await manager.getByRole("button", { name: "ยกเลิก", exact: true }).first().click(); await expect(manager.getByRole("cell", { name: "ยกเลิกแล้ว" }).first()).toBeVisible();
});

test("the back button after signing out leads to sign-in, not to an empty page", async ({ page }) => {
  await page.goto("/login"); await signIn(page, "Q5001"); await signedIn(page); await page.goto("/work-orders?x=1"); await expect(page.getByRole("heading", { name: /ใบสั่งงาน/ })).toBeVisible();
  await page.getByRole("button", { name: /ออก/ }).click(); await expect(page).toHaveURL(/\/login\?next=%2Fwork-orders%3Fx%3D1$/); await expect(page.getByLabel("รหัสพนักงาน")).toBeVisible();
  await page.goBack(); await expect(page).toHaveURL(/\/login/); await expect(page.getByLabel("รหัสพนักงาน")).toBeVisible();
});

test("a draft report comes back, but not over a machine that a link chose", async ({ as }) => {
  const operator = await as("E1001"); await signedIn(operator); await operator.goto("/report");
  const machine = operator.getByRole("combobox", { name: "เครื่องจักร *" }); const symptom = operator.getByLabel("อาการ *");
  await machine.selectOption({ index: 1 }); const id = await machine.inputValue(); await symptom.fill("ร่างทดสอบ"); await press(operator, "บันทึกร่าง");
  await operator.reload(); await expect(machine).toHaveValue(id); await expect(symptom).toHaveValue("ร่างทดสอบ");
  await operator.goto(`/report?asset=${id}`); await expect(machine).toHaveValue(id); await expect(symptom).toHaveValue("");
});
