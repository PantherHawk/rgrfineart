import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

const PUBLIC = ["/", "/artworks", "/artworks/country-dressmaking", "/artists", "/artists/bacon-peggy", "/subjects/rural-scenes", "/contact", "/about", "/signin"];

test.describe("Accessibility (WCAG 2.2 AA)", () => {
  for (const p of PUBLIC) {
    test(`no axe violations on ${p}`, async ({ page }) => {
      await page.goto(p);
      const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"]).analyze();
      expect(results.violations.map((v) => `${v.id}: ${v.help}`)).toEqual([]);
    });
  }

  test("keyboard users can skip to content and see focus", async ({ page }) => {
    await page.goto("/artworks");
    await page.keyboard.press("Tab");
    const skip = page.getByRole("link", { name: "Skip to content" });
    await expect(skip).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.locator("main")).toBeFocused();
  });
});

test.describe("Performance budget (DESIGN §9)", () => {
  async function bytesByType(page: import("@playwright/test").Page, path: string) {
    const totals: Record<string, number> = { script: 0, stylesheet: 0, document: 0, font: 0 };
    page.on("response", async (res) => {
      const type = res.request().resourceType();
      if (type in totals) {
        const len = Number(res.headers()["content-length"] ?? (await res.body().catch(() => Buffer.alloc(0))).length);
        totals[type] += len;
      }
    });
    await page.goto(path, { waitUntil: "networkidle" });
    return totals;
  }

  test("artwork page ships no JavaScript up front", async ({ page }) => {
    const t = await bytesByType(page, "/artworks/country-dressmaking");
    expect(t.script).toBe(0);
    expect(t.stylesheet).toBeLessThan(15 * 1024);
    expect(t.document).toBeLessThan(30 * 1024);
  });

  test("listing page JS under 35 KB", async ({ page }) => {
    const t = await bytesByType(page, "/artworks");
    expect(t.script).toBeLessThan(35 * 1024);
  });

  test("no layout shift while images load", async ({ page }) => {
    await page.goto("/artworks");
    const cls = await page.evaluate(
      () =>
        new Promise<number>((resolve) => {
          let total = 0;
          new PerformanceObserver((list) => {
            for (const e of list.getEntries() as unknown as { value: number; hadRecentInput: boolean }[]) {
              if (!e.hadRecentInput) total += e.value;
            }
          }).observe({ type: "layout-shift", buffered: true });
          setTimeout(() => resolve(total), 1500);
        }),
    );
    expect(cls).toBeLessThan(0.05);
  });

  test("static assets are immutable-cached", async ({ page }) => {
    const seen: string[] = [];
    page.on("response", (res) => {
      if (/\/static\/.+\.[0-9a-f]{8,}\./.test(res.url())) seen.push(res.headers()["cache-control"] ?? "");
    });
    await page.goto("/artworks");
    expect(seen.length).toBeGreaterThan(0);
    for (const cc of seen) expect(cc).toContain("immutable");
  });
});
