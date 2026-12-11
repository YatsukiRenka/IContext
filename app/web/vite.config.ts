import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath, URL } from "node:url";

export default defineConfig(({ mode }) => {
  const app = mode === "client" ? "client" : "server";
  return {
    base: "./",
    envDir: false,
    plugins: [react()],
    build: {
      outDir: `dist/${app}`,
      emptyOutDir: true,
      target: "es2022",
      rollupOptions: {
        input: fileURLToPath(new URL(`./${app}.html`, import.meta.url)),
        external: ["/wails/runtime.js"],
      },
    },
  };
});
