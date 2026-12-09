import { expect, test } from "@playwright/test";
import { priceCta } from "./helpers";

test.describe("Guest visitor", () => {
  test("lands on home and finds their way to a work", async ({ page }) => {
    await page.goto("/");
    await expect(page).toHaveTitle(/Robert Rosenthal Fine Arts/);
    await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Recent Acquisitions" })).toBeVisible();

    await page.getByRole("link", { name: "Artists" }).first().click();
    await expect(page).toHaveURL(/\/artists$/);
    await page.getByRole("link", { name: "Bacon, Peggy" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Peggy Bacon" })).toBeVisible();
    await expect(page.getByText("American (1895–1987)")).toBeVisible();

    await page.getByRole("link", { name: /Country Dressmaking/ }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Country Dressmaking" })).toBeVisible();
    await expect(page.getByText("Drypoint", { exact: true })).toBeVisible();
    await expect(page.getByText("Flint 55")).toBeVisible();
  });

  test("never sees prices and is invited to sign in", async ({ page }) => {
    await page.goto("/artworks/makeshift-kitchen");
    await expect(priceCta(page)).toHaveText("Sign in for price");
    await expect(page.locator("body")).not.toContainText("$3,500");
    await priceCta(page).getByRole("link").click();
    await expect(page).toHaveURL(/\/signin\?next=%2Fartworks%2Fmakeshift-kitchen/);
  });

  test("sold works are marked sold", async ({ page }) => {
    await page.goto("/artworks/outskirts-of-town-from-wellfleet-series");
    await expect(priceCta(page)).toHaveText("Sold");
    await expect(page.getByRole("button", { name: "Inquire" })).toHaveCount(0);
  });

  test("filters the catalogue by facets and keeps the URL shareable", async ({ page }) => {
    await page.goto("/artworks");
    await expect(page.getByTestId("result-count")).toHaveText("7 works");
    await page.getByRole("checkbox", { name: /Barnet, Will/ }).check();
    await expect(page.getByTestId("result-count")).toHaveText("1 work");
    await expect(page).toHaveURL(/artist=barnet-will/);
    await page.reload();
    await expect(page.getByRole("checkbox", { name: /Barnet, Will/ })).toBeChecked();
    await page.getByRole("button", { name: "Clear filters" }).click();
    await expect(page.getByTestId("result-count")).toHaveText("7 works");
  });

  test("searches by text", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "Search" }).click();
    await page.getByRole("searchbox").fill("steamship");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("link", { name: /Close Quarters/ }).first()).toBeVisible();
  });

  test("search works with JavaScript disabled", async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false });
    const page = await ctx.newPage();
    await page.goto("/artworks?artist=barnet-will");
    await expect(page.getByTestId("result-count")).toHaveText("1 work");
    await ctx.close();
  });

  test("sends a general inquiry @local", async ({ page }) => {
    await page.goto("/contact");
    await page.getByLabel("Name").fill("Grace Visitor");
    await page.getByLabel("Email").fill("grace@example.test");
    await page.getByLabel("Message").fill("Do you have any Reginald Marsh etchings?");
    await page.getByRole("button", { name: "Send" }).click();
    await expect(page.getByRole("status")).toContainText("Thank you");
  });

  test("inquiry form validates politely", async ({ page }) => {
    await page.goto("/contact");
    await page.getByRole("button", { name: "Send" }).click();
    await expect(page.getByText("Please enter your email")).toBeVisible();
    await expect(page.getByLabel("Email")).toHaveAttribute("aria-invalid", "true");
  });

  test("legacy WordPress links still work", async ({ page }) => {
    const res = await page.goto("/category_new/bacon-peggy/");
    expect(res?.url()).toMatch(/\/artists\/bacon-peggy$/);
    await expect(page.getByRole("heading", { level: 1, name: "Peggy Bacon" })).toBeVisible();
  });

  test("collector previews are teased, not shown @local", async ({ page }) => {
    await page.goto("/artworks");
    await expect(page.getByText("Collector preview").first()).toBeVisible();
  });

  test("friendly 404", async ({ page }) => {
    const res = await page.goto("/artworks/not-a-real-print");
    expect(res?.status()).toBe(404);
    await expect(page.getByRole("heading", { name: /can.t find/i })).toBeVisible();
    await expect(page.getByRole("link", { name: "Browse all works" })).toBeVisible();
  });
});
