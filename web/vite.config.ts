import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  // Relative asset URLs keep the bundle portable when the Go binary serves it from any path.
  base: "./",
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  server: {
    // The brand mark is imported from the repo-root assets/logo/ directory,
    // one level above this package, so the dev server must allow serving it.
    fs: { allow: [fileURLToPath(new URL("..", import.meta.url))] },
    proxy: {
      "/api": { target: "http://127.0.0.1:8080", changeOrigin: true },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      output: {
        // Route pages are lazy-loaded in App.tsx, so page-only dependencies
        // (recharts, dnd-kit) land in their async chunks on their own. Do
        // not pin them to named chunks here: a manual chunk is statically
        // imported by the entry and preloaded on every screen.
        // Only React is pinned: it is needed on every screen and its hash
        // stays stable across app releases. Everything else (base-ui,
        // react-query) is left to automatic splitting so components used
        // only by lazy pages are not preloaded on the login screen.
        manualChunks(id) {
          if (id.includes("node_modules/react")) return "vendor";
          return undefined;
        },
      },
    },
  },
});
