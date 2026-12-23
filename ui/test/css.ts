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

// The sheet with the :root token block removed, for scanning raw colour literals in chrome.
export const withoutRoot = (source: string): string =>
  source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/:root\s*\{[^{}]*\}/g, "");
