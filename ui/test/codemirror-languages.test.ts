import { describe, expect, test } from "bun:test";
import { extensionForLanguage } from "../src/codemirror-languages.js";
import { SUPPORTED_LANGUAGES } from "../src/languages.js";

describe("codemirror language extensions", () => {
  test("every supported language id returns a non-empty extension array", () => {
    for (const lang of SUPPORTED_LANGUAGES) {
      const ext = extensionForLanguage(lang);
      expect(Array.isArray(ext)).toBe(true);
      expect(ext.length).toBeGreaterThan(0);
    }
  });

  test("plaintext and unknown ids return an empty extension array", () => {
    expect(extensionForLanguage("plaintext")).toEqual([]);
    expect(extensionForLanguage("unknown")).toEqual([]);
    expect(extensionForLanguage()).toEqual([]);
  });

  test("every switch arm is reachable from the supported list", () => {
    const ids = new Set(SUPPORTED_LANGUAGES);
    expect(ids.has("go")).toBe(true);
    expect(ids.has("rust")).toBe(true);
    expect(ids.has("shell")).toBe(true);
    expect(ids.has("yaml")).toBe(true);
    expect(ids.has("toml")).toBe(true);
    expect(ids.has("sql")).toBe(true);
    expect(ids.has("c")).toBe(true);
  });
});
