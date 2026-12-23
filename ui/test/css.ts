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
