import { defineConfig } from "vitest/config";
import { svelte } from "@sveltejs/vite-plugin-svelte";

// Unit tests for pure frontend logic (no WebView, no backend). Run with `npm test`.
// The browser condition loads Svelte's client runtime, so tests named *.svelte.test.ts can run
// effects (with `// @vitest-environment jsdom`).
export default defineConfig({
  resolve: process.env.VITEST ? { conditions: ["browser"] } : undefined,
  plugins: [svelte()],
  test: {
    include: ["tests/**/*.test.ts"],
    environment: "node",
  },
});
