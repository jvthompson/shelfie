import { expect, test, type Page } from "@playwright/test";

const stamp = () => Math.random().toString(36).slice(2, 8);

async function register(page: Page, name: string) {
  await page.goto("/login");
  const create = page.getByRole("button", { name: "Create an account" });
  await expect(create.or(page.getByRole("button", { name: "Create account", exact: true }))).toBeVisible();
  if (await create.isVisible()) await create.click();
  await page.getByLabel("Username").fill(name);
  await page.getByLabel("Email").fill(`${name}@example.com`);
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Create account", exact: true }).click();
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
}

/** Creates a public collection with four items that make every ordering distinguishable. */
async function seed(page: Page, name: string): Promise<number> {
  return page.evaluate(async (collectionName) => {
    const post = async (url: string, body: unknown) => {
      const res = await fetch("/api" + url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!res.ok) throw new Error(`${url}: ${res.status}`);
      return res.json();
    };
    const c = await post("/collections", { name: collectionName, type: "custom", visibility: "public" });
    // Added in this order. "cherry" has no year and no rating; titles mix upper and lower case.
    await post(`/collections/${c.id}/items`, { title: "banana", year: 2001, rating: 3 });
    await post(`/collections/${c.id}/items`, { title: "Apple", year: 1999, rating: 5 });
    await post(`/collections/${c.id}/items`, { title: "cherry" });
    await post(`/collections/${c.id}/items`, { title: "Date", year: 2010, rating: 4.5 });
    return c.id as number;
  }, name);
}

/** The titles currently shown, in on-screen order. */
const shown = (page: Page) => () =>
  page.getByRole("list", { name: "Items" }).getByRole("listitem").locator(".line-clamp-2").allTextContents();

const orderButton = (page: Page) => page.getByRole("button", { name: /Reverse the order/ });
const sortBy = (page: Page) => page.getByRole("combobox", { name: "Sort by" });

test("sort by title, rating, date added and release year, in either direction", async ({ page }) => {
  await register(page, `e2e${stamp()}`);
  const id = await seed(page, "Sort me");
  await page.goto(`/collections/${id}`);
  await expect.poll(shown(page)).toHaveLength(4);

  // Unchanged default: most recently added first.
  await expect(sortBy(page)).toHaveValue("added");
  await expect(orderButton(page)).toContainText("Newest first");
  expect(await shown(page)()).toEqual(["Date", "cherry", "Apple", "banana"]);

  // Date added: the toggle flips it.
  await orderButton(page).click();
  await expect(orderButton(page)).toContainText("Oldest first");
  await expect.poll(shown(page)).toEqual(["banana", "Apple", "cherry", "Date"]);

  // Title: starts A to Z (ignoring case), then Z to A.
  await sortBy(page).selectOption("title");
  await expect(orderButton(page)).toContainText("A → Z");
  await expect.poll(shown(page)).toEqual(["Apple", "banana", "cherry", "Date"]);
  await orderButton(page).click();
  await expect(orderButton(page)).toContainText("Z → A");
  await expect.poll(shown(page)).toEqual(["Date", "cherry", "banana", "Apple"]);

  // Star rating: highest first, then lowest first. The unrated item is last either way.
  await sortBy(page).selectOption("rating");
  await expect(orderButton(page)).toContainText("Highest first");
  await expect.poll(shown(page)).toEqual(["Apple", "Date", "banana", "cherry"]);
  await orderButton(page).click();
  await expect(orderButton(page)).toContainText("Lowest first");
  await expect.poll(shown(page)).toEqual(["banana", "Date", "Apple", "cherry"]);

  // Release year: newest first, then oldest first. The item with no year is last either way.
  await sortBy(page).selectOption("year");
  await expect(orderButton(page)).toContainText("Newest first");
  await expect.poll(shown(page)).toEqual(["Date", "banana", "Apple", "cherry"]);
  await orderButton(page).click();
  await expect(orderButton(page)).toContainText("Oldest first");
  await expect.poll(shown(page)).toEqual(["Apple", "banana", "Date", "cherry"]);

  // Switching field resets to that field's natural direction rather than keeping "oldest first".
  await sortBy(page).selectOption("title");
  await expect(orderButton(page)).toContainText("A → Z");
});

test("the chosen order is remembered per collection, including after a reload", async ({ page }) => {
  await register(page, `e2e${stamp()}`);
  const first = await seed(page, "First");
  const second = await seed(page, "Second");

  await page.goto(`/collections/${first}`);
  await expect.poll(shown(page)).toHaveLength(4);
  await sortBy(page).selectOption("title");
  await orderButton(page).click(); // Z → A
  await expect.poll(shown(page)).toEqual(["Date", "cherry", "banana", "Apple"]);

  await page.reload();
  await expect(sortBy(page)).toHaveValue("title");
  await expect(orderButton(page)).toContainText("Z → A");
  await expect.poll(shown(page)).toEqual(["Date", "cherry", "banana", "Apple"]);

  // A different collection is unaffected and keeps its own default.
  await page.goto(`/collections/${second}`);
  await expect(sortBy(page)).toHaveValue("added");
  await expect(orderButton(page)).toContainText("Newest first");
  await expect.poll(shown(page)).toEqual(["Date", "cherry", "Apple", "banana"]);

  // Moving between collections inside the app (no reload) picks up each one's own choice.
  await page.getByRole("link", { name: /My shelves/ }).first().click();
  await page.getByRole("link", { name: /First/ }).click();
  await expect(sortBy(page)).toHaveValue("title");
  await expect.poll(shown(page)).toEqual(["Date", "cherry", "banana", "Apple"]);
});

test("visitors can sort a public collection too, and never see private items", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);
  const id = await seed(page, "Public sort");
  // A private item that must not appear in any ordering.
  await page.evaluate(async (cid) => {
    await fetch(`/api/collections/${cid}/items`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title: "zzz hidden", year: 2020, rating: 1, visibility: "private" }),
    });
  }, id);

  const anon = await (await browser.newContext({ baseURL })).newPage();
  await anon.goto(`/u/${user}/c/public-sort`);
  await expect.poll(shown(anon)).toEqual(["Date", "cherry", "Apple", "banana"]);

  await sortBy(anon).selectOption("rating");
  await expect.poll(shown(anon)).toEqual(["Apple", "Date", "banana", "cherry"]);
  await orderButton(anon).click();
  await expect.poll(shown(anon)).toEqual(["banana", "Date", "Apple", "cherry"]);

  await sortBy(anon).selectOption("title");
  await orderButton(anon).click();
  await expect.poll(shown(anon)).toEqual(["Date", "cherry", "banana", "Apple"]);
  expect(await anon.getByText("zzz hidden").count()).toBe(0);
  await anon.context().close();
});

test("sorting combines with search", async ({ page }) => {
  await register(page, `e2e${stamp()}`);
  const id = await seed(page, "Search and sort");
  await page.goto(`/collections/${id}`);
  await expect.poll(shown(page)).toHaveLength(4);

  await page.getByRole("searchbox", { name: "Search items" }).fill("a");
  await sortBy(page).selectOption("title");
  await orderButton(page).click(); // Z → A
  // Titles containing "a": Date, banana, Apple (cherry has no "a").
  await expect.poll(shown(page)).toEqual(["Date", "banana", "Apple"]);
});
