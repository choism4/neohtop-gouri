import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";
import { sveltekit } from "@sveltejs/kit/vite";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const host = process.env.TAURI_DEV_HOST;
const useGouri = process.env.GOURI === "1" || process.env.GOURI === "true";
const tauriCompatRoot = path.resolve(__dirname, ".gouri/tauri-compat");

/** @type {Record<string, string>} */
const gouriAliases = useGouri
  ? {
      "@tauri-apps/api/core": path.join(tauriCompatRoot, "core.js"),
      "@tauri-apps/api/event": path.join(tauriCompatRoot, "event.js"),
      "@tauri-apps/api/window": path.join(tauriCompatRoot, "window.js"),
      "@tauri-apps/api/webviewWindow": path.join(
        tauriCompatRoot,
        "webviewWindow.js",
      ),
      "@tauri-apps/api/webview": path.join(tauriCompatRoot, "webview.js"),
      "@tauri-apps/api/app": path.join(tauriCompatRoot, "app.js"),
      "@tauri-apps/api/path": path.join(tauriCompatRoot, "path.js"),
      "@tauri-apps/api": path.join(tauriCompatRoot, "index.js"),
      "@tauri-apps/plugin-os": path.join(tauriCompatRoot, "plugin-os.js"),
      "@tauri-apps/plugin-shell": path.join(tauriCompatRoot, "plugin-shell.js"),
    }
  : {};

// https://vitejs.dev/config/
export default defineConfig(async () => ({
  plugins: [tailwindcss(), sveltekit()],
  resolve: {
    alias: {
      ...gouriAliases,
      $lib: "/src/lib",
    },
  },
  // Vite options tailored for Tauri development and only applied in `tauri dev` or `tauri build`
  //
  // 1. prevent vite from obscuring rust errors
  clearScreen: false,
  // 2. tauri expects a fixed port, fail if that port is not available
  server: {
    port: 1420,
    strictPort: true,
    host: host || false,
    hmr: host
      ? {
          protocol: "ws",
          host,
          port: 1421,
        }
      : undefined,
    watch: {
      // 3. tell vite to ignore watching `src-tauri`
      ignored: ["**/src-tauri/**", "**/gouri-backend/**"],
    },
  },
}));
