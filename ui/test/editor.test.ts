import { describe, expect, test } from "bun:test";
import { editorSpec, makeEditor } from "../src/editor.js";

describe("editor module", () => {
  test("editorSpec maps file to language and readOnly flags", () => {
    expect(editorSpec({ path: "main.go" })).toEqual({
      language: "go",
      readOnly: false,
    });
    expect(editorSpec({ path: "data.bin", binary: true })).toEqual({
      language: "plaintext",
      readOnly: true,
    });
    expect(editorSpec({ path: "huge.js", truncated: true })).toEqual({
      language: "javascript",
      readOnly: true,
    });
  });

  test("makeEditor loads editor chunk once and delegates open", async () => {
    let loads = 0;
    const fakeChunk = {
      createEditor: (el, opts) => {
        let val = opts.content;
        let ro = opts.readOnly;
        return {
          getValue: () => val,
          setValue: (t) => { val = t; },
          setReadOnly: (r) => { ro = r; },
          focus: () => {},
          destroy: () => {},
          search: () => {},
        };
      },
    };

    const loader = async () => {
      loads++;
      return fakeChunk;
    };

    const editorManager = makeEditor(loader);
    const container = document.createElement("div");

    const ed1 = await editorManager.open(container, { file: { path: "a.ts", content: "const x = 1;" } });
    expect(loads).toBe(1);
    expect(ed1.getValue()).toBe("const x = 1;");

    const ed2 = await editorManager.open(container, { file: { path: "b.py", content: "print(1)" } });
    expect(loads).toBe(1); // memoised!
    expect(ed2.getValue()).toBe("print(1)");
  });

  test("makeEditor surfaces failure with textarea fallback without throwing", async () => {
    const failingLoader = async () => {
      throw new Error("failed to load editor chunk");
    };

    const editorManager = makeEditor(failingLoader);
    const container = document.createElement("div");

    let updatedValue = "";
    const ed = await editorManager.open(container, {
      file: { path: "c.txt", content: "hello fallback", truncated: true },
      onUpdate: (v) => { updatedValue = v; },
    });

    expect(ed.getValue()).toBe("hello fallback");
    ed.setValue("new value");
    expect(ed.getValue()).toBe("new value");
    ed.setReadOnly(false);
    ed.focus();
    ed.search();

    // trigger input listener
    const ta = container.querySelector("textarea");
    expect(ta).not.toBeNull();
    expect(ta.className).toBe("filetab-fallback-editor");
    ta.value = "typed";
    ta.dispatchEvent(new Event("input"));
    expect(updatedValue).toBe("typed");

    ed.destroy();
    expect(container.querySelector("textarea")).toBeNull();
  });
});
