// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify before it reaches the DOM.
// `#tab-plan`, `#tab-body`, transcript/thought markdown and the file tab markdown view are
// the sanitised sinks; the raw edit textarea shows `c.file` untouched.
import { marked } from "marked";
import DOMPurify from "dompurify";
import { dirHref, fileHref } from "./filelinks.js";
import { resolveLinkTarget, uniqueHeadingId } from "./mdlinks.js";

const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// Sanitiser policy for rendered card markdown, in one place. `class` is listed explicitly
// because the Mermaid renderer override emits `<pre class="mermaid">` and `mermaid.run`
// selects them via `#tab-plan pre.mermaid` and `#tab-body pre.mermaid`. `data-anchor`
// carries the heading slug for file-tab relative links without putting a fragment in the
// `#file/` href.
export const PURIFY = {
  USE_PROFILES: { html: true },
  ADD_ATTR: ["class", "data-anchor"],
  FORBID_TAGS: ["style", "form", "iframe", "object", "embed"],
  FORBID_ATTR: ["style"],
};

// DOMPurify's clobbering guard drops `id` values that collide with document properties
// (`title`, `body`, ...). Heading ids are our own slugs, so the headingIds render carries
// them through a `data-heading-id` attribute and restores the id for the headings it
// emitted. The hook is installed only for that sanitize call, so the default sink (card
// bodies, transcripts) never promotes a `data-heading-id` attribute from raw HTML.
const headingIdRestorer = (ids) => (node) => {
  if (!/^H[1-6]$/.test(node.tagName || "")) return;
  const id = node.getAttribute?.("data-heading-id");
  if (!id || !ids.has(id)) return;
  node.setAttribute("id", id);
  node.removeAttribute("data-heading-id");
};

export function renderMarkdown(md, { basePath = "", headingIds = false } = {}) {
  const renderer = new marked.Renderer();
  const code = renderer.code.bind(renderer);
  renderer.code = (src, lang, escaped) => lang === "mermaid" ? `<pre class="mermaid">${esc(src)}</pre>` : code(src, lang, escaped);

  if (basePath) {
    const link = renderer.link.bind(renderer);
    renderer.link = (href, title, text) => {
      const target = resolveLinkTarget(href, basePath);
      if (target.kind === "keep") return link(href, title, text);
      if (target.kind === "invalid") return text;
      if (target.kind === "file") {
        let out = `<a href="${esc(fileHref(target.path))}"`;
        if (target.anchor) out += ` data-anchor="${esc(target.anchor)}"`;
        if (title) out += ` title="${title}"`;
        return `${out}>${text}</a>`;
      }
      let out = `<a href="${esc(dirHref(target.path))}"`;
      if (title) out += ` title="${title}"`;
      return `${out}>${text}</a>`;
    };
  }

  const headingIdsEmitted = new Set();
  if (headingIds) {
    const seen = new Map();
    renderer.heading = (text, level, raw) => {
      const id = uniqueHeadingId(raw, seen);
      headingIdsEmitted.add(id);
      return `<h${level} id="${esc(id)}" data-heading-id="${esc(id)}">${text}</h${level}>\n`;
    };
  }

  const html = marked.parse(md || "", { renderer, gfm: true });
  if (!headingIds) return DOMPurify.sanitize(html, PURIFY);
  const hook = headingIdRestorer(headingIdsEmitted);
  DOMPurify.addHook("afterSanitizeAttributes", hook);
  try {
    return DOMPurify.sanitize(html, PURIFY);
  } finally {
    DOMPurify.removeHook("afterSanitizeAttributes", hook);
  }
}
