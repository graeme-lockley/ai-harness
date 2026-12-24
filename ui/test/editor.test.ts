import { describe, expect, test } from "bun:test";
import { editorKind, editorSpec, makeEditor } from "../src/editor.js";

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
    expect(editorSpec({ path: "main.go" }, { readOnly: true })).toEqual({
      language: "go",
      readOnly: true,
    });
    expect(editorSpec({ path: "main.go", truncated: false }, { readOnly: false })).toEqual({
      language: "go",
      readOnly: false,
    });
  });

  test("editorKind distinguishes edit, formatted source and non-editor modes", () => {
    expect(editorKind("edit", "main.go")).toBe("edit");
    expect(editorKind("formatted", "main.go")).toBe("readonly");
    expect(editorKind("formatted", "notes.txt")).toBe("readonly");
    expect(editorKind("formatted", "README.md")).toBeNull();
    expect(editorKind("formatted", "doc.markdown")).toBeNull();
    expect(editorKind("raw", "main.go")).toBeNull();
    expect(editorKind("diff", "main.go")).toBeNull();
    expect(editorKind("image", "logo.png")).toBeNull();
    expect(editorKind("binary", "blob.bin")).toBeNull();
    expect(editorKind("formatted")).toBe("readonly");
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

  test("makeEditor forwards readOnly and a missing onUpdate to the chunk", async () => {
    let seen: any = null;
    const fakeChunk = {
      createEditor: (_el: HTMLElement, opts: any) => {
        seen = opts;
        return {
          getValue: () => opts.content,
          setValue: () => {},
          setReadOnly: () => {},
          focus: () => {},
          destroy: () => {},
          search: () => {},
        };
      },
    };
    const editorManager = makeEditor(async () => fakeChunk);
    const container = document.createElement("div");
    await editorManager.open(container, {
      file: { path: "main.go", content: "package main" },
      readOnly: true,
    });
    expect(seen.language).toBe("go");
    expect(seen.readOnly).toBe(true);
    expect(seen.onUpdate).toBeNull();
  });

  test("makeEditor clears the pre-mount fallback before the chunk mounts", async () => {
    const fakeChunk = {
      createEditor: (el: HTMLElement, opts: any) => {
        const mounted = document.createElement("div");
        mounted.className = "cm-editor";
        mounted.textContent = opts.content;
        el.appendChild(mounted);
        return {
          getValue: () => opts.content,
          setValue: () => {},
          setReadOnly: () => {},
          focus: () => {},
          destroy: () => mounted.remove(),
          search: () => {},
        };
      },
    };
    const editorManager = makeEditor(async () => fakeChunk);
    const container = document.createElement("div");
    container.innerHTML = '<div class="filetab-code-view"><pre><code>package main</code></pre></div>';
    await editorManager.open(container, {
      file: { path: "main.go", content: "package main" },
      readOnly: true,
    });
    expect(container.querySelector("pre > code")).toBeNull();
    expect(container.querySelector(".cm-editor")!.textContent).toBe("package main");
  });

  test("makeEditor read-only fallback registers no update listener", async () => {
    const seenEvents: string[] = [];
    const proto = HTMLTextAreaElement.prototype;
    const original = proto.addEventListener;
    proto.addEventListener = function (this: HTMLTextAreaElement, type: string, listener: any, options?: any) {
      seenEvents.push(type);
      return original.call(this, type, listener, options);
    };
    try {
      const failingLoader = async () => {
        throw new Error("failed to load editor chunk");
      };
      const editorManager = makeEditor(failingLoader);
      const container = document.createElement("div");
      const ed = await editorManager.open(container, {
        file: { path: "main.go", content: "package main" },
        readOnly: true,
      });
      const ta = container.querySelector("textarea") as HTMLTextAreaElement;
      expect(ta.readOnly).toBe(true);
      expect(seenEvents).not.toContain("input");
      expect(ed.getValue()).toBe("package main");
      ta.dispatchEvent(new Event("input"));
      expect(ed.getValue()).toBe("package main");
    } finally {
      proto.addEventListener = original;
    }
  });

  test("makeEditor writable fallback without onUpdate has no listener", async () => {
    const failingLoader = async () => {
      throw new Error("failed to load editor chunk");
    };
    const editorManager = makeEditor(failingLoader);
    const container = document.createElement("div");
    await editorManager.open(container, {
      file: { path: "notes.txt", content: "hello" },
    });
    const ta = container.querySelector("textarea") as HTMLTextAreaElement;
    expect(ta.readOnly).toBe(false);
    expect(() => ta.dispatchEvent(new Event("input"))).not.toThrow();
    expect(ta.value).toBe("hello");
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
