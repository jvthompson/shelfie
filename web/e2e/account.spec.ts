import { deflateSync } from "node:zlib";
import { expect, test, type Locator, type Page } from "@playwright/test";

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

// ---- a tiny PNG encoder, so the tests can upload a real, non-square picture ----
function crc32(buf: Buffer): number {
  let crc = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    crc ^= buf[i];
    for (let k = 0; k < 8; k++) crc = crc & 1 ? (crc >>> 1) ^ 0xedb88320 : crc >>> 1;
  }
  return (crc ^ 0xffffffff) >>> 0;
}
function chunk(type: string, data: Buffer): Buffer {
  const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body));
  return Buffer.concat([len, body, crc]);
}
/** A w×h RGB PNG: left third red, middle third green, right third blue. */
function stripedPng(w: number, h: number): Buffer {
  const rows: Buffer[] = [];
  for (let y = 0; y < h; y++) {
    const row = Buffer.alloc(1 + w * 3); // leading 0 = no filter
    for (let x = 0; x < w; x++) {
      const [r, g, b] = x < w / 3 ? [220, 30, 30] : x < (2 * w) / 3 ? [30, 200, 30] : [30, 30, 220];
      row.set([r, g, b], 1 + x * 3);
    }
    rows.push(row);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([
    Buffer.from("\x89PNG\r\n\x1a\n", "latin1"),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(Buffer.concat(rows))),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}
const PHOTO = { name: "me.png", mimeType: "image/png", buffer: stripedPng(600, 300) };

/** True if a click on this element's centre lands on it, but a click near its square corner falls through. */
async function isRound(el: Locator): Promise<boolean> {
  const box = (await el.boundingBox())!;
  const hit = (dx: number, dy: number) =>
    el.evaluate((node, p) => {
      const top = document.elementFromPoint(p.x, p.y);
      return !!top && node.contains(top);
    }, { x: box.x + dx, y: box.y + dy });
  const centre = await hit(box.width / 2, box.height / 2);
  const corners = await Promise.all([hit(2, 2), hit(box.width - 2, 2), hit(2, box.height - 2), hit(box.width - 2, box.height - 2)]);
  return centre && corners.every((inside) => !inside);
}

const naturalSize = (img: Locator) => img.evaluate((el: HTMLImageElement) => [el.naturalWidth, el.naturalHeight]);

test("a display name replaces the username across the app", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);
  await page.goto("/settings");
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();

  await page.getByLabel("Display name").fill("Alice Liddell");
  await page.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Name saved." })).toBeVisible();

  await page.getByRole("link", { name: "My public profile" }).or(page.getByRole("link", { name: "Profile" })).first().click();
  await expect(page.getByRole("heading", { name: "Alice Liddell’s shelves" })).toBeVisible();
  await expect(page.getByText(`@${user}`)).toBeVisible();

  // Visitors see it too, and never the email address.
  const anon = await (await browser.newContext({ baseURL })).newPage();
  await anon.goto(`/u/${user}`);
  await expect(anon.getByRole("heading", { name: "Alice Liddell’s shelves" })).toBeVisible();
  expect(await anon.content()).not.toContain(`${user}@example.com`);
  await anon.context().close();

  // Clearing it goes back to the username.
  await page.goto("/settings");
  await page.getByLabel("Display name").fill("");
  await page.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Name saved." })).toBeVisible();
  await page.goto(`/u/${user}`);
  await expect(page.getByRole("heading", { name: `${user}’s shelves` })).toBeVisible();
});

test("an avatar is cropped to a circle and shown wherever their collections are", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);
  await page.getByRole("button", { name: "+ New collection" }).first().click();
  await page.getByLabel("Name").fill("Shelf");
  await page.getByLabel("Type").selectOption("custom");
  await page.getByLabel("Who can see it?").selectOption("public");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { name: /Shelf/ })).toBeVisible();

  // Before uploading anything the header shows the initial.
  await page.goto("/settings");
  const avatar = page.getByRole("img", { name: "Your avatar" });
  await expect(avatar).toContainText(user[0].toUpperCase());
  await expect(avatar.locator("img")).toHaveCount(0);

  await page.getByLabel("Upload avatar image").setInputFiles(PHOTO);
  await expect(page.getByRole("status").filter({ hasText: "Photo updated." })).toBeVisible();
  const picture = avatar.locator("img");
  await expect(picture).toHaveAttribute("src", new RegExp(`^/api/u/${user}/avatar\\?v=`));
  await expect.poll(() => naturalSize(picture)).toEqual([256, 256]); // a 600x300 photo, cropped square

  // The picture is masked to a circle: the square's corners are not part of the avatar.
  expect(await isRound(avatar)).toBe(true);

  // The header, dashboard, and the collection page all show it.
  const header = page.getByRole("link", { name: "Account settings" }).locator("img");
  await expect(header).toBeVisible();
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
  await expect(page.locator("[data-avatar] img").first()).toBeVisible();
  await page.locator('a[href^="/collections/"]').first().click();
  await expect(page.getByRole("heading", { name: /Shelf/ })).toBeVisible();
  const chip = page.getByRole("link", { name: user }).locator("[data-avatar] img");
  await expect(chip).toBeVisible();
  await expect.poll(() => naturalSize(chip)).toEqual([256, 256]);

  // A visitor sees it on the profile, the public collection, and can fetch the image directly.
  const anon = await (await browser.newContext({ baseURL })).newPage();
  await anon.goto(`/u/${user}`);
  const big = anon.locator("[data-avatar] img").first();
  await expect(big).toBeVisible();
  const src = (await big.getAttribute("src"))!;
  const res = await anon.request.get(src);
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toBe("image/jpeg");
  expect(res.headers()["cache-control"]).toContain("immutable");
  await anon.goto(`/u/${user}/c/shelf`);
  await expect(anon.getByRole("link", { name: new RegExp(`${user}’s shelves`) }).locator("[data-avatar] img")).toBeVisible();
  expect(await isRound(anon.locator("[data-avatar]").first())).toBe(true);

  // Removing it brings back the initial, and the image is gone for everyone.
  await page.goto("/settings");
  await page.getByRole("button", { name: "Remove photo" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Photo removed." })).toBeVisible();
  await expect(avatar.locator("img")).toHaveCount(0);
  await expect(avatar).toContainText(user[0].toUpperCase());
  expect((await anon.request.get(src)).status()).toBe(404);
  await anon.context().close();
});

