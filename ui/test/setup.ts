// Preloaded by ui/bunfig.toml so modules that expect a browser (dompurify, mermaid) import
// cleanly under `bun test`, which has no window of its own. Happy DOM also replaces Bun's
// network and timer globals; keep Bun's own so tests of the server still see Bun's Request,
// fetch and timers.
import { GlobalRegistrator } from "@happy-dom/global-registrator";

const bunGlobals = [
  "fetch",
  "Request",
  "Response",
  "Headers",
  "WebSocket",
  "FormData",
  "Blob",
  "File",
  "URL",
  "URLSearchParams",
  "AbortController",
  "AbortSignal",
  "setTimeout",
  "setInterval",
  "clearTimeout",
  "clearInterval",
] as const;

const saved = new Map<string, PropertyDescriptor>();
for (const key of bunGlobals) {
  const desc = Object.getOwnPropertyDescriptor(globalThis, key);
  if (desc && desc.value !== undefined) saved.set(key, desc);
}

GlobalRegistrator.register();

for (const [key, desc] of saved) Object.defineProperty(globalThis, key, desc);
