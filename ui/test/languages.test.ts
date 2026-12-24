import { describe, expect, test } from "bun:test";
import { languageFor, SUPPORTED_LANGUAGES } from "../src/languages.js";

describe("language table", () => {
  test("maps every inventory extension to its canonical language id", () => {
    const table: Record<string, string> = {
      js: "javascript",
      mjs: "javascript",
      cjs: "javascript",
      ts: "typescript",
      mts: "typescript",
      cts: "typescript",
      json: "json",
      jsonl: "json",
      html: "html",
      htm: "html",
      css: "css",
      py: "python",
      md: "markdown",
      markdown: "markdown",
      go: "go",
      rs: "rust",
      sh: "shell",
      bash: "shell",
      zsh: "shell",
      yaml: "yaml",
      yml: "yaml",
      toml: "toml",
      sql: "sql",
      c: "c",
      h: "c",
    };
    for (const [ext, lang] of Object.entries(table)) {
      expect(languageFor(ext)).toBe(lang);
      expect(SUPPORTED_LANGUAGES).toContain(lang);
    }
  });

  test("is case insensitive", () => {
    expect(languageFor("GO")).toBe("go");
    expect(languageFor("JsonL")).toBe("json");
    expect(languageFor("Markdown")).toBe("markdown");
  });

  test("unknown, empty and extensionless stay plaintext", () => {
    for (const ext of ["mnd", "log", "txt", "ll", "key", "crt", "lock", "", undefined as unknown as string]) {
      expect(languageFor(ext)).toBe("plaintext");
      expect(SUPPORTED_LANGUAGES).not.toContain("plaintext");
    }
  });

  test("supported languages is frozen", () => {
    expect(Object.isFrozen(SUPPORTED_LANGUAGES)).toBe(true);
  });
});
