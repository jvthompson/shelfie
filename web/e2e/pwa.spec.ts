import { expect, test, type Page } from "@playwright/test";

const stamp = () => Math.random().toString(36).slice(2, 8);

/** Collects Content-Security-Policy violations and uncaught errors on a page. */
function watchProblems(page: Page) {
  const problems: string[] = [];
  page.on("console", (m) => {
    if (/content security policy|refused to (load|execute|apply)/i.test(m.text())) problems.push(m.text());
  });
  page.on("pageerror", (e) => problems.push(`pageerror: ${e.message}`));
  return problems;
}

async function register(page: Page, name: string) {
  await page.goto("/login");
  // Wait for the page to settle: either the "Create an account" link (a server that already has
  // users) or the registration form itself (a brand-new server in first-run setup mode).
  const create = page.getByRole("button", { name: "Create an account" });
  await expect(create.or(page.getByRole("button", { name: "Create account", exact: true }))).toBeVisible();
  if (await create.isVisible()) await create.click();
  await page.getByLabel("Username").fill(name);
  await page.getByLabel("Email").fill(`${name}@example.com`);
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
}

test("web app manifest and icons are valid", async ({ request }) => {
  const res = await request.get("/manifest.webmanifest");
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toContain("application/manifest+json");
  const m = await res.json();
  expect(m).toMatchObject({ name: "Shelfie", start_url: "/", scope: "/", display: "standalone" });
  expect(m.background_color).toBeTruthy();
  expect(m.theme_color).toBeTruthy();

  const sizes = new Map<string, string>();
  for (const icon of m.icons as { src: string; sizes: string; type: string; purpose: string }[]) {
    const r = await request.get(icon.src);
    expect(r.status(), icon.src).toBe(200);
    expect(r.headers()["content-type"]).toBe(icon.type);
    const png = await r.body();
    // PNG header: width and height are big-endian u32 at bytes 16 and 20.
    const [w, h] = [png.readUInt32BE(16), png.readUInt32BE(20)];
    expect(`${w}x${h}`, `${icon.src} must really be ${icon.sizes}`).toBe(icon.sizes);
    sizes.set(icon.purpose, (sizes.get(icon.purpose) ?? "") + icon.sizes + " ");
  }
  expect(sizes.get("any")).toContain("192x192");
  expect(sizes.get("any")).toContain("512x512");
  expect(sizes.get("maskable")).toContain("512x512");
  expect((await request.get("/apple-touch-icon.png")).status()).toBe(200);
});

test("Chromium considers the app installable", async ({ page, context, browserName }, testInfo) => {
  test.skip(browserName !== "chromium" || testInfo.project.name !== "desktop", "CDP installability check, desktop Chromium");
  await page.goto("/login");
  await page.evaluate(() => navigator.serviceWorker.ready);
  const cdp = await context.newCDPSession(page);
  const { installabilityErrors } = (await cdp.send("Page.getInstallabilityErrors" as never)) as {
    installabilityErrors: { errorId: string }[];
  };
  expect(installabilityErrors.map((e) => e.errorId)).toEqual([]);
});

