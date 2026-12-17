import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

// Beim Entwickeln kommt /status.json von einem laufenden Dienst: STATUS_DIENST, sonst status.oepnv.net
const DIENST = process.env.STATUS_DIENST || "https://status.oepnv.net";

export default defineConfig(({ mode }) => ({
  plugins: [svelte()],
  resolve: mode === "test" ? { conditions: ["browser"] } : {},
  server: { proxy: { "/status.json": { target: DIENST, changeOrigin: true } } },
  build: { outDir: "dist", assetsInlineLimit: 0 },
  test: { environment: "jsdom" },
}));
