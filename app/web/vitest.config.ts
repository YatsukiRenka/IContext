import { defineConfig } from "vitest/config";

export default defineConfig({
  envDir: false,
  test: { environment: "node", pool: "threads", include: ["src/**/*.test.ts"] },
});