test("security headers, caching rules and 404s", async ({ request }) => {
  const index = await request.get("/");
  const h = index.headers();
  expect(h["content-security-policy"]).toContain("script-src 'self'");
  expect(h["x-content-type-options"]).toBe("nosniff");
  expect(h["x-frame-options"]).toBe("DENY");
  expect(h["cache-control"]).toBe("no-cache"); // the app shell must always revalidate
  expect((await request.get("/sw.js")).headers()["cache-control"]).toBe("no-cache");

  const html = await index.text();
  const asset = html.match(/\/assets\/[^"']+\.js/)?.[0];
  expect(asset).toBeTruthy();
  expect((await request.get(asset!)).headers()["cache-control"]).toContain("immutable");
  expect((await request.get("/assets/nope-123.js")).status()).toBe(404); // not HTML

  const api = await request.get("/api/auth/config");
  expect(api.headers()["cache-control"]).toBe("no-store"); // never cached anywhere
  expect((await request.get("/u/anyone/c/anything")).status()).toBe(200); // SPA route
});

test("opens offline from the service worker, and never caches the API", async ({ page, context }, testInfo) => {
  test.skip(testInfo.project.name !== "desktop", "offline emulation is checked once");
  const problems = watchProblems(page);
  await page.goto("/login");
  await page.evaluate(() => navigator.serviceWorker.ready);
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
  await page.evaluate(() => fetch("/api/auth/config")); // an API call made while the worker is in control

  const cachedUrls = await page.evaluate(async () => {
    const urls: string[] = [];
    for (const name of await caches.keys()) {
      for (const req of await (await caches.open(name)).keys()) urls.push(new URL(req.url).pathname);
    }
    return urls;
  });
  expect(cachedUrls.length).toBeGreaterThan(0);
  expect(cachedUrls.filter((u) => u.startsWith("/api/")), "private API data must never be cached").toEqual([]);
  expect(cachedUrls).toContain("/");
  expect(cachedUrls.some((u) => u.startsWith("/assets/") && u.endsWith(".js"))).toBe(true);

  await context.setOffline(true);
  try {
    await page.reload();
    await expect(page.getByRole("heading", { name: /sign in|welcome|create/i })).toBeVisible(); // shell rendered from cache
    await expect(page.getByRole("status").filter({ hasText: "offline" })).toBeVisible();
  } finally {
    await context.setOffline(false);
  }
  expect(problems).toEqual([]);
});

test("normal use triggers no CSP violations or script errors", async ({ page }) => {
  const problems = watchProblems(page);
  await register(page, `e2e${stamp()}`);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("CSP check");
  await page.getByLabel("Type").selectOption("custom");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByRole("button", { name: "+ Add item" }).click();
  await page.getByLabel("Title").fill("Thing");
  await page.getByRole("slider", { name: "Rating" }).focus();
  await page.keyboard.press("ArrowRight");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("button", { name: /Thing/ })).toBeVisible();
  await page.goto("/settings");
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();
  await expect(page.getByText("Install Shelfie")).toBeVisible();
  expect(problems).toEqual([]);
});

test("star rating works by touch: tap, tap again to clear, and drag", async ({ page, isMobile }) => {
  test.skip(!isMobile, "touch input is only emulated on the mobile project");
  await register(page, `e2e${stamp()}`);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Touch");
  await page.getByLabel("Type").selectOption("custom");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByRole("button", { name: "+ Add item" }).click();
  await page.getByLabel("Title").fill("Thing");

  const slider = page.getByRole("slider", { name: "Rating" });
  const box = (await slider.boundingBox())!;
  const at = (stars: number) => ({ x: box.x + (stars / 5) * box.width, y: box.y + box.height / 2 });

  await page.touchscreen.tap(at(3.25).x, at(3.25).y); // left half of the 4th star
  await expect(slider).toHaveAttribute("aria-valuenow", "3.5");
  await page.touchscreen.tap(at(3.25).x, at(3.25).y); // same spot again clears it
  await expect(slider).toHaveAttribute("aria-valuenow", "0");
  await page.touchscreen.tap(at(4.8).x, at(4.8).y); // right half of the 5th star
  await expect(slider).toHaveAttribute("aria-valuenow", "5");

  // A real drag: press near star 1, slide to the 5th star's left half, release.
  const cdp = await page.context().newCDPSession(page);
  const touch = (type: "touchStart" | "touchMove" | "touchEnd", stars?: number) =>
    cdp.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: stars === undefined ? [] : [{ x: at(stars).x, y: at(stars).y }],
    });
  await touch("touchStart", 1.2);
  await touch("touchMove", 2.6);
  await touch("touchMove", 4.3);
  await touch("touchEnd");
  await expect(slider).toHaveAttribute("aria-valuenow", "4.5");
});
