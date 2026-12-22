import { choose, expect, press, report, signedIn, test } from "./helpers";

// A real 1×1 picture: the server reads the content, not the name.
const PHOTO = { name: "หน้างาน.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64") };

test("one breakdown, from the report to the closed job", async ({ as }) => {
  test.setTimeout(90_000);
  const symptom = `ลมรั่วที่กระบอกสูบ ${Date.now()}`;
  const operator = await as("E1001"); const url = await report(operator, "เครื่องปั๊ม 250T", symptom, PHOTO);

  const boss = await as("M3001"); await signedIn(boss); await boss.goto(url);
  await expect(boss.getByRole("heading", { name: "รูปแนบ (1/" })).toBeVisible();
  await expect.poll(() => boss.locator("figure img").evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
  await choose(boss, "Priority", "P2"); await choose(boss, "มอบหมายช่างหลัก", "วิภา"); await press(boss, "คัดกรองและมอบหมาย");
  await expect(boss.getByRole("status")).toContainText("มอบหมายแล้ว");

  const tech = await as("M2001"); await expect(tech.getByRole("heading", { name: /รอคุณทำ/ })).toBeVisible();
  await tech.getByRole("link", { name: new RegExp(symptom) }).first().click();
  for (const step of ["รับทราบงาน", "ถึงหน้างาน", "เริ่มวิเคราะห์", "เริ่มซ่อม", "รอฝ่ายผลิต"]) await press(tech, step);
  await tech.getByLabel("รอฝ่ายผลิตเรื่องอะไร *").fill("ยังมีงานค้างในแม่พิมพ์"); await press(tech, "ยืนยัน: รอฝ่ายผลิต");
  await press(tech, "ขอหยุดนับ SLA"); await tech.getByLabel("เหตุผลที่ต้องรอฝ่ายผลิต").fill("ฝ่ายผลิตยังไม่ปล่อยเครื่อง"); await press(tech, "ส่งให้ฝ่ายผลิตอนุมัติ");
  await expect(tech.getByText("ขอหยุดนับ Restoration SLA")).toBeVisible();

  const production = await as("P3001"); await signedIn(production); await production.goto(url);
  await press(production, "อนุมัติหยุดนับ"); await expect(production.getByText(/⏸ หยุดนับ Restoration SLA ตั้งแต่/)).toBeVisible();
  await press(production, "ฝ่ายผลิตพร้อมแล้ว"); await expect(production.getByRole("button", { name: "ฝ่ายผลิตพร้อมแล้ว" })).toHaveCount(0);

  await tech.reload(); await press(tech, "ซ่อมต่อ");
  await tech.getByLabel("ประเภทความเสีย").selectOption({ index: 1 }); await tech.getByLabel("สาเหตุราก").selectOption({ index: 1 }); await tech.getByLabel("วิธีซ่อม").selectOption({ index: 1 });
  await press(tech, "บันทึกผลซ่อม"); await expect(tech.getByRole("status")).toContainText("บันทึกผลซ่อมแล้ว");
  await tech.getByLabel("งานที่ทำ").fill("เปลี่ยนซีล"); await press(tech, "เพิ่มแรงงาน"); await expect(tech.getByText(/วิภา ศรีสุข · เปลี่ยนซีล/)).toBeVisible();
  await tech.getByLabel("รหัสอะไหล่").fill("SEAL-01"); await tech.getByLabel("ชื่ออะไหล่").fill("ซีลกระบอกสูบ"); await tech.getByLabel("จำนวนรวม").fill("2"); await press(tech, "เพิ่มอะไหล่");
  await expect(tech.getByText("ซีลกระบอกสูบ x2 ชิ้น")).toBeVisible();
  await press(tech, "ซ่อมเสร็จ → ทดสอบ"); await expect(tech.getByRole("button", { name: "ซ่อมเสร็จ → ทดสอบ" })).toHaveCount(0);

  await production.reload(); await press(production, "ยืนยันกลับมาผลิตได้"); await expect(production.getByRole("button", { name: "ยืนยันกลับมาผลิตได้" })).toHaveCount(0);
  await boss.reload(); await press(boss, "อนุมัติปิดงาน"); await expect(boss.getByText("ใบงานนี้จบแล้ว")).toBeVisible();
  // It left the board, and the list still finds it.
  await boss.goto("/work-orders"); await boss.getByLabel("ค้นหา").fill(symptom); await expect(boss.getByText("ไม่พบใบงานตามตัวกรองนี้")).toBeVisible();
  await boss.locator("select").first().selectOption(""); await expect(boss.getByRole("cell", { name: symptom })).toBeVisible();
});

test("two people act on the same job: the second sees why it was refused", async ({ as }) => {
  const operator = await as("E1001"); const url = await report(operator, "เครื่องปั๊ม 160T", `เสียงดัง ${Date.now()}`);
  const boss = await as("M3001"); await signedIn(boss); await boss.goto(url); await expect(boss.getByRole("button", { name: "ยกเลิกงาน" })).toBeVisible();
  const other = await as("M3001"); await signedIn(other); await other.goto(url);
  await press(other, "ยกเลิกงาน"); await other.getByLabel("เหตุผลที่ยกเลิก *").fill("แจ้งผิดเครื่อง");
  await press(boss, "ยกเลิกงาน"); await boss.getByLabel("เหตุผลที่ยกเลิก *").fill("แจ้งซ้ำ"); await press(boss, "ยืนยัน: ยกเลิกงาน"); await expect(boss.getByText("ใบงานนี้จบแล้ว")).toBeVisible();
  await press(other, "ยืนยัน: ยกเลิกงาน"); await expect(other.getByText(/สถานะของใบงานเปลี่ยนไปแล้ว/)).toBeVisible(); await expect(other.getByText("ใบงานนี้จบแล้ว")).toBeVisible();
});

test("dropping a job that other reports were closed for warns first, and still works", async ({ as }) => {
  const operator = await as("E1001"); const symptom = `น้ำมันรั่ว ${Date.now()}`;
  const main = await report(operator, "เครื่องปั๊ม 160T", `${symptom} ก`); await operator.goto("/"); const copy = await report(operator, "เครื่องปั๊ม 160T", `${symptom} ข`);
  const boss = await as("M3001"); await signedIn(boss); const warning = boss.getByRole("note").filter({ hasText: "มี 1 ใบที่ปิดไปเพราะซ้ำกับใบนี้" });
  await boss.goto(main); await press(boss, "ยกเลิกงาน"); await expect(boss.getByLabel("เหตุผลที่ยกเลิก *")).toBeVisible(); await expect(warning).toHaveCount(0);
  await boss.goto(copy); await press(boss, "เป็นใบซ้ำ"); await choose(boss, "ซ้ำกับใบงาน", `${symptom} ก`); await press(boss, "ยืนยัน: เป็นใบซ้ำ"); await expect(boss.getByText("ใบงานนี้จบแล้ว")).toBeVisible();
  await boss.goto(main); await press(boss, "เริ่มคัดกรอง"); for (const button of ["ปฏิเสธ (ไม่ใช่งานซ่อม)", "ยกเลิกงาน"]) { await press(boss, button); await expect(warning).toBeVisible(); await expect(warning.getByRole("link")).toHaveAttribute("href", copy); await press(boss, "ไม่ทำ"); await expect(warning).toHaveCount(0); }
  // The same when the reporter asked for it, where one press is enough.
  await operator.goto(main); await press(operator, "แจ้งผิด ขอยกเลิกใบนี้"); await operator.getByLabel("เหตุผลที่ขอยกเลิก *").fill("แจ้งผิด"); await press(operator, "ส่งคำขอยกเลิก");
  await expect(operator.getByText("ผู้แจ้งขอยกเลิกใบนี้")).toBeVisible(); await expect(operator.getByRole("note")).toHaveCount(0);
  await boss.reload(); await expect(warning).toBeVisible(); await press(boss, "ยกเลิกใบตามคำขอ"); await expect(boss.getByText("ใบงานนี้จบแล้ว")).toBeVisible(); await expect(warning).toHaveCount(0);
});

test("a report that lost its connection is sent once", async ({ as }) => {
  const operator = await as("E1001"); const symptom = `สายพานขาด ${Date.now()}`; let lost = 0;
  // The first answer never arrives, although the server has already opened the job.
  await operator.route("**/api/v1/breakdowns", async (r) => { if (lost++) return r.continue(); await r.fetch(); await r.abort(); });
  await signedIn(operator); await operator.goto("/report"); await choose(operator, "เครื่องจักร *", "เครื่องปั๊ม 160T"); await operator.getByLabel("อาการ *").fill(symptom);
  await press(operator, "ส่งแจ้งซ่อม"); await expect(operator.getByText("เชื่อมต่อระบบไม่ได้ ตรวจอินเทอร์เน็ตแล้วลองใหม่")).toBeVisible();
  // At once: the message must not cover the button.
  await operator.getByRole("button", { name: "ส่งแจ้งซ่อม", exact: true }).click({ timeout: 3_000 }); await expect(operator.getByText("ส่งแจ้งซ่อมแล้ว")).toBeVisible();
  await operator.goto("/work-orders"); await operator.getByLabel("ค้นหา").fill(symptom); await expect(operator.getByText("1 รายการ", { exact: true })).toBeVisible();
});

// Bugs that were fixed once, checked for every case instead of the one that was seen.
test("a link that names a machine preselects it, for every machine", async ({ as }) => {
  test.setTimeout(90_000);
  const operator = await as("E1001"); await signedIn(operator);
  const { items } = await (await operator.request.get("/api/v1/assets?page_size=100")).json() as { items: { id: string }[] }; expect(items.length).toBeGreaterThan(1);
  for (const { id } of items) { await operator.goto(`/report?asset=${id}`); await expect(operator.getByRole("combobox", { name: "เครื่องจักร *", exact: true })).toHaveValue(id); }
});

test("a message never covers the button it is about, on any screen", async ({ as }) => {
  const operator = await as("E1001"); await signedIn(operator); await operator.route("**/api/v1/breakdowns", (r) => r.abort());
  for (const [width, height] of [[320, 568], [360, 640], [390, 844], [768, 1024], [1280, 720]]) {
    await operator.setViewportSize({ width, height }); await operator.goto("/report"); await choose(operator, "เครื่องจักร *", "เครื่องปั๊ม 160T"); await operator.getByLabel("อาการ *").fill("x");
    const button = operator.getByRole("button", { name: "ส่งแจ้งซ่อม", exact: true });
    await button.click(); await expect(operator.getByText("เชื่อมต่อระบบไม่ได้ ตรวจอินเทอร์เน็ตแล้วลองใหม่")).toBeVisible();
    await button.click({ trial: true, timeout: 3_000 });
  }
});
