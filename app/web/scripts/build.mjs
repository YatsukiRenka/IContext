import { copyFile } from "node:fs/promises";
import { build } from "vite";

for (const app of ["server", "client"]) {
  await build({ mode: app });
  await copyFile(
    new URL(`../dist/${app}/${app}.html`, import.meta.url),
    new URL(`../dist/${app}/index.html`, import.meta.url),
  );
}
