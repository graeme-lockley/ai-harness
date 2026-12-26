// Web UI for ai-harness: serves the static page and forwards /api/* and /ws/* to the harness
// server unchanged, so the browser talks to one origin (the harness sends no CORS headers).
import indexHTML from "./public/index.html" with { type: "text" };
import appJS from "./public/app.js" with { type: "text" };
import mermaidJS from "./public/mermaid.js" with { type: "text" };
import editorJS from "./public/editor.js" with { type: "text" };
import styleCSS from "./public/style.css" with { type: "text" };
import fontFile from "./public/font.woff2" with { type: "file" };
import proseCSS from "./public/prose.css" with { type: "text" };
import { makeGuard } from "./guard";
import { makeHandler, type Assets, type Link } from "./handler";

const upstream = process.env.HARNESS_ADDR || "127.0.0.1:8741";
const port = Number(process.env.PORT || 8742);
const guard = makeGuard(port, []);

const assets: Assets = {
  "/": [indexHTML, "text/html; charset=utf-8"],
  "/index.html": [indexHTML, "text/html; charset=utf-8"],
  "/app.js": [appJS, "text/javascript; charset=utf-8"],
  "/mermaid.js": [mermaidJS, "text/javascript; charset=utf-8"],
  "/editor.js": [editorJS, "text/javascript; charset=utf-8"],
  "/style.css": [styleCSS, "text/css; charset=utf-8"],
  "/font.woff2": [await Bun.file(fontFile).bytes(), "font/woff2"],
  "/prose.css": [proseCSS, "text/css; charset=utf-8"],
};

Bun.serve<Link>({
  port,
  hostname: "127.0.0.1",
  ...makeHandler(upstream, guard, assets, { pid: process.pid, port, upstream }),
});

console.log(`harness ui on http://127.0.0.1:${port} -> ${upstream}`);
