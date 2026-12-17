import { expect, test, type Page } from "@playwright/test";

const stamp = () => Math.random().toString(36).slice(2, 8);

async function register(page: Page, name: string) {
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // signed-out users are sent to sign in
  // The first account on a fresh server has no "create an account" link (setup mode).
  const create = page.getByRole("button", { name: "Create an account" });
  if (await create.isVisible().catch(() => false)) await create.click();
  await page.getByLabel("Username").fill(name);
  await page.getByLabel("Email").fill(`${name}@example.com`);
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
}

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
