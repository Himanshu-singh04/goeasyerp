import { test, expect, type Page } from "@playwright/test";

// Zoom (Ctrl+F8): the side panel shows every field of the record the cursor is on and follows
// the cursor. Needs the API server with demo data and E2E_PASSWORD, as card-focus.spec.ts;
// skipped without them.
const user = process.env.E2E_USER || "ADMIN";
const password = process.env.E2E_PASSWORD || "";

test.skip(!password, "needs the backend with demo data (E2E_PASSWORD)");

// the value Zoom shows for a field, by its database name
async function zoomValue(page: Page, name: string): Promise<string> {
  const row = page.locator(`[data-zoom-panel] tr[data-zoom-row="${name}"]`);
  await expect(row).toBeVisible();
  return (await row.locator("td").nth(3).innerText()).trim();
}

test("Zoom shows every field of the cursor row and follows the cursor", async ({ page, request }) => {
  const init = await request.post("/api/auth/init", {
    data: { user_id: user, user_name: user, email: "", password, setup_token: process.env.SETUP_TOKEN ?? "" },
  });
  expect([200, 403]).toContain(init.status());

  await page.goto("/login");
  await page.fill("#userid", user);
  await page.fill("#password", password);
  await page.waitForLoadState("networkidle");
  await page.click(".login-button");
  await page.waitForURL((u) => !u.pathname.startsWith("/login"), { timeout: 15000 });

  await page.goto("/pages/22");
  await expect(page).toHaveURL(/\/pages\/22/);
  await page.waitForSelector("tbody tr", { timeout: 20000 });
  await page.locator("tbody tr").nth(0).click();
  const firstNo = (await page.locator("tbody tr").nth(0).locator("td").nth(1).innerText()).trim();

  await test.step("Ctrl+F8 opens the panel on the cursor row", async () => {
    await page.keyboard.press("Control+F8");
    await expect(page.locator("[data-zoom-panel]")).toBeVisible();
    expect(await zoomValue(page, "no")).toBe(firstNo);
    // fields the list does not show, with their number, caption and database name
    const name = page.locator('[data-zoom-panel] tr[data-zoom-row="name"] td');
    await expect(name.nth(0)).toHaveText("2");
    await expect(name.nth(2)).toHaveText("name");
    await expect(page.locator('[data-zoom-panel] tr[data-zoom-row="date_filter"]')).toBeVisible();
    await expect(page.locator('[data-zoom-panel] tr[data-zoom-row="net_change_lcy"]')).toHaveClass(/flow/);
  });

  await test.step("the panel follows the cursor", async () => {
    await page.locator("tbody tr").nth(0).click();
    await page.keyboard.press("ArrowDown");
    const secondNo = (await page.locator("tbody tr").nth(1).locator("td").nth(1).innerText()).trim();
    expect(secondNo).not.toBe(firstNo);
    await expect.poll(() => zoomValue(page, "no")).toBe(secondNo);
  });

  await test.step("the search finds fields by caption, database name or number", async () => {
    await page.locator("[data-zoom-panel] input[type=search]").fill("credit_limit");
    await expect(page.locator("[data-zoom-panel] tbody tr")).toHaveCount(1);
    await page.locator("[data-zoom-panel] input[type=search]").fill("");
  });

  await test.step("Ctrl+F8 closes it again", async () => {
    await page.locator("tbody tr").nth(0).click();
    await page.keyboard.press("Control+F8");
    await expect(page.locator("[data-zoom-panel]")).toHaveCount(0);
  });
});
