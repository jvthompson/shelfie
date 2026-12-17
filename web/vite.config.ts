/// <reference types="vitest/config" />
import { writeFileSync } from "node:fs";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Vite empties dist/ on every build. The Go binary embeds dist/ and needs at least one
// file there to compile, so recreate the git-tracked placeholder afterwards.
const keepDist = (): Plugin => ({
  name: "keep-dist-placeholder",
  closeBundle() {
    writeFileSync(new URL("./dist/.gitkeep", import.meta.url), "");
  },
});

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist()],
  build: { outDir: "dist", emptyOutDir: true },
  server: { proxy: { "/api": "http://localhost:8080" } },
  test: {
    environment: "jsdom",
    globals: true,
    include: ["src/**/*.test.{ts,tsx}"], // e2e/ is run by Playwright, not Vitest
    setupFiles: ["./src/test-setup.ts"],
  },
});
