import { expect, test } from "@playwright/test";
import { COLLECTOR, priceCta, signIn, signOut } from "./helpers";

test.describe("Collector (signed in) @local", () => {
  test("signs in from an artwork and returns to it seeing the price", async ({ page }) => {
    await page.goto("/artworks/makeshift-kitchen");
    await priceCta(page).getByRole("link").click();
    await page.getByRole("button", { name: /continue with test provider/i }).click();
    await page.getByLabel("Email").fill(COLLECTOR);
    await page.getByRole("button", { name: "Authorize" }).click();
    await expect(page).toHaveURL(/\/artworks\/makeshift-kitchen$/);
    await expect(priceCta(page)).toHaveText("$3,500");
  });

  test("session cookie is locked down", async ({ page, context }) => {
    await signIn(page, COLLECTOR);
    const cookie = (await context.cookies()).find((c) => c.name === "__Host-rgr_s");
    expect(cookie).toBeTruthy();
    expect(cookie!.httpOnly).toBe(true);
    expect(cookie!.sameSite).toBe("Lax");
    expect(cookie!.path).toBe("/");
  });

  test("saves favourites and sees them in My collection", async ({ page }) => {
    await signIn(page, COLLECTOR, "/artworks/close-quarters");
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("button", { name: "Saved" })).toHaveAttribute("aria-pressed", "true");
    await page.goto("/account/favorites");
    await expect(page.getByRole("link", { name: /Close Quarters/ })).toBeVisible();
  });

  test("sends a purchase inquiry prefilled with their details", async ({ page }) => {
    await signIn(page, COLLECTOR, "/artworks/country-dressmaking");
    await page.getByRole("button", { name: "Inquire" }).click();
    const dialog = page.getByRole("dialog", { name: /Inquire about Country Dressmaking/ });
    await expect(dialog.getByLabel("Email")).toHaveValue(COLLECTOR);
    await dialog.getByLabel("Message").fill("I'd like to purchase this. Can you ship to Boston?");
    await dialog.getByRole("button", { name: "Send inquiry" }).click();
    await expect(page.getByRole("status")).toContainText("Thank you");
    await page.goto("/account");
    await expect(page.getByText("Country Dressmaking")).toBeVisible();
  });

  test("price filters appear only when signed in", async ({ page }) => {
    await page.goto("/artworks");
    await expect(page.getByRole("group", { name: "Price" })).toHaveCount(0);
    await signIn(page, COLLECTOR, "/artworks");
    await expect(page.getByRole("group", { name: "Price" })).toBeVisible();
  });

  test("cannot reach admin", async ({ page }) => {
    await signIn(page, COLLECTOR);
    const res = await page.goto("/admin");
    expect(res?.status()).toBe(403);
  });

  test("signs out and prices disappear", async ({ page }) => {
    await signIn(page, COLLECTOR, "/artworks/makeshift-kitchen");
    await signOut(page);
    await page.goto("/artworks/makeshift-kitchen");
    await expect(priceCta(page)).toHaveText("Sign in for price");
  });
});
