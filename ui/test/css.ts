// The stylesheet contract seam: a tiny selector → declaration parser so CSS decisions are
// provable without a browser. Shared by style.test.ts and prose.test.ts.
export type Decls = Map<string, string>;
export type Rules = Map<string, Decls>;

export const parseCSS = (source: string): Rules => {
  const css = source.replace(/\/\*[\s\S]*?\*\//g, "");
  const rules: Rules = new Map();
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const decls: Decls = new Map();
    for (const part of m[2].split(";")) {
      const at = part.indexOf(":");
      if (at < 0) continue;
      decls.set(part.slice(0, at).trim(), part.slice(at + 1).trim());
    }
    for (const selector of m[1].split(",")) {
      const key = selector.trim().replace(/\s+/g, " ");
      const merged = rules.get(key) || new Map<string, string>();
      for (const [prop, value] of decls) merged.set(prop, value);
      rules.set(key, merged);
    }
  }
  return rules;
};

// The body of an at-rule block whose prelude contains `prelude`, so declarations inside a media
// query can go through parseCSS too. Returns "" when no such block is closed.
export const atRule = (source: string, prelude: string): string => {
  const css = source.replace(/\/\*[\s\S]*?\*\//g, "");
  const at = css.indexOf(prelude);
  if (at < 0) return "";
  const open = css.indexOf("{", at + prelude.length);
  if (open < 0) return "";
  let depth = 0;
  for (let i = open; i < css.length; i++) {
    if (css[i] === "{") depth++;
    else if (css[i] === "}") {
      depth--;
      if (depth === 0) return css.slice(open + 1, i);
    }
  }
  return "";
};

// The sheet with the :root token block removed, for scanning raw colour literals in chrome.
export const withoutRoot = (source: string): string =>
  source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/:root\s*\{[^{}]*\}/g, "");

// Selector weight as ids*100 + classes*10 + elements: `#id`, `.class`, `[attr]` and
// `:pseudo`/`::pseudo` all carry class weight, element names one each. Enough to compare a
// scoped chat rule against `.prose` without a browser.
export const specificity = (selector: string): number => {
  const ids = selector.match(/#[\w-]+/g)?.length ?? 0;
  const classes = selector.match(/\.[\w-]+/g)?.length ?? 0;
  const attrs = selector.match(/\[[^\]]*\]/g)?.length ?? 0;
  const pseudos = selector.match(/::?[\w-]+/g)?.length ?? 0;
  const elements = selector
    .replace(/#[\w-]+|\[[^\]]*\]|\.[\w-]+|::?[\w-]+/g, " ")
    .split(/[\s>+~]+/)
    .filter((part) => part.length > 0).length;
  return ids * 100 + (classes + attrs + pseudos) * 10 + elements;
};

// WCAG 2.x contrast ratio between two `#RRGGBB` colours, so AA is asserted from the tokens.
export const contrast = (a: string, b: string): number => {
  const channel = (hex: string, at: number): number => {
    const v = parseInt(hex.slice(at, at + 2), 16) / 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  const luminance = (hex: string): number =>
    0.2126 * channel(hex, 1) + 0.7152 * channel(hex, 3) + 0.0722 * channel(hex, 5);
  const la = luminance(a);
  const lb = luminance(b);
  const hi = la >= lb ? la : lb;
  const lo = la >= lb ? lb : la;
  return (hi + 0.05) / (lo + 0.05);
};
