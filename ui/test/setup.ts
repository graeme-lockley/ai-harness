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

GlobalRegistrator.register({ settings: { disableIframePageLoading: true } });

for (const [key, desc] of saved) Object.defineProperty(globalThis, key, desc);

// Happy DOM's NodeIterator delegates to TreeWalker, which returns nothing more once the
// current node has been removed from the tree. DOMPurify strips a disallowed tag by removing
// it and expects the walk to continue, so snapshot the visible nodes up front: DOMPurify only
// removes or unwraps nodes, it never adds any.
const iterator = (root: Node, whatToShow = 0xffffffff, filter: NodeFilter | null = null) => {
  const nodes: Node[] = [];
  const accept = (n: Node) => (n.nodeType & whatToShow) !== 0 && (!filter || filter.acceptNode(n) === NodeFilter.FILTER_ACCEPT);
  const collect = (n: Node) => { if (accept(n)) nodes.push(n); for (const child of Array.from(n.childNodes)) collect(child); };
  collect(root);
  let i = 0;
  return { nextNode: () => nodes[i++] ?? null };
};
Object.getPrototypeOf(document).createNodeIterator = iterator;
