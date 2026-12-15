import path from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";
import { OWNER, signIn } from "./helpers";

const here = path.dirname(fileURLToPath(import.meta.url));

test.describe("Owner (admin) @local", () => {
  test.describe.configure({ mode: "serial" });

  test("adds an artist and a new artwork, uploads an image, publishes it", async ({ page, browser }) => {
    await signIn(page, OWNER, "/admin");
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();

    await page.getByRole("link", { name: "Artists" }).click();
    await page.getByRole("button", { name: "New artist" }).click();
    await page.getByLabel("Sort name").fill("Marsh, Reginald");
    await page.getByLabel("Display name").fill("Reginald Marsh");
    await page.getByLabel("Nationality").fill("American");
    await page.getByLabel("Born").fill("1898");
    await page.getByLabel("Died").fill("1954");
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("status")).toContainText("Saved");

    await page.getByRole("link", { name: "Artworks" }).click();
    await page.getByRole("button", { name: "New artwork" }).click();
    await page.getByLabel("Title").fill("Bowery");
    await page.getByLabel("Artist").selectOption({ label: "Marsh, Reginald" });
    await page.getByLabel("Category").selectOption("prints");
    await page.getByLabel("Medium").fill("Etching");
    await page.getByLabel("Date").fill("1930");
    await page.getByLabel("Price (USD)").fill("2750");
    await page.getByLabel("Subjects").fill("New York");
    await page.keyboard.press("Enter");
    await page.setInputFiles('input[type="file"]', path.join(here, "../fixtures/sample-print.jpg"));
    await expect(page.getByRole("img", { name: /Bowery/ })).toBeVisible({ timeout: 20_000 });
    await page.getByLabel("Status").selectOption("available");
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("status")).toContainText("Saved");

    // A fresh guest sees it publicly, without the price
    const guest = await browser.newPage();
    await guest.goto("/artworks/bowery");
    await expect(guest.getByRole("heading", { level: 1, name: "Bowery" })).toBeVisible();
    await expect(guest.getByText("Reginald Marsh, American (1898–1954)")).toBeVisible();
    await expect(guest.getByTestId("price")).toHaveText("Sign in for price");
    await guest.close();
  });

  test("sees inquiries and visitor analytics", async ({ page }) => {
    await signIn(page, OWNER, "/admin");
    await page.getByRole("link", { name: "Inquiries" }).click();
    await expect(page.getByRole("table", { name: "Inquiries" })).toBeVisible();
    await page.getByRole("link", { name: "Analytics" }).click();
    await expect(page.getByRole("heading", { name: "Visitors" })).toBeVisible();
    await expect(page.getByTestId("top-pages")).toBeVisible();
    await page.getByRole("link", { name: "People" }).click();
    await expect(page.getByRole("table", { name: "Signed-in visitors" })).toBeVisible();
  });

  test("rejects non-image uploads", async ({ page }) => {
    await signIn(page, OWNER, "/admin/artworks/new");
    await page.setInputFiles('input[type="file"]', {
      name: "evil.svg",
      mimeType: "image/svg+xml",
      buffer: Buffer.from('<svg onload="alert(1)"/>'),
    });
    await expect(page.getByRole("alert")).toContainText(/unsupported image/i);
  });
});
