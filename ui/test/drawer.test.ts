import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import {
  drawerMeta,
  drawerTitle,
  evidenceHTML,
  factList,
  nowStrip,
  planHTML,
  runOutcome,
  sections,
  tailLines,
} from "../src/drawer";

const ID = "9b41c6e2-336a-4f5a-911d-4df84063e656";
const NOW = Date.parse("2026-12-21T19:59:50Z");
const RUN = {
  id: "run-1",
  column: "build",
  step: "build-step",
  kind: "action",
  attempt: 1,
  started_at: "2026-12-21T19:47:46Z",
  ended_at: "",
  outcome: "ok",
  model: "pi/claude-sonnet",
};

const card = (over: Record<string, unknown> = {}) => ({
  id: ID,
  title: "Rework the drawer",
  priority: "normal",
  template: "story",
  position: { column: "build", sub_column: "doing" },
  facts: {},
  ...over,
});

describe("drawerTitle", () => {
  test("adds the priority dot only for high and escapes the title", () => {
    expect(drawerTitle(card())).toBe("Rework the drawer");
    const high = drawerTitle(card({ priority: "high" }));
    expect(high).toContain(`<span class="prio" aria-label="high"></span>`);
    expect(high).toContain("Rework the drawer");

    const hostile = drawerTitle(card({ title: `<img src=x onerror=alert(1)>` }));
    expect(hostile).not.toContain("<img");
    expect(hostile).toContain("&lt;img src=x onerror=alert(1)&gt;");
  });
});

describe("drawerMeta", () => {
  test("renders column, sub-column with its state icon, template and a copyable id", () => {
    const html = drawerMeta(card());
    expect(html).toContain(`<span class="d-col">Build</span>`);
    expect(html).toContain(`<span class="d-sub">`);
    expect(html).toContain("lucide-circle-dot");
    expect(html).toContain("Doing</span>");
    expect(html).toContain(`<span class="d-template">story</span>`);
    expect(html).toContain(`<button class="copy-id" data-copy="${ID}" title="Copy id" aria-label="Copy id">`);
    expect(html).toContain("lucide-copy");
    expect(html).toContain(`<span>${ID}</span>`);
    expect(html.match(/<span class="sep">·<\/span>/g)?.length).toBe(3);
  });

  test("a holding column has no sub icon and a missing template is omitted", () => {
    const html = drawerMeta(card({ template: "", position: { column: "draft" } }));
    expect(html).toContain(`<span class="d-col">Draft</span>`);
    expect(html).not.toContain("d-sub");
    expect(html).not.toContain("lucide-circle");
    expect(html).not.toContain("d-template");
    const unknown = drawerMeta(card({ position: { column: "build", sub_column: "future" } }));
    expect(unknown).toContain("Future");
    expect(unknown).not.toContain("lucide-undefined");
  });
});

describe("nowStrip", () => {
  test("is empty for an idle, missing or failed card", () => {
    expect(nowStrip(card(), NOW)).toBe("");
    expect(nowStrip(card({ failed: true, awaiting: "review", last_run: RUN }), NOW)).toBe("");
    expect(nowStrip(undefined, NOW)).toBe("");
  });

  test("a running card shows step, model, live elapsed and an empty log tail", () => {
    const html = nowStrip(card({ running: "build", last_run: RUN }), NOW);
    expect(html).toContain(`class="now-strip running"`);
    expect(html).toContain(`<span class="step">Build Step</span>`);
    expect(html).toContain(`<span class="model">pi/claude-sonnet</span>`);
    expect(html).toContain(`<span class="elapsed" data-started-at="2026-12-21T19:47:46Z">12m 04s</span>`);
    expect(html).toContain(`<pre class="now-log" aria-live="polite"></pre>`);
  });

  test("a command run omits the model and an unparseable start omits elapsed", () => {
    const html = nowStrip(card({ running: "build", last_run: { ...RUN, model: "", started_at: "nope" } }), NOW);
    expect(html).not.toContain(`class="model"`);
    expect(html).not.toContain(`class="elapsed"`);
    expect(html).toContain(`<span class="step">Build Step</span>`);

    const bare = nowStrip(card({ running: "build" }), NOW);
    expect(bare).toContain(`class="now-strip running"`);
    expect(bare).not.toContain("now-meta");
  });

  test("an awaiting card shows the question with Pass and Fail icon buttons", () => {
    const html = nowStrip(card({ awaiting: "review" }), NOW);
    expect(html).toContain(`class="now-strip awaiting"`);
    expect(html).toContain("lucide-hand");
    expect(html).toContain(`<span class="now-step">Review</span>`);
    expect(html).toContain(`data-act="pass"`);
    expect(html).toContain(`data-act="fail"`);
    expect(html).toContain(`title="Pass" aria-label="Pass"`);
    expect(html).toContain(`title="Fail" aria-label="Fail"`);
    expect(html).toContain("lucide-check");
    expect(html).toContain("lucide-x");
  });
});

