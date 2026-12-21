import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { execFileSync } from "node:child_process";

// Keep browser type declarations separate from this Node configuration.
declare const process: { env: Record<string, string | undefined> };

// Sienna, the design system copied into design-system/.
const designSystem = fileURLToPath(
  new URL("../design-system/src", import.meta.url),
);

// Where the board serves its API. Every request the interface makes goes here.
const server = process.env.ORDOS_BOARD_SERVER ?? "http://127.0.0.1:8081";

// Bind shared previews explicitly to a local or VPN address.
const host = process.env.ORDOS_BOARD_HOST ?? "127.0.0.1";
const allowedHosts = [
  host,
  ...(process.env.ORDOS_BOARD_HOSTS ?? "").split(","),
].filter((one) => one !== "");

// Same shape `run.sh`'s build() computes for the Go binary's `-X
// main.version=`: an explicit override, else the short revision with a
// dirty suffix when the tree has uncommitted changes.
function buildVersion(): string {
  if (process.env.ORDOS_BOARD_VERSION) return process.env.ORDOS_BOARD_VERSION;
  try {
    const options = {
      cwd: new URL("..", import.meta.url),
      encoding: "utf8" as const,
    };
    const revision = execFileSync(
      "git",
      ["rev-parse", "--short", "HEAD"],
      options,
    ).trim();
    const dirty = execFileSync(
      "git",
      ["status", "--porcelain"],
      options,
    ).trim();
    return revision + (dirty ? "-dirty" : "");
  } catch {
    return "dev";
  }
}

export default defineConfig({
  base: "/",
  define: {
    "import.meta.env.VITE_BUILD_VERSION": JSON.stringify(buildVersion()),
    "import.meta.env.VITE_BUILD_TIME": JSON.stringify(new Date().toISOString()),
  },
  plugins: [react()],
  resolve: {
    alias: { "@kilantis/sienna": designSystem },
    dedupe: ["react", "react-dom"],
  },
  server: {
    fs: { allow: [fileURLToPath(new URL("..", import.meta.url))] },
    host,
    allowedHosts,
    proxy: {
      "/api": { target: server, changeOrigin: false },
    },
  },
  preview: {
    host,
    allowedHosts,
    proxy: {
      "/api": { target: server, changeOrigin: false },
    },
  },
  build: {
    outDir: "../build/ordos-board/dist",
    emptyOutDir: true,
    assetsDir: "assets",
    // Emit separate assets with content hashes for cache invalidation.
    assetsInlineLimit: 0,
    sourcemap: false,
  },
});
