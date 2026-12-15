import { expect, test } from "@playwright/test";

const remote = process.env.UAT_REMOTE === "1";

test.describe("Search-engine crawler", () => {
  test("artwork page has complete, valid metadata", async ({ page }) => {
    await page.goto("/artworks/country-dressmaking");
    await expect(page).toHaveTitle(/^Country Dressmaking.*· RGR Fine Arts$/);
    const desc = await page.locator('meta[name="description"]').getAttribute("content");
    expect(desc?.length).toBeGreaterThan(50);
    expect(desc!.length).toBeLessThanOrEqual(155);
    await expect(page.locator('link[rel="canonical"]')).toHaveAttribute("href", /\/artworks\/country-dressmaking$/);
    await expect(page.locator('meta[property="og:image"]')).toHaveAttribute("content", /^https:\/\//);

    const blocks = await page.locator('script[type="application/ld+json"]').allTextContents();
    const types = blocks.map((b) => JSON.parse(b)["@type"]);
    expect(types).toContain("VisualArtwork");
    expect(types).toContain("BreadcrumbList");
    expect(blocks.join("")).not.toMatch(/"price"/);
  });

  test("sitemap lists public works only", async ({ request }) => {
    const res = await request.get("/sitemap.xml");
    expect(res.ok()).toBe(true);
    const xml = await res.text();
    expect(xml).toContain("/artworks/country-dressmaking</loc>");
    expect(xml).not.toContain("/admin");
    expect(xml).not.toContain("secret-preview");
  });

  test("robots.txt fits the environment", async ({ request }) => {
    const txt = await (await request.get("/robots.txt")).text();
    // Only production is crawlable; dev, test and staging disallow everything
    // (the production robots + Sitemap line is covered by the seo unit tests).
    if (process.env.EXPECT_ENV === "production") {
      expect(txt).toContain("Sitemap:");
      expect(txt).not.toMatch(/Disallow: \/\s*$/m);
    } else {
      expect(txt).toMatch(/Disallow: \/\s*$/m);
    }
  });

  test("every legacy URL redirects permanently", async ({ request }) => {
    const map: Record<string, string> = {
      "/category_new/bacon-peggy/": "/artists/bacon-peggy",
      "/main-categories/prints/": "/prints",
      "/latest-releases/": "/recent",
      "/artists-names/": "/artists",
      "/artworks/makeshift-kitchen/": "/artworks/makeshift-kitchen",
    };
    for (const [from, to] of Object.entries(map)) {
      const res = await request.get(from, { maxRedirects: 0 });
      expect(res.status(), from).toBe(301);
      expect(res.headers()["location"], from).toBe(to);
    }
  });

  test("pages render fully without JavaScript", async ({ browser }) => {
    const ctx = await browser.newContext({ javaScriptEnabled: false });
    const page = await ctx.newPage();
    await page.goto("/artists/bacon-peggy");
    await expect(page.getByRole("link", { name: /Close Quarters/ })).toBeVisible();
    await ctx.close();
  });
});
