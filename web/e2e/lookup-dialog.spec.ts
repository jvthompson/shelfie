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

/** A 2:3 placeholder "poster" as a data: URI (the CSP allows data: images). */
const poster = (label: string, hue: number) =>
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="300"><rect width="200" height="300" fill="hsl(${hue} 60% 40%)"/><text x="100" y="160" font-size="28" fill="white" text-anchor="middle">${label}</text></svg>`,
  );

const TITLES = ["Alien", "Aliens", "Alien 3", "Alien Resurrection", "Prometheus", "Covenant", "Romulus", "Predator", "Predators", "The Thing", "Event Horizon", "Life", "Super 8", "Arrival"];
const results = TITLES.map((title, i) => ({
  provider: "tmdb", id: `movie:${100 + i}`, type: "movie", title, year: 1979 + i, creator: "",
  summary: `Short blurb for ${title}.`, coverUrl: poster(title, i * 25),
}));

/** Replaces the metadata API with canned data so the test needs no keys or network. */
async function mockProviders(page: Page) {
  await page.route(/\/api\/lookup\/config$/, (r) =>
    r.fulfill({ json: { book: [], movie: [{ name: "tmdb", label: "TMDB" }], game: [] } }),
  );
  await page.route(/\/api\/lookup\?/, (r) => r.fulfill({ json: { results, errors: [] } }));
  await page.route(/\/api\/lookup\/details\?/, (r) => {
    const id = new URL(r.request().url()).searchParams.get("id")!;
    const t = results.find((x) => x.id === id)!;
    return r.fulfill({
      json: {
        provider: "tmdb", id, type: "movie", title: t.title, year: t.year, creator: `Director of ${t.title}`,
        metadata: { runtime: 117, genres: ["Horror", "Science Fiction"], description: `Full description of ${t.title}.` },
      },
    });
  });
}

test("add-item search: cover grid, details sidebar, and add", async ({ page, isMobile }) => {
  await mockProviders(page);
  await register(page, `e2e${stamp()}`);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Sci-fi");
  await page.getByLabel("Type").selectOption("movie");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByRole("button", { name: "+ Add item" }).click();

  const dialog = page.getByRole("dialog");
  const viewport = page.viewportSize()!;

  // The search step is the wide layout (on a desktop; phones always fill the width).
  await page.getByLabel("Search for an item").fill("alien");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  const list = page.getByRole("list", { name: "Search results" });
  await expect(list.getByRole("button")).toHaveCount(TITLES.length);
  const wideWidth = (await dialog.boundingBox())!.width;
  if (!isMobile) expect(wideWidth).toBeGreaterThan(800);

  // Covers are shown large, with only the title beneath each.
  const first = list.getByRole("button").first();
  await expect(first.locator("img")).toBeVisible();
  const tile = (await first.boundingBox())!;
  expect(tile.height).toBeGreaterThan(tile.width * 1.4); // portrait cover plus title
  expect(tile.width).toBeGreaterThan(100);
  await expect(first).not.toContainText("1979");

  // The grid scrolls on its own; there's no sidebar until something is selected.
  expect(await list.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
  await expect(page.getByRole("complementary", { name: "Details" })).toHaveCount(0);

  // Selecting a title opens the sidebar with its details.
  await list.getByRole("button", { name: "Aliens (1980)" }).click();
  const side = page.getByRole("complementary", { name: "Details" });
  await expect(side.getByRole("heading", { name: "Aliens" })).toBeVisible();
  await expect(side).toContainText("Director of Aliens");
  await expect(side).toContainText("1h 57m");
  await expect(side).toContainText("Horror");
  await expect(side).toContainText("Full description of Aliens.");
  await expect(side).toContainText("Source: TMDB");
  await expect(side.getByRole("button", { name: "Add this one" })).toBeVisible();

  // Desktop: the sidebar is to the right of the grid. Phone: it stacks below it. Both rectangles
  // are read in one instant: on a phone the page smooth-scrolls the sidebar into view, and two
  // separate measurements could straddle that animation.
  await expect.poll(async () => {
    const { lb, sb } = await page.evaluate(() => {
      const l = document.querySelector('[aria-label="Search results"]')!.getBoundingClientRect();
      const s = document.querySelector('aside[aria-label="Details"]')!.getBoundingClientRect();
      return { lb: { x: l.x, y: l.y, w: l.width, h: l.height }, sb: { x: s.x, y: s.y, w: s.width, h: s.height } };
    });
    if (isMobile) return sb.y >= lb.y + lb.h - 2; // stacked below
    return sb.x >= lb.x + lb.w - 2 && Math.abs(sb.y - lb.y) < 40 && sb.x + sb.w <= viewport.width; // right, top-aligned, on screen
  }).toBe(true);
  if (isMobile) {
    expect(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)).toBe(false);
  }

  // Choosing a different title swaps the sidebar.
  await list.getByRole("button", { name: "Predator (1986)" }).click();
  await expect(side.getByRole("heading", { name: "Predator" })).toBeVisible();
  await expect(side).toContainText("Director of Predator");
  await expect(list.getByRole("button", { name: "Predator (1986)" })).toHaveAttribute("aria-pressed", "true");
  await expect(list.getByRole("button", { name: "Aliens (1980)" })).toHaveAttribute("aria-pressed", "false");

  // "Add this one" goes to the form with everything prefilled, and the dialog narrows again.
  await side.getByRole("button", { name: "Add this one" }).click();
  await expect(page.getByLabel("Title")).toHaveValue("Predator");
  await expect(page.getByLabel("Director")).toHaveValue("Director of Predator");
  await expect(page.getByLabel("Year")).toHaveValue("1986");
  if (!isMobile) await expect.poll(async () => (await dialog.boundingBox())!.width).toBeLessThan(600);

  // Going back returns to the same results and selection (nothing is re-searched).
  await page.getByRole("button", { name: "← Back to search" }).click();
  await expect(list.getByRole("button")).toHaveCount(TITLES.length);
  await expect(list.getByRole("button", { name: "Predator (1986)" })).toHaveAttribute("aria-pressed", "true");
  await expect(side.getByRole("heading", { name: "Predator" })).toBeVisible();
  if (!isMobile) expect((await dialog.boundingBox())!.width).toBeGreaterThan(800);
});

test("add-item search works with the keyboard", async ({ page }) => {
  await mockProviders(page);
  await register(page, `e2e${stamp()}`);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Keys");
  await page.getByLabel("Type").selectOption("movie");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByRole("button", { name: "+ Add item" }).click();

  await page.getByLabel("Search for an item").fill("alien");
  await page.keyboard.press("Enter");
  const list = page.getByRole("list", { name: "Search results" });
  await expect(list.getByRole("button")).toHaveCount(TITLES.length);
  const tile = list.getByRole("button", { name: "Alien 3 (1981)" });
  await tile.focus();
  await page.keyboard.press("Enter"); // a tile is a real button: Enter selects it
  await expect(page.getByRole("complementary", { name: "Details" }).getByRole("heading", { name: "Alien 3" })).toBeVisible();
  await expect(tile).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Escape"); // the dialog closes from the keyboard
  await expect(page.getByRole("dialog")).toBeHidden();
});