describe("tailLines", () => {
  test("keeps the last n lines and handles empty or short logs", () => {
    expect(tailLines("")).toBe("");
    expect(tailLines(undefined)).toBe("");
    expect(tailLines("one\ntwo")).toBe("one\ntwo");
    expect(tailLines("a\nb\nc\nd\ne")).toBe("c\nd\ne");
    expect(tailLines("a\nb\nc\nd\n")).toBe("b\nc\nd");
    expect(tailLines("a\nb\nc\nd", 2)).toBe("c\nd");
    expect(tailLines("a\nb\nc\nd", 10)).toBe("a\nb\nc\nd");
    expect(tailLines("only\n", 5)).toBe("only");
  });
});

describe("runOutcome and evidenceHTML", () => {
  test("runOutcome maps ok, stuck, interrupted and quiet outcomes", () => {
    const ok = runOutcome(card({ last_run: { ...RUN, outcome: "ok" } }));
    expect(ok).toContain(`class="outcome ok"`);
    expect(ok).toContain("lucide-check");
    const stuck = runOutcome(card({ last_run: { ...RUN, outcome: "stuck" } }));
    expect(stuck).toContain(`class="outcome bad"`);
    expect(stuck).toContain("lucide-x");
    expect(stuck).toContain("stuck");
    expect(runOutcome(card({ last_run: { ...RUN, outcome: "interrupted" } }))).toContain("interrupted");
    expect(runOutcome(card({ last_run: { ...RUN, outcome: "" } }))).toBe("");
    expect(runOutcome(card())).toBe("");
    expect(runOutcome(undefined)).toBe("");
  });

  test("evidenceHTML combines facts, outcome and attempts over one", () => {
    const html = evidenceHTML(
      card({
        facts: { branch: "feat/x", sha: "abcdef1234567890" },
        last_run: { ...RUN, outcome: "ok" },
        attempts: 2,
      }),
    );
    expect(html).toContain(`class="evidence"`);
    expect(html).toContain(`class="facts"`);
    expect(html).toContain(`class="outcome ok"`);
    expect(html).toContain(`<span class="attempt" title="attempt 2">×2</span>`);

    const single = evidenceHTML(card({ attempts: 1, last_run: { ...RUN, outcome: "stuck" } }));
    expect(single).not.toContain("×");
    expect(single).toContain(`class="outcome bad"`);
  });

  test("evidenceHTML is empty when nothing is present", () => {
    expect(evidenceHTML(card())).toBe("");
    expect(evidenceHTML(undefined)).toBe("");
  });

  test("evidenceHTML keeps an attempt count even without facts or outcome", () => {
    expect(evidenceHTML(card({ attempts: 3 }))).toContain(`title="attempt 3">×3</span>`);
  });
});

describe("factList", () => {
  test("renders branch, sha, url and kv in full with copy data and full links", () => {
    const html = factList({
      branch: "feat/very-long-branch-name",
      sha: "abcdef1234567890abcdef1234567890abcdef12",
      url: "https://example.com/owner/tools",
      note: "some quiet value",
    });
    expect(html).toContain(`<dl class="facts">`);
    expect(html).toContain(`<dt>branch</dt><dd><span class="fact branch" data-copy="feat/very-long-branch-name">`);
    expect(html).toContain("lucide-git-branch");
    expect(html).toContain("feat/very-long-branch-name");
    expect(html).toContain(`<dt>sha</dt><dd><code class="fact sha" data-copy="abcdef1234567890abcdef1234567890abcdef12">abcdef1234567890abcdef1234567890abcdef12</code></dd>`);
    expect(html).toContain(
      `<dt>url</dt><dd><a class="fact url" href="https://example.com/owner/tools" target="_blank" rel="noopener noreferrer">`,
    );
    expect(html).toContain("lucide-link");
    expect(html).toContain(`<span class="fact kv">note: some quiet value</span>`);
  });

  test("escapes hostile values and never links a javascript fact", () => {
    const html = factList({ danger: "javascript:alert(1)", hostile: `<img src=x>` });
    expect(html).not.toContain(`<a href="javascript:`);
    expect(html).toContain(`<span class="fact kv">danger: javascript:alert(1)</span>`);
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x&gt;");
  });

  test("is empty without facts", () => {
    expect(factList({})).toBe("");
    expect(factList(undefined)).toBe("");
  });
});

