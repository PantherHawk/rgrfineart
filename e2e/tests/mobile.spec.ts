import { expect, test } from "@playwright/test";

test.describe("Mobile visitor", () => {
  test("uses the menu sheet to navigate", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "Menu" }).click();
    const sheet = page.getByRole("dialog", { name: "Menu" });
    await expect(sheet).toBeVisible();
    await sheet.getByRole("link", { name: "Subjects" }).click();
    await expect(page).toHaveURL(/\/subjects/);
  });

  test("no horizontal scrolling on any key page", async ({ page }) => {
    for (const p of ["/", "/artworks", "/artworks/country-dressmaking", "/artists/bacon-peggy", "/contact"]) {
      await page.goto(p);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      expect(overflow, `${p} overflows`).toBeLessThanOrEqual(0);
    }
  });

  test("opens the full-screen viewer and closes it", async ({ page }) => {
    await page.goto("/artworks/country-dressmaking");
    await page.getByRole("button", { name: /view larger/i }).click();
    const viewer = page.getByRole("dialog", { name: /Country Dressmaking/ });
    await expect(viewer).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(viewer).toBeHidden();
  });

  test("tap targets are at least 44px", async ({ page }) => {
    await page.goto("/");
    const small = await page.$$eval("a, button", (els) =>
      els
        .filter((e) => (e as HTMLElement).offsetParent !== null)
        .map((e) => e.getBoundingClientRect())
        .filter((r) => r.height < 44 && r.width < 44).length,
    );
    expect(small).toBe(0);
  });

  test("is installable as an app (PWA)", async ({ page, request }) => {
    await page.goto("/");
    const href = await page.locator('link[rel="manifest"]').getAttribute("href");
    const manifest = await (await request.get(href!)).json();
    expect(manifest.display).toBe("standalone");
    expect(manifest.icons.some((i: { sizes: string }) => i.sizes === "512x512")).toBe(true);
    // Content pages ship no JavaScript (DESIGN §9), so the service worker
    // starts on the first page that has an island.
    await page.goto("/artworks");
    const sw = await page.evaluate(async () => {
      const reg = await navigator.serviceWorker.ready;
      return !!reg.active;
    });
    expect(sw).toBe(true);
  });
});
