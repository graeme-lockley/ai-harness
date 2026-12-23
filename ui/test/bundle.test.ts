import { describe, expect, test } from "bun:test";
import { readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const publicDir = join(import.meta.dir, "..", "public");

describe("browser bundles", () => {
  test("keeps mermaid out of the app bundle and in the on-demand bundle", () => {
    const appPath = join(publicDir, "app.js");
    const mermaidPath = join(publicDir, "mermaid.js");
    const app = readFileSync(appPath, "utf8");
    expect(app).not.toContain("securityLevel");
    expect(statSync(appPath).size).toBeLessThan(1.5 * 1024 * 1024);
    expect(statSync(mermaidPath).size).toBeGreaterThan(1024 * 1024);
  });
});
