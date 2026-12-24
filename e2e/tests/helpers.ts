import { expect, type Page } from "@playwright/test";

export const OWNER = "owner@rgrfinearts.test"; // in ADMIN_EMAILS for UAT
export const COLLECTOR = "ada.collector@example.test";

/**
 * Sign in through the devauth fake OIDC provider (UAT builds only).
 * It walks the same /signin → provider → /auth/{p}/callback path as Google,
 * so state, nonce, PKCE and session cookies are exercised for real.
 */
export async function signIn(page: Page, email: string, next = "/") {
  await page.goto(`/signin?next=${encodeURIComponent(next)}`);
  await page.getByRole("button", { name: /continue with test provider/i }).click();
  await page.getByLabel("Email").fill(email);
  await page.getByRole("button", { name: "Authorize" }).click();
  await expect(page.getByRole("button", { name: /account menu/i })).toBeVisible();
}

export async function signOut(page: Page) {
  await page.getByRole("button", { name: /account menu/i }).click();
  await page.getByRole("button", { name: /sign out/i }).click();
  await expect(page.getByRole("link", { name: "Sign in", exact: true })).toBeVisible();
}

/** Visible caption block on an artwork page. */
export const priceCta = (page: Page) => page.getByTestId("price");
