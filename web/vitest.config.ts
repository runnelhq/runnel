import { defineConfig } from "vitest/config";

// Unit tests of the editor's logic (Q-EditorTests): plain functions, run in Node without a
// browser and without the plugins of vite.config.ts. The editor itself is tested end to end
// with Playwright (e2e/).
export default defineConfig({
  test: {
    include: ["src/**/*.test.ts", "lint/**/*.test.ts"],
    environment: "node",
  },
});
