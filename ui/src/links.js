import { depMatch } from "./html.js";

// linkifyCardIds(md, index)
// Replaces full GUIDs and >=8-char hex prefixes that depMatch resolves to exactly one card with
// [<token>](#card/<full-id>).
// Leaves ambiguous, unresolved and non-card tokens as text.
// Skips tokens inside fenced code blocks, inline code spans and URLs.
export function linkifyCardIds(md = "", index = new Map()) {
  if (typeof md !== "string" || !md) return "";

  // Split markdown into tokens/segments preserving code blocks, code spans, URLs, and normal text.
  // Fenced code blocks: ```...``` or ~~~...~~~
  // Inline code: `...`
  // Markdown links or bare URLs: \[...\]\(...\) or https?://\S+
  // Card ID hex pattern: \b[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})?\b
  // or standalone hex prefix >= 8 chars: \b[0-9a-fA-F]{8,32}\b

  // We can tokenise using a regex matching protected zones first:
  // 1. Fenced code: (```[\s\S]*?```|~~~[\s\S]*?~~~)
  // 2. Inline code: (`+[^`]+`+)
  // 3. Markdown links: (\[[^\]]*\]\([^)]*\))
  // 4. Raw URLs: (https?:\/\/[^\s<)]+)
  // 5. Plain text chunks

  const protectedPattern = /(```[\s\S]*?```|~~~[\s\S]*?~~~|`+[^`]+`+|\[[^\]]*\]\([^)]*\)|https?:\/\/[^\s<)]+)/g;

  const parts = [];
  let lastIndex = 0;
  let match;

  while ((match = protectedPattern.exec(md)) !== null) {
    if (match.index > lastIndex) {
      parts.push({ text: md.slice(lastIndex, match.index), isProtected: false });
    }
    parts.push({ text: match[0], isProtected: true });
    lastIndex = match.index + match[0].length;
  }
  if (lastIndex < md.length) {
    parts.push({ text: md.slice(lastIndex), isProtected: false });
  }

  // Regex for candidate card ID:
  // Full UUID: [0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}
  // OR hex prefix >= 8 chars: [0-9a-fA-F]{8,36}
  const idRegex = /\b([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})?|[0-9a-fA-F]{8,32})\b/g;

  const replaceInText = (text) => {
    return text.replace(idRegex, (token) => {
      // Check depMatch
      const [resolvedId, cardRef] = depMatch(token, index);
      if (resolvedId && cardRef) {
        return `[${token}](#card/${resolvedId})`;
      }
      return token;
    });
  };

  return parts
    .map((part) => (part.isProtected ? part.text : replaceInText(part.text)))
    .join("");
}
