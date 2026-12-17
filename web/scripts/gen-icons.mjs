// Renders the PNG app icons (PWA manifest + iOS home screen) from vector artwork using
// the Chromium that Playwright already installs. Run from web/:  node scripts/gen-icons.mjs
import { chromium } from "@playwright/test";
import { fileURLToPath } from "node:url";

const out = (name) => fileURLToPath(new URL(`../public/${name}`, import.meta.url));

// Five book spines on a shelf, drawn in a 64x64 box.
const spines = `
  <rect x="12" y="14" width="8" height="34" rx="1.5" fill="#f59e0b"/>
  <rect x="22" y="10" width="8" height="38" rx="1.5" fill="#fbbf24"/>
  <rect x="32" y="16" width="8" height="32" rx="1.5" fill="#d97706"/>
  <rect x="42" y="12" width="9" height="36" rx="1.5" fill="#fbbf24" transform="rotate(8 46 48)"/>
  <rect x="8" y="48" width="48" height="4" rx="2" fill="#e2e8f0"/>`;

/** bg: "rounded" (transparent corners) or "full" (full-bleed, for maskable/iOS). */
function svg(size, bg, scale) {
  const bgShape =
    bg === "rounded"
      ? `<rect width="64" height="64" rx="14" fill="#0b1020"/>`
      : `<rect width="64" height="64" fill="#0b1020"/>`;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="${size}" height="${size}">
    ${bgShape}<g transform="translate(32 32) scale(${scale}) translate(-32 -32)">${spines}</g></svg>`;
}

const icons = [
  // purpose "any": rounded square, artwork fills it
  ["icon-192.png", 192, "rounded", 1],
  ["icon-512.png", 512, "rounded", 1],
  // purpose "maskable": artwork must stay inside the central safe zone (80% circle)
  ["icon-maskable-512.png", 512, "full", 0.7],
  // iOS rounds the corners itself and wants an opaque square
  ["apple-touch-icon.png", 180, "full", 0.9],
];

const browser = await chromium.launch();
const page = await browser.newPage();
for (const [name, size, bg, scale] of icons) {
  await page.setViewportSize({ width: size, height: size });
  await page.setContent(`<style>html,body{margin:0;background:transparent}svg{display:block}</style>${svg(size, bg, scale)}`);
  await page.screenshot({ path: out(name), omitBackground: true });
  console.log("wrote", name);
}
await browser.close();