test("an upload that isn't an image is refused with a clear message", async ({ page }) => {
  await register(page, `e2e${stamp()}`);
  await page.goto("/settings");
  await page.getByLabel("Upload avatar image").setInputFiles({
    name: "evil.png",
    mimeType: "image/png",
    buffer: Buffer.from("<html><script>alert(1)</script></html>"),
  });
  await expect(page.getByRole("alert").filter({ hasText: /not a supported image/ })).toBeVisible();
  await expect(page.getByRole("img", { name: "Your avatar" }).locator("img")).toHaveCount(0);
});

test("changing the password signs out other devices; the old password stops working", async ({ page, browser, baseURL }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);

  // A second device, signed in as the same person.
  const phoneCtx = await browser.newContext({ baseURL });
  const phone = await phoneCtx.newPage();
  await phone.goto("/login");
  await phone.getByLabel("Username or email").fill(user);
  await phone.getByLabel("Password").fill("password123");
  await phone.getByRole("button", { name: "Sign in" }).last().click();
  await expect(phone.getByRole("heading", { name: "My shelves" })).toBeVisible();

  await page.goto("/settings");
  const form = page.getByRole("region", { name: "Password" });
  await form.getByLabel("Current password").fill("wrong-password");
  await form.getByLabel(/^New password/).fill("brand-new-pass");
  await form.getByLabel("Confirm new password").fill("brand-new-pass");
  await form.getByRole("button", { name: "Change password" }).click();
  await expect(form.getByRole("alert")).toContainText("current password is incorrect");

  await form.getByLabel("Current password").fill("password123");
  await form.getByRole("button", { name: "Change password" }).click();
  await expect(form.getByRole("status")).toContainText("signed out on your other devices");

  // This browser stays signed in; the other device is signed out.
  await page.reload();
  await expect(page.getByRole("heading", { name: "Settings" })).toBeVisible();
  await phone.reload();
  await expect(phone).toHaveURL(/\/login$/);
  await phoneCtx.close();

  // The old password no longer signs in; the new one does.
  await page.getByRole("button", { name: "Sign out" }).first().click();
  await expect(page).toHaveURL(/\/login$/);
  await page.getByLabel("Username or email").fill(user);
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Sign in" }).last().click();
  await expect(page.getByRole("alert")).toContainText("invalid username or password");
  await page.getByLabel("Password").fill("brand-new-pass");
  await page.getByRole("button", { name: "Sign in" }).last().click();
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
});

test("changing the email needs the password, and the new address signs in", async ({ page }) => {
  const user = `e2e${stamp()}`;
  await register(page, user);
  await page.goto("/settings");
  const card = page.getByRole("region", { name: "Email address" });
  const change = card.getByRole("button", { name: "Change email" });
  await expect(change).toBeDisabled(); // nothing changed

  await card.getByLabel("Email", { exact: true }).fill(`${user}.new@example.com`);
  await expect(change).toBeDisabled(); // needs the password too
  await card.getByLabel("Confirm with your password").fill("not-my-password");
  await change.click();
  await expect(card.getByRole("alert")).toContainText("current password is incorrect");

  await card.getByLabel("Confirm with your password").fill("password123");
  await change.click();
  await expect(card.getByRole("status")).toContainText("Email address updated.");
  await expect(card.getByLabel("Confirm with your password")).toHaveValue("");

  await page.getByRole("button", { name: "Sign out" }).first().click();
  await page.getByLabel("Username or email").fill(`${user}.new@example.com`);
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Sign in" }).last().click();
  await expect(page.getByRole("heading", { name: "My shelves" })).toBeVisible();
});
