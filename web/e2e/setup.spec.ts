import { choose, expect, press, report, signedIn, test } from "./helpers";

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

test("an administrator changes the failure choices, and an old job keeps the one it has", async ({ as }) => {
  test.setTimeout(90_000);
  const name = `สายพาน ${Date.now()}`; const admin = await as("A0001"); await signedIn(admin); await admin.goto("/settings/choices");
  await press(admin, "เพิ่มประเภทความเสีย"); await admin.getByLabel("ชื่อตัวเลือก").fill("mechanical"); await press(admin, "บันทึก"); await expect(admin.getByText("มีตัวเลือกชื่อนี้แล้ว")).toBeVisible();
  await admin.getByLabel("ชื่อตัวเลือก").fill(`${name} เดิม`); await press(admin, "บันทึก"); await press(admin, `แก้ไข ${name} เดิม`); await admin.getByLabel("ชื่อตัวเลือก").fill(name); await press(admin, "บันทึก");
  await expect(admin.getByRole("button", { name: `ปิดใช้งาน ${name}`, exact: true })).toBeVisible(); await expect(admin.getByText("ของระบบ แก้ไม่ได้")).toBeVisible();

  const url = await report(await as("E1001"), "เครื่องปั๊ม 160T", `สายพานขาด ${Date.now()}`);
  const boss = await as("M3001"); await signedIn(boss); await boss.goto(url); await choose(boss, "มอบหมายช่างหลัก", "วิภา"); await press(boss, "คัดกรองและมอบหมาย"); await expect(boss.getByRole("status")).toContainText("มอบหมายแล้ว");
  const tech = await as("M2001"); await signedIn(tech); await tech.goto(url); for (const step of ["รับทราบงาน", "ถึงหน้างาน", "เริ่มวิเคราะห์"]) await press(tech, step);
  await choose(tech, "ประเภทความเสีย", name); await press(tech, "บันทึกผลซ่อม"); await expect(tech.getByRole("status")).toContainText("บันทึกผลซ่อมแล้ว");

  await press(admin, `ปิดใช้งาน ${name}`); await expect(admin.getByText(name)).toHaveCount(0); await admin.getByLabel("แสดงที่ปิดใช้งาน").check(); await expect(admin.getByText(`${name} (ปิดใช้งาน)`)).toBeVisible();
  // The job still shows it and can be saved again.
  await tech.reload(); const box = tech.getByRole("combobox", { name: "ประเภทความเสีย", exact: true }); await expect(box).toHaveValue(name);
  await tech.getByLabel("สิ่งที่พบ").fill("สายพานเก่า"); await press(tech, "บันทึกผลซ่อม"); await expect(tech.getByRole("status")).toContainText("บันทึกผลซ่อมแล้ว");
  await boss.goto("/settings/choices"); await expect(boss.getByText(/ไม่มีสิทธิ์/)).toBeVisible();
});
