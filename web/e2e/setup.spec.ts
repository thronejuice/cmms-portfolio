import { choose, expect, press, signedIn, test } from "./helpers";

test("an administrator sets up a plant, a machine and its SLA", async ({ as }) => {
  test.setTimeout(90_000);
  const code = `T${(Date.now() % 36 ** 5).toString(36).toUpperCase()}`; const admin = await as("A0001"); await signedIn(admin); await admin.goto("/locations");
  const plant = admin.locator("section").filter({ hasText: code });
  await press(admin, "เพิ่มโรงงาน"); await admin.getByLabel("รหัสโรงงาน").fill(code.toLowerCase()); await admin.getByLabel("ชื่อโรงงาน").fill("โรงงานทดสอบ"); await press(admin, "บันทึก");
  await plant.getByRole("button", { name: "เพิ่มพื้นที่" }).click(); await admin.getByLabel("รหัสพื้นที่").fill("A1"); await admin.getByLabel("ชื่อพื้นที่").fill("พื้นที่หนึ่ง"); await press(admin, "บันทึก");
  await plant.getByRole("button", { name: "เพิ่มไลน์" }).click(); await admin.getByLabel("รหัสไลน์").fill("L1"); await admin.getByLabel("ชื่อไลน์").fill("ไลน์หนึ่ง"); await press(admin, "บันทึก");
  await plant.getByRole("button", { name: "แก้ชื่อ L1" }).click(); await admin.getByLabel("ชื่อไลน์").fill("ไลน์ประกอบ"); await press(admin, "บันทึก"); await expect(plant.getByText("ไลน์ประกอบ")).toBeVisible();

  await admin.goto("/assets"); await press(admin, "เพิ่มเครื่องจักร"); await choose(admin, /^ไลน์ \*/, code); await admin.getByLabel("ชื่อเครื่อง *").fill("เครื่องทดสอบ"); await choose(admin, "ความสำคัญ *", "A หยุด"); await press(admin, "เพิ่มเครื่อง");
  await admin.getByRole("status").getByRole("link", { name: `${code}-A1-L1-0001` }).click(); await expect(admin.locator("figure svg")).toBeVisible();
  await press(admin, "แก้ไขเครื่อง"); await admin.getByLabel("รุ่น").fill("TX-9"); await press(admin, "บันทึก"); await expect(admin.getByText(/ผู้ผลิต:.*TX-9/)).toBeVisible(); const machine = admin.url();

  // A place with something in it stays open.
  await admin.goto("/locations"); await plant.getByRole("button", { name: "ปิดใช้งาน L1" }).click(); await expect(admin.getByText(/ยังมีรายการที่ใช้งานอยู่ข้างใน/)).toBeVisible();

  await admin.goto("/settings/sla"); await admin.locator("select").first().selectOption({ label: `${code} โรงงานทดสอบ` }); await press(admin, "ตั้งค่าใหม่");
  await choose(admin, "ใช้กับ *", "เฉพาะ"); await admin.getByLabel("P3 Response (นาที)").fill("500"); await expect(admin.getByText("ต้องเรียง Response ≤ Arrival ≤ Restoration")).toBeVisible(); await expect(admin.getByRole("button", { name: "บันทึกเวอร์ชันใหม่" })).toBeDisabled();
  await admin.getByLabel("P3 Response (นาที)").fill("7"); await press(admin, "บันทึกเวอร์ชันใหม่"); await expect(admin.getByRole("cell", { name: "7 นาที", exact: true })).toBeVisible();
  await press(admin, "ตั้งค่าใหม่"); await choose(admin, "เริ่มใช้", "กำหนดเวลา"); await press(admin, "บันทึกเวอร์ชันใหม่"); await expect(admin.getByRole("cell", { name: "รอเริ่ม" })).toBeVisible();
  await press(admin, "ยกเลิกเวอร์ชันนี้"); await expect(admin.getByRole("cell", { name: "รอเริ่ม" })).toHaveCount(0);

  // The next job there is measured by the new table.
  await admin.goto(machine); await admin.getByRole("link", { name: "แจ้งซ่อมเครื่องนี้" }).click(); await admin.getByLabel("อาการ *").fill("ทดสอบ SLA"); await press(admin, "ส่งแจ้งซ่อม"); await expect(admin.getByText("ส่งแจ้งซ่อมแล้ว")).toBeVisible();
  await admin.goto(machine); await admin.locator("tbody a").first().click(); await expect(admin.locator("main")).toContainText(/Response[\s\S]*7 นาที/);

  admin.on("dialog", (d) => d.accept()); await admin.goto(machine); await press(admin, "แก้ไขเครื่อง"); await press(admin, "เลิกใช้งานเครื่องนี้"); await expect(admin.getByText("⚪ เลิกใช้งาน")).toBeVisible(); await expect(admin.getByRole("link", { name: "แจ้งซ่อมเครื่องนี้" })).toHaveCount(0);
});

test("a manager reads the SLA but cannot change it, and does not see the setup pages", async ({ as }) => {
  const manager = await as("M4001"); await signedIn(manager); await manager.goto("/settings/sla"); await expect(manager.getByRole("heading", { name: "ตารางที่ใช้อยู่" })).toBeVisible(); await expect(manager.getByRole("button", { name: "ตั้งค่าใหม่" })).toHaveCount(0);
  await manager.goto("/assets"); await expect(manager.getByRole("heading", { name: /เครื่องจักร/ })).toBeVisible(); await expect(manager.getByRole("button", { name: "เพิ่มเครื่องจักร" })).toHaveCount(0);
  await manager.goto("/locations"); await expect(manager.getByText(/ไม่มีสิทธิ์/)).toBeVisible();
});
