import { describe, expect, test } from "bun:test";
import { existsSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const publicDir = join(import.meta.dir, "..", "public");

describe("browser bundles", () => {
  test("keeps mermaid and editor out of the app bundle and in on-demand bundles", () => {
    const appPath = join(publicDir, "app.js");
    const mermaidPath = join(publicDir, "mermaid.js");
    const editorPath = join(publicDir, "editor.js");
    const app = readFileSync(appPath, "utf8");
    expect(app).not.toContain("securityLevel");
    expect(app).not.toContain("basicSetup");
    expect(app).not.toContain("StreamLanguage");
    expect(app).not.toContain("EditorView");
    expect(app).not.toContain("languageData");
    expect(statSync(appPath).size).toBeLessThan(1.5 * 1024 * 1024);
    expect(statSync(mermaidPath).size).toBeGreaterThan(1024 * 1024);
    expect(existsSync(editorPath)).toBe(true);
    expect(statSync(editorPath).size).toBeGreaterThan(100 * 1024);
    const editor = readFileSync(editorPath, "utf8");
    expect(editor).toContain("EditorView");
    expect(editor).toContain("languageData");
    const pkg = JSON.parse(readFileSync(join(import.meta.dir, "..", "package.json"), "utf8"));
    expect(pkg.dependencies.codemirror).toBeDefined();
    for (const dep of [
      "@codemirror/lang-go",
      "@codemirror/lang-rust",
      "@codemirror/lang-sql",
      "@codemirror/lang-cpp",
      "@codemirror/legacy-modes",
    ]) {
      expect(pkg.dependencies[dep]).toBeDefined();
    }
  });

  test("the bundle ships the self-hosted font and our prose sheet, not github-markdown-css", () => {
    const fontPath = join(publicDir, "font.woff2");
    expect(existsSync(fontPath)).toBe(true);
    expect(statSync(fontPath).size).toBeGreaterThan(10 * 1024);
    expect(existsSync(join(publicDir, "prose.css"))).toBe(true);
    expect(existsSync(join(publicDir, "markdown.css"))).toBe(false);
    const pkg = JSON.parse(readFileSync(join(import.meta.dir, "..", "package.json"), "utf8"));
    expect(pkg.dependencies["github-markdown-css"]).toBeUndefined();
  });
});
