import { expect, test as base, type Browser, type Page } from "@playwright/test";

const PASSWORD = process.env.SEED_PASSWORD ?? "demo-password";
/** Errors in the browser fail the test, such as a script or image that the security policy blocks. A refused request is not one. */
function watch(page: Page, problems: string[]) {
  page.on("pageerror", (e) => problems.push(e.message));
  page.on("console", (m) => { if (m.type() === "error" && !m.text().startsWith("Failed to load resource")) problems.push(m.text()); });
}
export const test = base.extend<{ as: (code: string) => Promise<Page>; problems: string[] }>({
  problems: async ({}, provide) => { const list: string[] = []; await provide(list); expect(list).toEqual([]); },
  page: async ({ page, problems }, provide) => { watch(page, problems); await provide(page); },
  /** A separate browser for each person, already signed in. */
  as: async ({ browser, problems }, provide) => {
    const open: Awaited<ReturnType<Browser["newContext"]>>[] = [];
    await provide(async (code) => { const c = await browser.newContext(); open.push(c); const page = await c.newPage(); watch(page, problems); await page.goto("/login"); await signIn(page, code); return page; });
    for (const c of open) await c.close();
  },
});
export { expect };

export async function signIn(page: Page, code: string, password = PASSWORD) {
  await page.getByLabel("รหัสพนักงาน").fill(code); await page.getByLabel("รหัสผ่าน").fill(password);
  await page.getByRole("button", { name: "เข้าสู่ระบบ" }).click();
}
export const signedIn = (page: Page) => expect(page.getByRole("heading", { name: "แดชบอร์ด" })).toBeVisible();
export const press = (page: Page, name: string) => page.getByRole("button", { name, exact: true }).click();
/** The option whose text contains `text`, because options also show who is on duty and how busy they are. */
export async function choose(page: Page, label: string | RegExp, text: string) {
  const box = page.getByRole("combobox", { name: label, exact: true }); const option = box.locator("option", { hasText: text }).first();
  await expect(option).toBeAttached(); await box.selectOption((await option.getAttribute("value"))!);
}

/** Reports a breakdown and returns the address of the job. */
export async function report(page: Page, machine: string, symptom: string, photo?: { name: string; mimeType: string; buffer: Buffer }) {
  await signedIn(page); await page.goto("/report"); await choose(page, "เครื่องจักร *", machine); await page.getByLabel("อาการ *").fill(symptom);
  if (photo) { await page.getByText("เพิ่มรูปและผลกระทบ").click(); await page.getByLabel(/^รูปถ่าย/).setInputFiles(photo); await expect(page.getByRole("button", { name: `ลบรูป ${photo.name}` })).toBeVisible(); }
  await press(page, "ส่งแจ้งซ่อม"); await expect(page.getByText("ส่งแจ้งซ่อมแล้ว")).toBeVisible();
  await expect(page.getByText(/^BM-\d+/)).toBeVisible();
  const href = await page.locator('main a[href^="/work-orders/"]').first().getAttribute("href"); return href!;
}