describe("sections and planHTML", () => {
  const body = `Preamble dropped.

## Task graph

\`\`\`mermaid
flowchart TD
  A --> B
\`\`\`

## Tasks

- [x] shipped
- [ ] waiting

## Acceptance criteria

- Ships

## Risks

- None

## Context

Not part of the plan.`;

  test("sections drops the preamble and splits on level-two headings", () => {
    const list = sections(body);
    expect(list.map((s) => s.heading)).toEqual(["Task graph", "Tasks", "Acceptance criteria", "Risks", "Context"]);
    expect(list[0].markdown).toContain("flowchart TD");
    expect(list[0].markdown).not.toContain("Preamble");
    expect(sections("no headings here")).toEqual([]);
    expect(sections(undefined)).toEqual([]);
  });

  test("planHTML renders exactly the four plan sections with mermaid and checkboxes", () => {
    const html = planHTML(body);
    expect(html).toContain(`class="plan"`);
    expect(html).toContain(`<h2>Task graph</h2>`);
    expect(html).toContain(`<h2>Tasks</h2>`);
    expect(html).toContain(`<h2>Acceptance criteria</h2>`);
    expect(html).toContain(`<h2>Risks</h2>`);
    expect(html).not.toContain("Context");
    expect(html).not.toContain("Not part of the plan");
    expect(html).not.toContain("Preamble");
    expect(html).toContain(`<pre class="mermaid">`);
    expect(html).toContain("flowchart TD");
    expect(html).toContain(`type="checkbox"`);
    expect(html).toContain("shipped");
    expect(html).toContain("waiting");
  });

  test("planHTML emits the empty state when no plan section exists", () => {
    expect(planHTML("")).toContain(`class="empty"`);
    expect(planHTML("## Context\n\nOnly context.")).toContain(`class="empty"`);
    expect(planHTML("## Tasks\n\n")).toContain(`class="empty"`);
  });
});


describe("index.html project panel", () => {
  const indexHTML = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");

  test("carries the panel shell and five card tabs, and the sheet is gone", () => {
    expect(indexHTML).not.toContain(`id="scrim"`);
    expect(indexHTML).not.toContain(`id="drawer"`);
    expect(indexHTML).not.toContain(`id="d-close"`);
    expect(indexHTML).toContain(`id="app"`);
    expect(indexHTML).toContain(`id="panel"`);
    expect(indexHTML).toContain(`id="panel-resize"`);
    expect(indexHTML).toContain(`id="tabstrip"`);
    expect(indexHTML).toContain(`id="panel-body"`);
    expect(indexHTML).toContain(`id="card-tab"`);
    expect(indexHTML).toContain(`id="d-now"`);
    expect(indexHTML).toContain(`id="d-evidence"`);
    expect(indexHTML.match(/data-tab=/g)?.length).toBe(5);
    for (const tab of ["plan", "body", "edit", "log", "raw"]) {
      expect(indexHTML).toContain(`data-tab="${tab}"`);
      expect(indexHTML).toContain(`id="tab-${tab}"`);
    }
  });

  test("the card tab lives inside #panel-body", () => {
    const body = indexHTML.slice(indexHTML.indexOf(`id="panel-body"`), indexHTML.indexOf(`</aside>`));
    expect(body).toContain(`id="card-tab"`);
    expect(body).toContain(`id="d-title"`);
    expect(body).toContain(`id="d-actions"`);
    expect(body).toContain(`id="tab-log"`);
  });

  test("the log tab keeps the run switch and controls in a fixed top bar above the log", () => {
    const logTab = indexHTML.slice(indexHTML.indexOf(`id="tab-log"`), indexHTML.indexOf("</section>", indexHTML.indexOf(`id="tab-log"`)));
    expect(logTab).toContain(`<details id="run-switch" class="run-switch">`);
    expect(logTab).toContain(`<summary id="run-head" class="run-head" title="Switch run"></summary>`);
    expect(logTab).toContain(`<div id="run-picker" class="run-picker"></div>`);
    expect(logTab.indexOf("log-top")).toBeLessThan(logTab.indexOf("run-switch"));
    expect(logTab.indexOf("run-head")).toBeLessThan(logTab.indexOf("run-picker"));
    expect(logTab.indexOf(`id="log-status"`)).toBeGreaterThan(logTab.indexOf("log-controls"));
    expect(logTab.indexOf("log-controls")).toBeLessThan(logTab.indexOf(`id="d-log"`));
    expect(logTab).toContain(`<div id="log-view" class="log-view" role="group" aria-label="Log view" hidden></div>`);
    expect(logTab.indexOf(`id="log-view"`)).toBeGreaterThan(logTab.indexOf("log-controls"));
    expect(logTab.indexOf(`id="log-view"`)).toBeLessThan(logTab.indexOf("log-spacer"));
    expect(logTab).not.toContain("log-head");
    const rawTab = indexHTML.slice(indexHTML.indexOf(`id="tab-raw"`), indexHTML.indexOf("</section>", indexHTML.indexOf(`id="tab-raw"`)));
    expect(rawTab).not.toContain("log-view");
  });
});
