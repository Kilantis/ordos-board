import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@kilantis/sienna": fileURLToPath(
        new URL("../design-system/src", import.meta.url),
      ),
    },
    dedupe: ["react", "react-dom"],
  },
  test: {
    // A fixed half-hour offset catches incorrect whole-hour date conversions.
    env: { TZ: "Asia/Kolkata" },
    coverage: {
      provider: "v8",
      include: ["src/**"],
      exclude: [
        "src/**/*.test.ts",
        "src/**/*.test.tsx",
        "src/testing/**",
        "src/main.tsx",
      ],
      reporter: ["text"],
    },
    projects: [
      {
        extends: true,
        test: {
          name: "unit",
          environment: "jsdom",
          include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
          exclude: [
            "**/node_modules/**",
            "**/dist/**",
            "src/**/*.integration.test.ts",
            "src/**/*.integration.test.tsx",
          ],
        },
      },
      {
        extends: true,
        test: {
          name: "integration",
          environment: "jsdom",
          // Allow full-page rendering and asynchronous API updates.
          testTimeout: 20_000,
          include: [
            "src/**/*.integration.test.ts",
            "src/**/*.integration.test.tsx",
          ],
          // Full-page tests run sequentially to bound simulated DOM memory.
          fileParallelism: false,
        },
      },
    ],
  },
});
