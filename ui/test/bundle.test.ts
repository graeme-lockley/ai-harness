import { describe, expect, test } from "bun:test";
import { statSync } from "node:fs";
import { join } from "node:path";

const publicDir = join(import.meta.dir, "..", "public");

describe("browser bundles", () => {
  test("builds mermaid as a separate on-demand bundle", () => {
    const size = statSync(join(publicDir, "mermaid.js")).size;
    expect(size).toBeGreaterThan(1024 * 1024);
  });
});
