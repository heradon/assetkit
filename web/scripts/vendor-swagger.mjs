// Copies Swagger UI assets from node_modules into web/public/swagger-ui so the
// Go binary can embed a self-contained API documentation page.
import { cpSync, mkdirSync, writeFileSync, existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..");
const source = join(root, "node_modules", "swagger-ui-dist");
const target = join(root, "public", "swagger-ui");

if (!existsSync(source)) {
  console.error("swagger-ui-dist is not installed; run pnpm install first");
  process.exit(1);
}

mkdirSync(target, { recursive: true });
for (const file of [
  "swagger-ui-bundle.js",
  "swagger-ui-standalone-preset.js",
  "swagger-ui.css",
  "favicon-32x32.png",
  "favicon-16x16.png",
]) {
  const from = join(source, file);
  if (existsSync(from)) cpSync(from, join(target, file));
}

writeFileSync(
  join(target, "index.html"),
  `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>AssetKit API documentation</title>
  <link rel="stylesheet" href="./swagger-ui.css" />
  <style>body{margin:0;background:#fafafa} .topbar{display:none}</style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="./swagger-ui-bundle.js"></script>
  <script src="./swagger-ui-standalone-preset.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({
        url: "/api/openapi.yaml",
        dom_id: "#swagger-ui",
        deepLinking: true,
        presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
        layout: "StandaloneLayout",
        persistAuthorization: true,
        tryItOutEnabled: true,
      });
    };
  </script>
</body>
</html>
`,
);
console.log("swagger-ui assets copied to public/swagger-ui");
