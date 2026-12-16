import { test, expect, type Page } from "@playwright/test";

// Favorites in the main menu: the star and Ctrl+D add and remove entries, Edit Favorites adds,
// orders and removes them, and they are kept on the server. Needs the API server with demo data
// and E2E_PASSWORD, as card-focus.spec.ts; skipped without them.
const user = process.env.E2E_USER || "ADMIN";
const password = process.env.E2E_PASSWORD || "";

test.skip(!password, "needs the backend with demo data (E2E_PASSWORD)");

const modules = (page: Page) => page.locator("button[data-module]");
const listed = (page: Page) => page.locator('button[data-key^="/★/"] > span:first-child');
const options = (page: Page) => page.locator('[data-favorites] [role="option"] > span:first-child');

// waits until the last change is stored
async function saved(page: Page, action: () => Promise<unknown>) {
  const response = page.waitForResponse((r) => r.url().includes("/preferences/0/FAVORITES") && r.request().method() === "POST");
  await action();
  expect((await response).status()).toBe(200);
}

test("a user's favorites in the main menu", async ({ page, request }) => {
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

  // what an earlier try left
  const status = await page.evaluate(async () => {
    const r = await fetch("/api/preferences/0/FAVORITES", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ preference_name: "DEFAULT", preference_data: { items: [] } }),
    });
    return r.status;
  });
  expect(status).toBe(200);
  await page.reload();

  await test.step("Favorites stands first, empty", async () => {
    await expect(modules(page).nth(0)).toHaveText("Favorites");
    await expect(modules(page).nth(1)).toHaveText("General Ledger");
    await modules(page).nth(0).click();
    await expect(page.locator(".entries .empty")).toBeVisible();
    await expect(listed(page)).toHaveCount(0);
  });

  await test.step("Ctrl+D and the star add entries", async () => {
    await modules(page).nth(1).click();
    const chart = page.locator('button[data-key="/General Ledger/Chart of Accounts"]');
    await chart.focus();
    await saved(page, () => page.keyboard.press("Control+d"));
    await expect(chart).toBeFocused();
    const banks = page.locator(".entry-row", { has: page.locator('button[data-key="/General Ledger/Bank Accounts"]') });
    await banks.hover();
    await saved(page, () => banks.locator(".star").click());
    await modules(page).nth(0).click();
    await expect(listed(page)).toHaveText(["Chart of Accounts", "Bank Accounts"]);
  });

  await test.step("Edit Favorites adds, moves and removes", async () => {
    await page.locator('button[data-key="/★"]').click();
    await page.locator('[data-favorites] input[type="search"]').fill("customers");
    await saved(page, () => page.locator("[data-favorites] button[data-add]").first().click());
    await expect(options(page)).toHaveCount(3);
    await page.locator('[data-favorites] [role="listbox"]').focus();
    await page.keyboard.press("End");
    await saved(page, () => page.keyboard.press("Alt+ArrowUp"));
    await expect(options(page)).toHaveText(["Chart of Accounts", "Customers", "Bank Accounts"]);
    await page.keyboard.press("Home");
    await saved(page, () => page.keyboard.press("Delete"));
    await expect(options(page)).toHaveText(["Customers", "Bank Accounts"]);
    await page.keyboard.press("Escape");
    await expect(page.locator("[data-favorites]")).toHaveCount(0);
    await expect(page.locator('button[data-key="/★"]')).toBeFocused();
  });

  await test.step("they are kept, open, and the cursor comes back to them", async () => {
    await page.reload();
    await expect(listed(page)).toHaveText(["Customers", "Bank Accounts"]);
    await listed(page).first().click();
    await expect(page).toHaveURL(/\/pages\/22/);
    await page.goBack();
    await expect(page.locator('button[data-key="/★/page:22/customers"]')).toBeFocused();
  });

  await test.step("the star removes them", async () => {
    await saved(page, () => page.keyboard.press("Control+d"));
    await saved(page, () => page.keyboard.press("Control+d"));
    await expect(listed(page)).toHaveCount(0);
  });
});
