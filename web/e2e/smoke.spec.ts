import { expect, test, type Page } from "@playwright/test";

const stamp = () => Math.random().toString(36).slice(2, 8);

async function register(page: Page, name: string) {
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // signed-out users are sent to sign in
  // The first account on a fresh server has no "create an account" link (setup mode).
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

// New items open on a metadata search when the collection type has sources configured;
// choose manual entry so these tests don't depend on which providers a server has.
async function skipSearchStep(page: Page) {
  const manual = page.getByRole("button", { name: /Enter it manually/ });
  await expect(page.getByLabel("Title").or(manual)).toBeVisible();
  if (await manual.isVisible()) await manual.click();
}

// 1x1 PNG
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  "base64",
);

test("dark by default, theme toggle persists", async ({ page }) => {
  await page.goto("/login");
  await expect(page.locator("html")).toHaveClass(/dark/);
  await page.getByRole("button", { name: "Switch to light mode" }).click();
  await expect(page.locator("html")).not.toHaveClass(/dark/);
  await page.reload();
  await expect(page.locator("html")).not.toHaveClass(/dark/);
  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await expect(page.locator("html")).toHaveClass(/dark/);
});

test("collections, half-star rating, and public/private visibility", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);

  // Create a public collection.
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Favorite Films");
  await page.getByLabel("Type").selectOption("movie");
  await page.getByLabel("Who can see it?").selectOption("public");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { name: /Favorite Films/ })).toBeVisible();

  // Add an item with a 3.5 star rating (left half of the 4th star).
  await page.getByRole("button", { name: "+ Add item" }).click();
  await skipSearchStep(page);
  await page.getByLabel("Title").fill("Alien");
  await page.getByRole("button", { name: "3.5 stars" }).click();
  await expect(page.getByRole("slider", { name: "Rating" })).toHaveAttribute("aria-valuenow", "3.5");
  await page.getByLabel("Notes").fill("my private thoughts");
  await page.getByRole("button", { name: "Save" }).click();
  const card = page.getByRole("button", { name: /Alien/ });
  await expect(card).toBeVisible();
  await expect(card.getByRole("img", { name: "3.5 out of 5 stars" })).toBeVisible();

  // A logged-out visitor can see the public collection, but not the notes.
  const anon = await (await browser.newContext({ baseURL })).newPage();
  await anon.goto(`/u/${user}/c/favorite-films`);
  await expect(anon.getByRole("link", { name: /Alien/ })).toBeVisible();
  await anon.getByRole("link", { name: /Alien/ }).click();
  await expect(anon.getByRole("heading", { name: "Alien" })).toBeVisible();
  await expect(anon.getByText("my private thoughts")).toHaveCount(0);
  const itemUrl = anon.url();

  // Mark the item private: it disappears for the visitor, stays for the owner.
  await card.click();
  await page.getByRole("dialog").getByLabel("Visibility").selectOption("private");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(card).toBeVisible();
  await anon.goto(itemUrl);
  await expect(anon.getByRole("heading", { name: "Not found" })).toBeVisible();
  await anon.goto(`/u/${user}/c/favorite-films`);
  await expect(anon.getByRole("link", { name: /Alien/ })).toHaveCount(0);

  // Make the whole collection private: the page itself becomes a 404 for visitors.
  await page.getByRole("combobox", { name: "Collection visibility" }).selectOption("private");
  await anon.reload();
  await expect(anon.getByRole("heading", { name: "Not found" })).toBeVisible();
  await anon.context().close();
});

test("mobile layout shows the bottom navigation", async ({ page, isMobile }) => {
  test.skip(!isMobile, "mobile only");
  await register(page, `e2e${stamp()}`);
  const nav = page.getByRole("navigation", { name: "Main" }).last();
  await expect(nav).toBeVisible();
  await expect(nav.getByRole("link", { name: /Shelves/ })).toBeVisible();
  // No horizontal scrolling on a phone.
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(overflow).toBe(false);
});

test("upload a cover for a manually added item", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Odds and ends");
  await page.getByLabel("Type").selectOption("custom"); // no metadata sources: straight to the form
  await page.getByLabel("Who can see it?").selectOption("public");
  await page.getByRole("button", { name: "Create", exact: true }).click();

  await page.getByRole("button", { name: "+ Add item" }).click();
  await page.getByLabel("Title").fill("Mystery box");
  await page.getByLabel("Upload cover image").setInputFiles({ name: "cover.png", mimeType: "image/png", buffer: PNG });
  await expect(page.getByRole("img", { name: /Cover of Mystery box/ })).toBeVisible();
  await page.getByRole("button", { name: "Save" }).click();

  // The card shows an image served by this server, and visitors can load it too.
  const img = page.getByRole("button", { name: /Mystery box/ }).locator("img");
  await expect(img).toBeVisible();
  await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);

  const anon = await (await browser.newContext({ baseURL })).newPage();
  await anon.goto(`/u/${user}/c/odds-and-ends`);
  const pubImg = anon.getByRole("link", { name: /Mystery box/ }).locator("img");
  await expect(pubImg).toBeVisible();
  await expect.poll(() => pubImg.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);

  // Making the item private hides the cover from visitors as well.
  const src = await pubImg.getAttribute("src");
  await page.getByRole("button", { name: /Mystery box/ }).click();
  await page.getByRole("dialog").getByLabel("Visibility").selectOption("private");
  await page.getByRole("button", { name: "Save" }).click();
  await expect.poll(async () => (await anon.request.get(src!)).status()).toBe(404);
  await anon.context().close();
});

// Hits the real TMDB/Open Library/IGDB APIs, so it only runs on request: E2E_LIVE=1
test("search a provider, pick a result, and its cover is cached", async ({ page }) => {
  test.skip(!process.env.E2E_LIVE, "set E2E_LIVE=1 to call the real metadata providers");
  const cspViolations: string[] = [];
  page.on("console", (m) => /content security policy/i.test(m.text()) && cspViolations.push(m.text()));
  await register(page, `e2e${stamp()}`);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Live films");
  await page.getByLabel("Type").selectOption("movie");
  await page.getByRole("button", { name: "Create", exact: true }).click();

  await page.getByRole("button", { name: "+ Add item" }).click();
  await page.getByLabel("Search for an item").fill("Alien 1979");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  const results = page.getByRole("list", { name: "Search results" });
  await expect(results).toBeVisible();
  // Thumbnails come straight from the provider's image host, so the CSP must allow it.
  await expect.poll(() => results.locator("img").first().evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
  await results.getByRole("button", { name: "Alien (1979)" }).click();
  // The sidebar shows the details (the director comes from a second, details request).
  const side = page.getByRole("complementary", { name: "Details" });
  await expect(side).toContainText("Ridley Scott");
  await side.getByRole("button", { name: "Add this one" }).click();

  await expect(page.getByLabel("Title")).toHaveValue("Alien");
  await expect(page.getByLabel("Year")).toHaveValue("1979");
  await page.getByRole("button", { name: "Save" }).click();

  const card = page.getByRole("button", { name: /Alien/ });
  await expect(card).toContainText("Ridley Scott"); // the director comes from the details call
  const img = card.locator("img");
  await expect(img).toHaveAttribute("src", /^\/api\/items\/\d+\/cover\?v=/); // served by us, not hotlinked
  await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(100);
  expect(cspViolations).toEqual([]);
});
