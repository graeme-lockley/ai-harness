// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify before it reaches the DOM.
// `#tab-plan`, `#tab-body`, transcript/thought markdown and the file tab markdown view are
// the sanitised sinks; the raw edit textarea shows `c.file` untouched.
import { marked } from "marked";
import DOMPurify from "dompurify";

const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// Sanitiser policy for rendered card markdown, in one place. `class` is listed explicitly
// because the Mermaid renderer override emits `<pre class="mermaid">` and `mermaid.run`
// selects them via `#tab-plan pre.mermaid` and `#tab-body pre.mermaid`.
export const PURIFY = {
  USE_PROFILES: { html: true },
  ADD_ATTR: ["class"],
  FORBID_TAGS: ["style", "form", "iframe", "object", "embed"],
  FORBID_ATTR: ["style"],
};

export function renderMarkdown(md) {
  const renderer = new marked.Renderer();
  const code = renderer.code.bind(renderer);
  renderer.code = (src, lang, escaped) => lang === "mermaid" ? `<pre class="mermaid">${esc(src)}</pre>` : code(src, lang, escaped);
  return DOMPurify.sanitize(marked.parse(md || "", { renderer, gfm: true }), PURIFY);
}
