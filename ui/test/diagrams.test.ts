import { describe, expect, test } from "bun:test";
import { makeDiagrams } from "../src/diagrams";

function root(html: string): HTMLElement {
  const el = document.createElement("div");
  el.innerHTML = html;
  return el;
}

describe("makeDiagrams", () => {
  test("runs mermaid on parseable diagrams", async () => {
    const seen: unknown[] = [];
    const renderDiagrams = makeDiagrams(async () => ({
      parse: async () => true,
      run: async (opts: { nodes: unknown[] }) => {
        seen.push(...opts.nodes);
      },
    }));
    const el = root(
      '<pre class="mermaid">graph TD\n  A-->B</pre><pre class="mermaid">graph TD\n  C-->D</pre>',
    );
    await renderDiagrams(el);
    expect(seen).toHaveLength(2);
    expect(el.querySelectorAll("pre.mermaid")).toHaveLength(2);
  });

  test("replaces an unparseable diagram with .mermaid-error", async () => {
    const renderDiagrams = makeDiagrams(async () => ({
      parse: async (src: string) => {
        if (src.includes("bad")) throw new Error("Parse error on line 2");
        return true;
      },
      run: async () => {},
    }));
    const el = root('<pre class="mermaid">bad diagram</pre>');
    await renderDiagrams(el);

    expect(el.querySelector("pre.mermaid")).toBeNull();
    const box = el.querySelector(".mermaid-error");
    expect(box).not.toBeNull();
    expect(box!.textContent).toContain("Diagram does not parse");
    expect(box!.textContent).toContain("Parse error on line 2");
    expect(box!.textContent).toContain("bad diagram");
  });

  test("does not load mermaid when there is no diagram", async () => {
    let loads = 0;
    const renderDiagrams = makeDiagrams(async () => {
      loads++;
      return { parse: async () => true, run: async () => {} };
    });
    await renderDiagrams(root("<p>no diagrams here</p>"));
    expect(loads).toBe(0);
  });

  test("loads mermaid once across calls", async () => {
    let loads = 0;
    let rendered = 0;
    const renderDiagrams = makeDiagrams(async () => {
      loads++;
      return {
        parse: async () => true,
        run: async () => {
          rendered++;
        },
      };
    });
    await renderDiagrams(root('<pre class="mermaid">one</pre>'));
    await renderDiagrams(root('<pre class="mermaid">two</pre>'));
    expect(loads).toBe(1);
    expect(rendered).toBe(2);
  });

  test("shows .mermaid-error when the renderer cannot be loaded", async () => {
    const renderDiagrams = makeDiagrams(async () => {
      throw new Error("chunk 404");
    });
    const el = root('<pre class="mermaid">graph TD\n  A-->B</pre>');
    await renderDiagrams(el);

    expect(el.querySelector("pre.mermaid")).toBeNull();
    const box = el.querySelector(".mermaid-error");
    expect(box).not.toBeNull();
    expect(box!.textContent).toContain("Diagram renderer unavailable");
    expect(box!.textContent).toContain("chunk 404");
    expect(box!.textContent).toContain("A-->B");
  });

  test("ignores a failing mermaid.run", async () => {
    const renderDiagrams = makeDiagrams(async () => ({
      parse: async () => true,
      run: async () => {
        throw new Error("render failed");
      },
    }));
    const el = root('<pre class="mermaid">graph TD\n  A-->B</pre>');
    await renderDiagrams(el);
    await Promise.resolve();
    expect(el.querySelectorAll("pre.mermaid")).toHaveLength(1);
    expect(el.querySelector(".mermaid-error")).toBeNull();
  });
});

describe("makeDiagrams quiet cover mode", () => {
  test("quiet mode renders parseable diagrams", async () => {
    const seen: unknown[] = [];
    const renderDiagrams = makeDiagrams(
      async () => ({
        parse: async () => true,
        run: async (opts: { nodes: unknown[] }) => {
          seen.push(...opts.nodes);
        },
      }),
      { quiet: true },
    );
    const el = root('<pre class="mermaid">graph TD\n  A-->B</pre>');
    await renderDiagrams(el);
    expect(seen).toHaveLength(1);
    expect(el.querySelectorAll("pre.mermaid")).toHaveLength(1);
    expect(el.querySelector(".mermaid-error")).toBeNull();
  });

  test("quiet mode removes an unparseable diagram and adds no error box", async () => {
    const renderDiagrams = makeDiagrams(
      async () => ({
        parse: async () => {
          throw new Error("Parse error on line 2");
        },
        run: async () => {},
      }),
      { quiet: true },
    );
    const el = root('<pre class="mermaid">bad diagram</pre>');
    await renderDiagrams(el);
    expect(el.querySelector("pre.mermaid")).toBeNull();
    expect(el.querySelector(".mermaid-error")).toBeNull();
  });

  test("quiet mode removes the diagram silently when the renderer cannot be loaded", async () => {
    const renderDiagrams = makeDiagrams(
      async () => {
        throw new Error("chunk 404");
      },
      { quiet: true },
    );
    const el = root('<pre class="mermaid">graph TD\n  A-->B</pre>');
    await renderDiagrams(el);
    expect(el.querySelector("pre.mermaid")).toBeNull();
    expect(el.querySelector(".mermaid-error")).toBeNull();
  });

  test("quiet mode still skips loading with no diagram", async () => {
    let loads = 0;
    const renderDiagrams = makeDiagrams(
      async () => {
        loads++;
        return { parse: async () => true, run: async () => {} };
      },
      { quiet: true },
    );
    await renderDiagrams(root("<p>no diagrams here</p>"));
    expect(loads).toBe(0);
  });
});
