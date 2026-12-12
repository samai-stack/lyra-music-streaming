import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

// Крупные библиотеки — в отдельные чанки: они меняются реже кода приложения и
// кэшируются браузером отдельно. Графики (recharts) сюда не входят: Rollup сам
// выносит их в чанк ленивой страницы статистики, и слушатель их не скачивает.
const vendorChunks: Record<string, string[]> = {
  react: ["react", "react-dom", "react-router", "react-router-dom", "scheduler"],
  query: ["@tanstack/react-query", "zustand"],
  hls: ["hls.js"],
  dnd: ["@dnd-kit/"],
  icons: ["lucide-react"],
};

// base: "./" — чтобы сборка открывалась и с http://, и из Electron (file://).
export default defineConfig({
  base: "./",
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": path.resolve(__dirname, "src") } },
  server: { port: 5173, strictPort: true },
  build: {
    target: "es2022",
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes("node_modules")) return;
          const mod = id.split("node_modules/").pop()!;
          for (const [chunk, prefixes] of Object.entries(vendorChunks)) {
            if (prefixes.some((p) => mod.startsWith(p.endsWith("-") || p.endsWith("/") ? p : p + "/"))) return chunk;
          }
        },
      },
    },
  },
});
