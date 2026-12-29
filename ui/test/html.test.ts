import { describe, expect, test } from "bun:test";
import {
  actionsHTML,
  blocksHTML,
  blocksOf,
  boardHTML,
  cardHTML,
  coverHTML,
  dependsHTML,
  depIndex,
  depMatch,
  esc,
  familyChipHTML,
  familyFaceHTML,
  holdingHTML,
  listHTML,
  seatsHTML,
  sessionSeatHTML,
  short,
  subHTML,
  WAITING_DEPS_TEXT,
  waitingHTML,
  waitingReasons,
  where,
} from "../src/html";

const ID = "386573dd-aaaa-bbbb-cccc-000000000001";

const card = (over: Record<string, unknown> = {}) => ({
  id: ID,
  title: "Make the web UI testable",
  priority: "normal",
  revision: 3,
  position: { column: "build", sub_column: "doing" },
  fields: {},
  facts: {},
  ...over,
});

// ref is a card as the board snapshot lists it (CardRef): its place is the list it sits in, so
// it carries no position.
const ref = (over: Record<string, unknown> = {}) => {
  const { position: _, ...rest } = card(over);
  return rest;
};

const ctx = (selected: string | null = null, prev: Record<string, string> = {}, now?: number) => ({
  selected,
  positions: new Map<string, string>(Object.entries(prev)),
  now,
});

describe("esc, short, where", () => {
  test("esc ends a hostile title harmless and short keeps eight characters", () => {
    expect(esc(`<img src=x onerror="alert('x')"> & co`)).toBe("&lt;img src=x onerror=&quot;alert('x')&quot;&gt; &amp; co");
    expect(esc(undefined)).toBe("");
    expect(short(ID)).toBe("386573dd");
  });

  test("where names the column and the sub-column when there is one", () => {
    expect(where(card())).toBe("build / doing");
    expect(where(card({ position: { column: "draft" } }))).toBe("draft");
  });
});

describe("cardHTML, listHTML, holdingHTML", () => {
  const RUN = {
    id: "run-1",
    column: "build",
    step: "build-step",
    kind: "action",
    attempt: 1,
    started_at: "2026-12-21T19:47:46Z",
    ended_at: "",
    outcome: "passed",
    model: "pi/claude-sonnet",
  };
  const NOW = Date.parse("2026-12-21T19:59:50Z");

  test("compact ready faces are title-only until priority or dependencies add marks", () => {
    const plain = cardHTML(card({ position: { column: "build", sub_column: "ready" } }), "build/ready", ctx());
    expect(plain).toBe(`<div class="card face-compact" data-id="${ID}" tabindex="0"><div class="t">Make the web UI testable</div></div>`);
    expect(plain).toContain(`tabindex="0"`);
    expect(plain).not.toContain(`>${short(ID)}<`);
    expect(plain).not.toContain("tries");
    expect(plain).not.toContain(">high<");

    const marked = cardHTML(card({ priority: "high", depends_on: ["a", "b"] }), "build/ready", ctx());
    expect(marked).toContain(`class="card face-compact"`);
    expect(marked).toContain(`<div class="t"><span class="prio" aria-label="high"></span>Make the web UI testable</div>`);
    expect(marked).toContain(`<span class="dep-count" title="2 dependencies">`);
    expect(marked).toContain("lucide-link");
    expect(marked).toContain(">2</span>");
    expect(marked).not.toContain("high</span>");
  });

  test("every face leads its title with the priority dot iff high", () => {
    const dot = `<div class="t"><span class="prio" aria-label="high"></span>Make the web UI testable</div>`;
    const high = { priority: "high" };
    expect(cardHTML(card({ ...high, running: "build", last_run: RUN }), "build/doing", ctx(null, {}, NOW))).toContain(dot);
    expect(cardHTML(card({ ...high, awaiting: "review" }), "review/doing", ctx())).toContain(dot);
    expect(cardHTML(card({ ...high, failed: true, last_run: { ...RUN, outcome: "failed" } }), "build/ready", ctx())).toContain(dot);
    expect(cardHTML(card({ ...high }), "build/done", ctx())).toContain(dot);
    expect(cardHTML(card({ running: "build", last_run: RUN }), "build/doing", ctx(null, {}, NOW))).not.toContain("prio");
  });

  test("a doing card whose last run was unavailable says it is waiting for the model", () => {
    const unavailable = { ...RUN, ended_at: "2026-12-21T19:49:00Z", outcome: "unavailable" };
    const html = cardHTML(card({ last_run: unavailable, depends_on: ["a", "b"] }), "build/doing", ctx());
    expect(html).toContain(`class="card face-compact"`);
    expect(html).toContain(`<span class="state unavailable">`);
    expect(html).toContain("lucide-unplug");
    expect(html).toContain("<span>Waiting for model</span>");
    expect(html).not.toContain(`class="dep-count"`);
    expect(cardHTML(card({ last_run: unavailable }), "build/ready", ctx())).not.toContain("Waiting for model");
    expect(cardHTML(card({ last_run: { ...unavailable, outcome: "stuck" } }), "build/doing", ctx())).not.toContain("Waiting for model");
  });

  test("cardHTML shows the quiet Waiting — board frozen marker only on ready cards in frozen agent columns", () => {
    const ready = card({ position: { column: "build", sub_column: "ready" } });
    const doing = card({ running: "build" });
    const waiting = `<div class="m cue waiting-frozen">Waiting — board frozen</div>`;
    expect(cardHTML(ready, "build/ready", { ...ctx(), columnAction: "agent", frozen: true })).toContain(waiting);
    expect(cardHTML(ready, "build/ready", { ...ctx(), columnAction: "human", frozen: true })).not.toContain(waiting);
    expect(cardHTML(ready, "build/ready", { ...ctx(), columnAction: "agent", frozen: false })).not.toContain(waiting);
    expect(cardHTML(doing, "build/doing", { ...ctx(), columnAction: "agent", frozen: true })).not.toContain(waiting);
  });

  test("shows a dependency wait cue on held ready cards", () => {
    const ready = card({ position: { column: "build", sub_column: "ready" } });
    const cue = `<div class="m cue waiting-deps">Waiting — dependencies unpublished</div>`;
    expect(WAITING_DEPS_TEXT).toBe("Waiting — dependencies unpublished");
    expect(cardHTML(card({ ...ready, waiting_to_start: true }), "build/ready", ctx())).toContain(cue);
    expect(cardHTML(card({ ...ready, waiting_to_start: false }), "build/ready", ctx())).not.toContain("waiting-deps");
    expect(cardHTML(card({ ...ready, waiting_to_start: true, depends_on: ["a", "b"] }), "build/ready", ctx())).toContain(
      `<span class="dep-count" title="2 dependencies">`,
    );
    for (const where of ["build/doing", "build/done", "build/published"]) {
      expect(cardHTML(card({ waiting_to_start: true }), where, ctx())).not.toContain("waiting-deps");
    }
  });

  test("compact faces also cover doing cards without a live run and keep selection and flash", () => {
    const html = cardHTML(card({ running: "build" }), "build/doing", ctx(ID, { [ID]: "build/ready" }));
    expect(html).toContain(`class="card face-compact sel flash"`);
    expect(html).not.toContain("running");
    expect(html).not.toContain("▶");

    const plain = ctx();
    const same = cardHTML(card(), "build/doing", plain);
    expect(same).toContain(`class="card face-compact"`);
    expect(same).not.toContain("flash");
    expect(plain.positions.get(ID)).toBe("build/doing");
    expect(cardHTML(card(), "build/doing", plain)).not.toContain("flash");
  });

  test("hero faces show model, step, elapsed and only an attempt over one", () => {
    const hero = cardHTML(card({ running: "build", last_run: RUN }), "build/doing", ctx(null, {}, NOW));
    expect(hero).toContain(`class="card face-hero running"`);
    expect(hero).toContain(`<span class="model">pi/claude-sonnet</span>`);
    expect(hero).toContain(`<span class="step">Build Step</span>`);
    expect(hero).toContain(`<span class="elapsed" data-started-at="2026-12-21T19:47:46Z">12m 04s</span>`);
    expect(hero).not.toContain("attempt");
    expect(hero).not.toContain(`>${short(ID)}<`);

    const command = cardHTML(
      card({ running: "build", last_run: { ...RUN, model: "", step: "check", attempt: 2 } }),
      "build/doing",
      ctx(null, {}, NOW),
    );
    expect(command).not.toContain(`class="model"`);
    expect(command).toContain(`<span class="step">Check</span>`);
    expect(command).toContain(`<span class="attempt" title="attempt 2">×2</span>`);
  });

  test("awaiting faces carry the tide state mark and the display name", () => {
    const html = cardHTML(card({ awaiting: "review" }), "review/doing", ctx());
    expect(html).toContain(`class="card face-awaiting awaiting"`);
    expect(html).toContain(`<span class="state awaiting">`);
    expect(html).toContain("lucide-hand");
    expect(html).toContain("<span>Review</span>");
    expect(html).not.toContain("awaits");
    expect(html).not.toContain("tries");
  });

  test("evidence faces show the state icon then fact gems, and no facts is title only", () => {
    const empty = cardHTML(card(), "build/done", ctx());
    expect(empty).toBe(`<div class="card face-evidence" data-id="${ID}" tabindex="0"><div class="t">Make the web UI testable</div></div>`);

    const facts = {
      branch: "feat/very-long-branch",
      sha: "abcdef1234567890",
      url: "https://example.com/owner/tools",
      note: "quiet value",
    };
    const done = cardHTML(card({ facts }), "build/done", ctx());
    expect(done).toContain(`class="card face-evidence"`);
    expect(done).toContain(`<span class="state done">`);
    expect(done).toContain("lucide-check");
    expect(done).toContain(`<span class="fact branch">`);
    expect(done).toContain("lucide-git-branch");
    expect(done).toContain("very-long-branch");
    expect(done).toContain(`<span class="fact sha" title="abcdef1234567890">abcdef1</span>`);
    expect(done).toContain(`<a href="https://example.com/owner/tools" target="_blank" rel="noopener noreferrer">`);
    expect(done).toContain("lucide-link");
    expect(done).toContain("example.com/owner/tools");
    expect(done).toContain(`<span class="fact kv">note: quiet value</span>`);
    expect(done).not.toContain(`>${short(ID)}<`);
    expect(done).not.toContain("tries");

    const published = cardHTML(card({ facts: { sha: "abcdef1234567890" } }), "land/published", ctx());
    expect(published).toContain(`<span class="state published">`);
    expect(published).toContain("lucide-upload");
    expect(published).not.toContain("lucide-check");
  });

  test("failed faces show x, run outcome, attempts over one and fact gems", () => {
    const run = { ...RUN, ended_at: "2026-12-21T19:49:00Z", outcome: "failed", step: "go-test" };
    const html = cardHTML(
      card({ failed: true, attempts: 2, last_run: run, facts: { branch: "fix/x" } }),
      "build/doing",
      ctx(),
    );
    expect(html).toContain(`class="card face-failed failed"`);
    expect(html).toContain(`<span class="state failed">`);
    expect(html).toContain("lucide-x");
    expect(html).toContain(`<span class="outcome">failed</span>`);
    expect(html).toContain(`<span class="step">Go Test</span>`);
    expect(html).toContain(`<span class="attempt" title="attempt 2">×2</span>`);
    expect(html).toContain(`<span class="fact branch">`);
    expect(html).not.toContain("tries");

    const bare = cardHTML(card({ failed: true }), "build/done", ctx());
    expect(bare).toContain(`class="card face-failed failed"`);
    expect(bare).not.toContain(`class="outcome"`);
    expect(bare).not.toContain(`class="attempt"`);
    expect(bare).not.toContain(`class="step"`);
  });

  test("hostile titles and fact values are escaped and javascript URLs stay quiet", () => {
    const hostile = card({
      title: `<img src=x onerror=alert(1)>`,
      facts: {
        note: `<img src=y onerror=alert(2)>`,
        danger: "javascript:alert(1)",
        long: "x".repeat(40),
      },
    });
    const html = cardHTML(hostile, "build/done", ctx());
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).toContain("&lt;img src=y onerror=alert(2)&gt;");
    expect(html).not.toContain(`<a href="javascript:`);
    expect(html).toContain(`<span class="fact kv">danger: javascript:alert(1)</span>`);
    expect(html).toContain(`<span class="fact kv">long: ${"x".repeat(32)}…</span>`);
  });

  test("doing faces carry exactly one empty cover shell and other faces carry none", () => {
    const doing = cardHTML(card(), "build/doing", ctx());
    expect(doing.match(/class="cover"/g)?.length).toBe(1);
    expect(doing).toContain(`<div class="cover" data-id="${ID}"></div>`);
    expect(doing.endsWith(`<div class="cover" data-id="${ID}"></div></div>`)).toBe(true);
    const failed = cardHTML(card({ failed: true }), "build/doing", ctx());
    expect(failed.match(/class="cover"/g)?.length).toBe(1);
    for (const where of ["build/ready", "build/done", "build/published", "draft", "closed", "stranded"]) {
      const html = cardHTML(card(), where, ctx());
      expect(html).not.toContain(`class="cover"`);
    }
  });

  test("coverHTML orders graph, progress and ribbon and escapes hostile text", () => {
    const all = coverHTML({
      graph: 'graph TD\n  A["<img src=x onerror=alert(1)>"]',
      progress: { done: 3, total: 7 },
      ribbon: "building <img src=y onerror=alert(2)>",
    });
    expect(all).not.toContain("<img");
    expect(all).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(all).toContain("&lt;img src=y onerror=alert(2)&gt;");
    const graphAt = all.indexOf(`<pre class="mermaid">`);
    const progressAt = all.indexOf(`<span class="cover-progress">3 / 7</span>`);
    const ribbonAt = all.indexOf(`<span class="ribbon">`);
    expect(graphAt).toBe(0);
    expect(progressAt).toBeGreaterThan(graphAt);
    expect(ribbonAt).toBeGreaterThan(progressAt);
    expect(all).toContain(`class="ribbon">building &lt;img`);
  });

  test("coverHTML handles each single part and the all-null case", () => {
    expect(coverHTML({ graph: "graph TD\n  A-->B" })).toBe(`<pre class="mermaid">graph TD\n  A--&gt;B</pre>`);
    expect(coverHTML({ progress: { done: 0, total: 4 } })).toBe(`<span class="cover-progress">0 / 4</span>`);
    expect(coverHTML({ ribbon: "latest line" })).toBe(`<span class="ribbon">latest line</span>`);
    expect(coverHTML({ graph: "", progress: null, ribbon: "" })).toBe("");
    expect(coverHTML({})).toBe("");
    expect(coverHTML()).toBe("");
  });

  test("an empty list renders the placeholder and a non-empty list renders the cards", () => {
    expect(listHTML([], "draft", ctx())).toContain(`<div class="empty">nothing here</div>`);
    expect(listHTML(undefined, "draft", ctx())).toContain(`<div class="empty">nothing here</div>`);
    expect(listHTML([card()], "draft", ctx())).toContain(`data-id="${ID}"`);
  });

  test("holding columns show their name and count", () => {
    const empty = holdingHTML("draft", [], ctx());
    expect(empty).toContain("<span>draft</span><span>0</span>");
    expect(empty).toContain(`<div class="empty">nothing here</div>`);
    const held = holdingHTML("closed", [card()], ctx());
    expect(held).toContain("<span>closed</span><span>1</span>");
  });
});

describe("subHTML", () => {
  test("subHTML renders the cards and drops the band chrome", () => {
    const col = { id: "build", doing: [card(), card({ id: "386573dd-aaaa-bbbb-cccc-000000000002" })] };
    const html = subHTML(col, "doing", ctx());
    expect(html).toContain(`class="sub sub-doing"`);
    expect(html).toContain(`data-id="${ID}"`);
    expect(html).not.toContain("sub-name");
    expect(html).not.toContain("sub-icon");
    expect(html).not.toContain("sub-label");
    expect(html).not.toContain("sub-count");
  });

  test("empty sub-columns do not render", () => {
    expect(subHTML({ id: "build", ready: [] }, "ready", ctx())).toBe("");
    expect(subHTML({ id: "build" }, "done", ctx())).toBe("");
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [{ id: "build", action: "agent", wip: 2, gates: [], publish: "keep", full: false, ready: [], doing: [ref()], done: [], published: [] }],
        closed: [],
      },
      ctx(),
    );
    expect(html.match(/class="sub /g)?.length).toBe(1);
    expect(html).toContain(`class="sub sub-doing"`);
    for (const sentence of ["nothing waiting", "nothing in progress", "nothing done", "nothing published"]) {
      expect(html).not.toContain(sentence);
    }
  });

  test("holding columns keep the generic empty sentence", () => {
    expect(holdingHTML("draft", [], ctx())).toContain(`<div class="empty">nothing here</div>`);
    expect(holdingHTML("draft", [], ctx())).not.toContain("\u2014");
  });
});

describe("boardHTML", () => {
  const column = (over: Record<string, unknown> = {}) => ({
    id: "build",
    action: "agent",
    wip: 2,
    gates: ["go", "ui-test"],
    publish: "keep",
    full: false,
    ready: [],
    doing: [],
    done: [],
    published: [],
    ...over,
  });

  test("the column header shows a display name, action mark and WIP fraction", () => {
    const board = {
      draft: [ref({ id: "draft000-0000-0000-0000-000000000000" })],
      entry: "build",
      columns: [
        column({ full: true, published: [ref()], ready: [ref()], doing: [ref()] }),
        column({ id: "land", action: "command", wip: null, gates: [], publish: "land", ready: [ref(), ref({ id: "11111111-aaaa-bbbb-cccc-000000000002" })] }),
        column({ id: "menard-lang", action: "human", wip: null, gates: [], publish: "keep", published: [] }),
      ],
      closed: [ref()],
      stranded: [ref()],
    };
    const html = boardHTML(board, ctx());

    expect(html).toContain(`<span class="cname">Build</span>`);
    expect(html).toContain(`<span class="cact" aria-label="agent">`);
    expect(html).toContain("lucide-sparkles");
    expect(html).toContain(`<span class="cwip limit">3 / 2</span>`);
    expect(html).toContain(`<span class="cname">Land</span>`);
    expect(html).toContain(`<span class="cact" aria-label="command">`);
    expect(html).toContain("lucide-terminal");
    expect(html).toContain(`<span class="cpub" aria-label="land">`);
    expect(html).toContain("lucide-git-merge");
    expect(html).toContain(`<span class="cwip">2 / ∞</span>`);
    expect(html).toContain(`<span class="cname">Menard Lang</span>`);
    expect(html).toContain(`<span class="cact" aria-label="human">`);
    expect(html).toContain("lucide-hand");
    expect(html).toContain(`<div class="column holding"><h2><span>draft</span><span>1</span></h2>`);
    expect(html).not.toContain("<span>closed</span>");
    expect(html).not.toContain(`<div class="column holding"><h2><span>closed</span>`);
    expect(html).toContain(`<h2><span>stranded</span><span>1</span></h2>`);
  });

  test("the entry column carries the entry icon, not ⤵", () => {
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [column(), column({ id: "review", action: "human", gates: [], published: [], publish: "keep" })],
        closed: [],
      },
      ctx(),
    );
    expect(html.match(/class="centry"/g)?.length).toBe(1);
    expect(html).toContain(`<span class="centry" aria-label="entry">`);
    expect(html).toContain("lucide-log-in");
    expect(html).not.toContain("⤵");
  });

  test("an unlimited column reads 2 / ∞ and carries no occupancy wash", () => {
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [
          column({
            id: "land",
            action: "command",
            wip: null,
            gates: [],
            publish: "land",
            ready: [ref(), ref({ id: "11111111-aaaa-bbbb-cccc-000000000002" })],
          }),
        ],
        closed: [],
      },
      ctx(),
    );
    expect(html).toContain(`<span class="cwip">2 / ∞</span>`);
    expect(html).not.toContain("--fill");
  });

  test("a limited column carries --fill proportional to occupancy", () => {
    const html = boardHTML(
      { draft: [], entry: "build", columns: [column({ wip: 3, ready: [ref()] })], closed: [] },
      ctx(),
    );
    expect(html).toContain(`<span class="cwip">1 / 3</span>`);
    expect(html).toContain(`<div class="column" style="--fill: 33%">`);
  });

  test("a column at its limit marks the fraction and the well and drops the full badge", () => {
    const html = boardHTML(
      { draft: [], entry: "build", columns: [column({ full: true, wip: 1, ready: [ref()] })], closed: [] },
      ctx(),
    );
    expect(html).toContain(`class="column at-limit"`);
    expect(html).toContain(`class="cwip limit"`);
    expect(html).toContain("1 / 1");
    expect(html).not.toContain("full");
  });

  test("the meta line is gone", () => {
    const html = boardHTML({ draft: [], entry: "build", columns: [column()], closed: [] }, ctx());
    expect(html).not.toContain("cmeta");
    expect(html).not.toContain("wip 2 · gates:");
    expect(html).not.toContain("build · wip 2 · gates: go, ui-test · publish: keep");
  });

  test("the stepper counts every shown state", () => {
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [
          column({
            wip: 3,
            ready: [ref()],
            doing: [ref({ id: "11111111-aaaa-bbbb-cccc-000000000002" })],
            done: [],
            published: [ref({ id: "22222222-aaaa-bbbb-cccc-000000000002" })],
          }),
        ],
        closed: [],
      },
      ctx(),
    );
    expect(html).toContain(`<div class="cstep">`);
    for (const [sub, count, iconName] of [
      ["ready", 1, "circle"],
      ["doing", 1, "circle-dot"],
      ["done", 0, "check"],
      ["published", 1, "upload"],
    ] as const) {
      expect(html).toContain(`<span class="step step-${sub}" title="${sub} ${count}">`);
      expect(html).toContain(`class="lucide lucide-${iconName}"`);
      expect(html).toContain(`<span class="step-count">${count}</span>`);
    }
  });

  test("a keep column with no published cards has no published step", () => {
    const keep = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [column({ id: "review", action: "human", publish: "keep", ready: [ref()], published: [] })],
        closed: [],
      },
      ctx(),
    );
    expect(keep).not.toContain("step-published");
    expect(keep).not.toContain("sub-published");

    const land = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [column({ id: "land", action: "command", publish: "land", published: [] })],
        closed: [],
      },
      ctx(),
    );
    expect(land).toContain(`<span class="step step-published" title="published 0">`);
  });

  test("the column header carries an info button after the WIP fraction", () => {
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [column({ id: "menard-lang", action: "human", wip: null, gates: [], publish: "keep", published: [] })],
        closed: [],
      },
      ctx(),
    );
    const button = `<button class="cinfo" data-act="col-info" data-col="menard-lang" aria-haspopup="dialog" aria-expanded="false" aria-label="Column definition: Menard Lang" title="Column definition">`;
    expect(html).toContain(`<div class="chead" tabindex="0">`);
    expect(html).toContain(button);
    expect(html).toContain("lucide-info");
    expect(html.indexOf(`<span class="cwip">0 / ∞</span>`)).toBeLessThan(html.indexOf(button));
    expect(html.indexOf(button)).toBeLessThan(html.indexOf(`<div class="cstep">`));
  });

  test("the hover popover carries the gate count, names and publish rule", () => {
    const html = boardHTML(
      {
        draft: [],
        entry: "build",
        columns: [
          column({ wip: 2, gates: ["go", "ui-test"], publish: "keep" }),
          column({ id: "land", action: "command", wip: null, gates: [], publish: "land" }),
        ],
        closed: [],
      },
      ctx(),
    );
    expect(html).toContain(
      `<div class="cpop" role="tooltip">agent · wip 2 · gates 2: go, ui-test · publish: keep</div>`,
    );
    expect(html).toContain(`<div class="cpop" role="tooltip">command · wip ∞ · no gates · publish: land</div>`);
  });

  test("a board with no stranded cards omits the stranded column", () => {
    const html = boardHTML({ draft: [], entry: "build", columns: [column({ wip: 0, gates: [] })], closed: [] }, ctx());
    expect(html).not.toContain("stranded");
    expect(html).toContain(`<span class="cwip">0 / ∞</span>`);
    expect(html).not.toContain(`class="cpub"`);
  });
});

describe("family chips on faces", () => {
  const A = "aaaaaaaa-1111-2222-3333-444444444444";
  const B = "bbbbbbbb-1111-2222-3333-444444444444";
  const C = "cccccccc-1111-2222-3333-444444444444";

  test("card faces render parent and child chips with positions and no markup when absent", () => {
    const plain = card({ position: { column: "build", sub_column: "ready" } });
    expect(cardHTML(plain, "build/ready", ctx())).not.toContain("family");
    expect(familyFaceHTML(plain, "build")).toBe("");

    const parent = { id: A, title: "Parent card", board: "build", column: "build", sub_column: "ready" };
    const child = { id: B, title: "Child card", board: "review", column: "review", sub_column: "done" };
    const html = cardHTML(
      card({ position: { column: "build", sub_column: "doing" }, parent, children: [child] }),
      "build/doing",
      { ...ctx(), board: "build" },
    );
    expect(html).toContain(`<div class="family">`);
    expect(html).toContain(`class="family-chip parent"`);
    expect(html).toContain(`data-kind="parent"`);
    expect(html).toContain(`data-id="${A}"`);
    expect(html).toContain(`<small>build / ready</small>`);
    expect(html).toContain(`class="family-chip child"`);
    expect(html).toContain(`data-kind="child"`);
    expect(html).toContain(`data-id="${B}"`);
    expect(html).toContain(`data-board="review"`);
    expect(html).toContain(`<small>review · review / done</small>`);
    expect(html.indexOf(`data-kind="parent"`)).toBeLessThan(html.indexOf(`data-kind="child"`));
    expect(html.indexOf(`class="family"`)).toBeLessThan(html.indexOf(`class="cover"`));
  });

  test("child chips keep API order and show cross-board positions", () => {
    const first = { id: B, title: "First child", board: "review", column: "build", sub_column: "ready" };
    const second = { id: A, title: "Second child", board: "build", column: "review" };
    const html = familyFaceHTML({ id: C, children: [first, second, first] }, "build");
    expect(html).toContain(`<small>review · build / ready</small>`);
    expect(html).toContain(`<small>review</small>`);
    const ids = [...html.matchAll(/data-id="([^"]+)"/g)].map((m) => m[1]);
    expect(ids).toEqual([B, A, B]);
  });

  test("family chips escape hostile summaries and carry id and target board", () => {
    const hostile = {
      id: `x" onmouseover="boom`,
      title: `<script>alert(1)</script>`,
      board: `b" onx="1`,
      column: `c<&`,
      sub_column: `s>`,
    };
    const html = familyChipHTML(hostile, "build", "parent");
    expect(html).not.toContain("<script>");
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).toContain(`href="#card/x&quot; onmouseover=&quot;boom"`);
    expect(html).toContain(`data-id="x&quot; onmouseover=&quot;boom"`);
    expect(html).toContain(`data-board="b&quot; onx=&quot;1"`);
    expect(html).toContain(`title="Open &lt;script&gt;alert(1)&lt;/script&gt;"`);
    expect(html).toContain(`<small>b&quot; onx=&quot;1 · c&lt;&amp; / s&gt;</small>`);
    const bare = familyChipHTML({ id: A, title: "No position", board: "build" }, "build");
    expect(bare).not.toContain("<small>");
    expect(bare).toContain(`data-kind="child"`);
  });
});

describe("dependency chips, index and drawer lists", () => {
  const A = "aaaaaaaa-1111-2222-3333-444444444444";
  const B = "bbbbbbbb-1111-2222-3333-444444444444";
  const C = "cccccccc-1111-2222-3333-444444444444";
  const D = "dddddddd-1111-2222-3333-444444444444";

  const depBoard = () => ({
    draft: [],
    entry: "deps",
    columns: [
      {
        id: "deps",
        action: "agent",
        wip: null,
        gates: ["dependencies"],
        publish: "keep",
        full: false,
        ready: [],
        doing: [
          ref({
            id: C,
            title: "Child",
            depends_on: [short(A), B, "ffffffff"],
            waiting_on: [B, "ffffffff"],
          }),
        ],
        done: [],
        published: [],
      },
      {
        id: "build",
        action: "agent",
        wip: null,
        gates: [],
        publish: "keep",
        full: false,
        ready: [ref({ id: B, title: "Open dep", depends_on: [A] })],
        doing: [],
        done: [],
        published: [],
      },
      {
        id: "review",
        action: "human",
        wip: null,
        gates: [],
        publish: "keep",
        full: false,
        ready: [ref({ id: D, title: "Grandchild", depends_on: [C, C] })],
        doing: [],
        done: [],
        published: [],
      },
    ],
    closed: [ref({ id: A, title: "Done dep" })],
    stranded: [],
  });

  test("depIndex records title, position and closed for every card, holding columns included", () => {
    const index = depIndex(depBoard());
    expect(index.get(A)).toEqual({ title: "Done dep", position: "closed", closed: true });
    expect(index.get(B)).toEqual({ title: "Open dep", position: "build / ready", closed: false });
    expect(index.get(C)).toEqual({ title: "Child", position: "deps / doing", closed: false });
    expect(index.get("ffffffff")).toBeUndefined();
    expect(depIndex({}).size).toBe(0);
  });

  test("depMatch resolves exact then unique prefix and rejects unknown or ambiguous refs", () => {
    const index = depIndex(depBoard());
    expect(depMatch(A, index)[0]).toBe(A);
    expect(depMatch(short(B), index)[0]).toBe(B);
    expect(depMatch("ffffffff", index)).toEqual([null, null]);
    const ambiguous = depIndex({
      columns: [
        {
          id: "deps",
          ready: [ref({ id: "abcdef01-0000-0000-0000-000000000001" })],
          doing: [ref({ id: "abcdef01-0000-0000-0000-000000000002" })],
          done: [],
          published: [],
        },
      ],
      closed: [],
    });
    expect(depMatch("abcdef01", ambiguous)).toEqual([null, null]);
  });

  test("blocksOf returns reverse edges for a known card and empty for an unknown card or bare index", () => {
    const index = depIndex(depBoard());
    expect(blocksOf(index, A)).toEqual([C, B]);
    expect(blocksOf(index, C)).toEqual([D]);
    expect(blocksOf(index, "zzzzzzzz")).toEqual([]);
    expect(blocksOf(new Map(), A)).toEqual([]);
  });

  test("faces count dependencies instead of drawing dep chips or wait tags", () => {
    const board = depBoard();
    const html = cardHTML(board.columns[0].doing[0], "deps/doing", {
      selected: null,
      positions: new Map<string, string>(),
    });
    expect(html).toContain(`<span class="dep-count" title="3 dependencies">`);
    expect(html).not.toContain("data-dep=");
    const rendered = boardHTML(board, ctx());
    expect(rendered).not.toContain("data-dep=");
    expect(rendered).not.toContain("waiting on:");
    expect(rendered).not.toContain("wait 2");
  });

  test("dependsHTML lists resolved and unresolved dependencies, and blocksHTML lists dependents", () => {
    const board = depBoard();
    const index = depIndex(board);
    const depends = dependsHTML(board.columns[0].doing[0], index);
    expect(depends).toContain("<strong>Depends on</strong>");
    expect(depends).toContain(`<li class="dep ok" data-id="${A}" title="Done dep · closed">aaaaaaaa Done dep <small>closed</small></li>`);
    expect(depends).toContain(`<li class="dep wait" data-id="${B}" title="Open dep · build / ready">bbbbbbbb Open dep <small>build / ready</small></li>`);
    expect(depends).toContain(`<li class="dep wait" data-id="ffffffff"><span class="unresolved">unknown</span> ffffffff</li>`);
    expect(dependsHTML(card({ id: C }), index)).toBe("");
    expect(dependsHTML(card({ id: C }), new Map())).toBe("");

    expect(blocksHTML(board.columns[0].doing[0], index)).toContain("<strong>Blocks</strong>");
    expect(blocksHTML(board.columns[0].doing[0], index)).toContain("dddddddd Grandchild <small>review / ready</small>");
    const blocks = blocksHTML(board.closed[0], index);
    expect(blocks).toContain("bbbbbbbb Open dep");
    expect(blocks).toContain("cccccccc Child");
    expect(blocksHTML(card({ id: "zzzzzzzz" }), index)).toBe("");
    expect(blocksHTML(card({ id: C }), new Map())).toBe("");
  });

  test("waitingReasons names a known dependency by title and an unknown ref as unknown", () => {
    const board = depBoard();
    const index = depIndex(board);
    expect(waitingReasons(board.columns[0].doing[0], index)).toEqual([
      { ref: B, id: B, label: "Open dep", position: "build / ready", known: true },
      { ref: "ffffffff", id: null, label: "unknown: ffffffff", position: "", known: false },
    ]);
  });

  test("waitingReasons falls back to the short id when a resolved card has no title", () => {
    const board = {
      columns: [{ id: "build", ready: [ref({ id: B, title: "" })], doing: [], done: [], published: [] }],
      closed: [],
    };
    const index = depIndex(board);
    expect(waitingReasons(card({ waiting_on: [B] }), index)).toEqual([
      { ref: B, id: B, label: short(B), position: "build / ready", known: true },
    ]);
  });

  test("waitingReasons calls an ambiguous prefix unknown", () => {
    const one = "abcdef01-0000-0000-0000-000000000001";
    const two = "abcdef01-0000-0000-0000-000000000002";
    const board = {
      columns: [
        {
          id: "deps",
          ready: [ref({ id: one, title: "One" })],
          doing: [ref({ id: two, title: "Two" })],
          done: [],
          published: [],
        },
      ],
      closed: [],
    };
    const index = depIndex(board);
    expect(waitingReasons(card({ waiting_on: ["abcdef01"] }), index)).toEqual([
      { ref: "abcdef01", id: null, label: "unknown: abcdef01", position: "", known: false },
    ]);
  });

  test("waitingReasons is empty when waiting_on is absent or empty", () => {
    const index = depIndex(depBoard());
    expect(waitingReasons(card(), index)).toEqual([]);
    expect(waitingReasons(card({ waiting_on: [] }), index)).toEqual([]);
  });

  test("waitingHTML shows and escapes the resolver waiting_reason", () => {
    const board = depBoard();
    const index = depIndex(board);
    const waiting = card({ waiting_on: [B], waiting_reason: "dependency cycle: a → <b> → a; waiting on b" });
    const html = waitingHTML(waiting, index);
    expect(html).toContain(`<p class="dep-reason">dependency cycle: a → &lt;b&gt; → a; waiting on b</p>`);
    expect(html).not.toContain("<b>");
    expect(html.indexOf('<p class="dep-reason">')).toBeLessThan(html.indexOf("<ul>"));
    expect(html).toContain("<strong>Waiting on</strong>");
    const reasonOnly = waitingHTML(card({ waiting_reason: "failed dependency d1" }), index);
    expect(reasonOnly).toBe('<div class="deps"><p class="dep-reason">failed dependency d1</p></div>');
    expect(waitingHTML(card({ waiting_reason: "" }), index)).toBe("");
  });

  test("waitingHTML lists every waiting entry with its position, and is empty when none", () => {
    const board = depBoard();
    const index = depIndex(board);
    const html = waitingHTML(board.columns[0].doing[0], index);
    expect(html).toContain("<strong>Waiting on</strong>");
    expect(html).toContain(
      `<li class="dep wait" data-id="${B}" title="Open dep · build / ready">bbbbbbbb Open dep <small>build / ready</small></li>`,
    );
    expect(html).toContain(`<li class="dep wait" data-id="ffffffff"><span class="unresolved">unknown: ffffffff</span></li>`);
    expect(waitingHTML(card(), index)).toBe("");
    expect(waitingHTML(card({ waiting_on: [] }), index)).toBe("");
  });

  test("an ambiguous prefix stays unresolved", () => {
    const one = "abcdef01-0000-0000-0000-000000000001";
    const two = "abcdef01-0000-0000-0000-000000000002";
    const board = {
      columns: [
        {
          id: "deps",
          ready: [ref({ id: one, title: "One", depends_on: ["abcdef01"] })],
          doing: [ref({ id: two, title: "Two" })],
          done: [],
          published: [],
        },
      ],
      closed: [],
    };
    const index = depIndex(board);
    const html = dependsHTML(board.columns[0].ready[0], index);
    expect(html).toContain(`<li class="dep wait" data-id="abcdef01"><span class="unresolved">unknown</span> abcdef01</li>`);
    expect(blocksHTML(board.columns[0].doing[0], index)).toBe("");
    const faceHtml = cardHTML(board.columns[0].ready[0], "deps/ready", {
      selected: null,
      positions: new Map<string, string>(),
    });
    expect(faceHtml).toContain(`<span class="dep-count" title="1 dependencies">`);
    expect(faceHtml).not.toContain("data-dep=");
  });
});

describe("actionsHTML", () => {
  test("draft cards get icon buttons for submit, delete, reorder and refresh", () => {
    const draft = actionsHTML(card({ position: { column: "draft" } }));
    for (const [act, iconName, label] of [
      ["submit", "send", "Submit"],
      ["delete", "trash-2", "Delete card"],
      ["top", "chevrons-up", "Top"],
      ["up", "arrow-up", "Up"],
      ["down", "arrow-down", "Down"],
      ["refresh", "refresh-cw", "Refresh"],
    ] as const) {
      expect(draft).toContain(`data-act="${act}"`);
      expect(draft).toContain(`title="${label}" aria-label="${label}"`);
      expect(draft).toContain(`lucide-${iconName}`);
    }
    expect(draft).not.toContain(`data-act="restart"`);
  });

  test("actionsHTML offers delete in every column except while running or after a land run", () => {
    for (const c of [
      card({ position: { column: "draft" } }),
      card({ position: { column: "intake", sub_column: "ready" } }),
      card({ position: { column: "build", sub_column: "doing" } }),
      card({ position: { column: "build", sub_column: "done" } }),
      card({ position: { column: "build", sub_column: "published" } }),
      card({ failed: true }),
      card({ position: { column: "closed" } }),
      card({ position: { column: "stranded" } }),
      card({ last_run: { kind: "publish" } }),
    ]) {
      const html = actionsHTML(c);
      expect(html).toContain(`data-act="delete" class="danger" title="Delete card" aria-label="Delete card"`);
      expect(html).toContain("lucide-trash-2");
    }
    expect(actionsHTML(card({ running: "build" }))).not.toContain(`data-act="delete"`);
    expect(actionsHTML(card({ last_run: { kind: "land" } }))).not.toContain(`data-act="delete"`);
  });

  test("closed cards get delete, refresh and progress and no reorder glyphs", () => {
    const closed = actionsHTML(card({ position: { column: "closed" } }));
    expect(closed.match(/<button /g)?.length).toBe(3);
    expect(closed).toContain(`data-act="delete"`);
    expect(closed).toContain(`data-act="refresh"`);
    expect(closed).toContain("lucide-refresh-cw");
    expect(closed).toContain(`data-act="progress"`);
    expect(closed).not.toContain(`data-act="top"`);
    expect(closed).not.toContain("lucide-chevrons-up");
    expect(closed).not.toContain("lucide-arrow-up");
    expect(closed).not.toContain("lucide-arrow-down");
  });

  test("actionsHTML includes the card progress info control with dialog attributes", () => {
    for (const c of [
      card({ position: { column: "draft" } }),
      card({ awaiting: "review" }),
      card({ failed: true }),
      card({ position: { column: "build", sub_column: "doing" } }),
      card({ position: { column: "closed" } }),
    ]) {
      const html = actionsHTML(c);
      expect(html).toContain(
        `<button class="cinfo" data-act="progress" aria-haspopup="dialog" aria-expanded="false" aria-label="Card progress" title="Card progress">`,
      );
      expect(html).toContain("lucide-info");
    }
  });

  test("Pass and Fail leave the toolbar for the now strip", () => {
    const open = actionsHTML(card({ awaiting: "review" }));
    expect(open).not.toContain(`data-act="pass"`);
    expect(open).not.toContain(`data-act="fail"`);
    expect(open).toContain(`data-act="up"`);
    expect(open).toContain(`data-act="down"`);
    expect(open).toContain(`data-act="delete"`);
    expect(open).not.toContain(`data-act="restart"`);
  });

  test("a failed card offers restart as a rotate-ccw primary action", () => {
    const failed = actionsHTML(card({ failed: true }));
    expect(failed).toContain(`data-act="restart" class="primary" title="Restart" aria-label="Restart"`);
    expect(failed).toContain("lucide-rotate-ccw");
  });

  test("a failed draft and a failed closed card still offer no restart", () => {
    const draft = actionsHTML(card({ failed: true, position: { column: "draft" } }));
    expect(draft).not.toContain(`data-act="restart"`);
    const closed = actionsHTML(card({ failed: true, position: { column: "closed" } }));
    expect(closed).not.toContain(`data-act="restart"`);
  });
});

describe("seatsHTML", () => {
  const run = {
    started_at: "2026-12-21T19:47:46Z",
    ended_at: "",
    column: "build",
    step: "action",
    model: "pi/claude-sonnet",
  };
  const now = Date.parse("2026-12-21T19:59:50Z");
  const index = new Map([
    [ID, { title: "Make the web UI testable", column: "build", sub_column: "doing", last_run: run }],
    ["11111111-aaaa-bbbb-cccc-000000000002", { title: "Other card", column: "review", sub_column: "ready", last_run: null }],
  ]);

  test("a free slot is a quiet seat with no card id", () => {
    const html = seatsHTML({ held: 0, slots: 1 }, { index, now });
    expect(html).toContain(`<button class="seat free" aria-label="slot 0 free">`);
    expect(html).toContain("lucide-circle");
    expect(html).not.toContain("data-id");
  });

  test("a held seat shows the truncated title, column and live elapsed with custom detail attributes and no native title", () => {
    const html = seatsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index, now },
    );
    expect(html).toContain(
      `<button class="seat held running" data-id="${ID}" data-slot="0" aria-label="Make the web UI testable · build / doing · 12m 04s">`,
    );
    expect(html).toContain(`<span class="seat-title">Make the web UI testable</span>`);
    expect(html).toContain(`<span class="seat-where">build / doing</span>`);
    expect(html).toContain(`<span class="elapsed" data-started-at="2026-12-21T19:47:46Z">12m 04s</span>`);
    expect(html).not.toContain(`title="Make the web UI testable`);
  });

  test("a held seat truncates a long title and shows a static ended elapsed without a live stamp", () => {
    const long = new Map([
      [
        ID,
        {
          title: "A very long card title that will not fit on a seat",
          column: "build",
          sub_column: null,
          last_run: { ...run, ended_at: "2026-12-21T19:49:00Z" },
        },
      ],
    ]);
    const html = seatsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "idle" }] },
      { index: long, now },
    );
    expect(html).toContain(`<span class="seat-title">${"A very long card title that will not fit on a seat".slice(0, 28)}…</span>`);
    expect(html).toContain(`<span class="seat-where">build</span>`);
    expect(html).toContain(`<span class="elapsed">1m 14s</span>`);
    expect(html).not.toContain("data-started-at");
    expect(html).toContain(`aria-label="${"A very long card title that will not fit on a seat".slice(0, 28)}… · build · 1m 14s"`);
  });

  test("a held seat omits elapsed when the card has no last run", () => {
    const plain = new Map([[ID, { title: "No run", column: "build", sub_column: null, last_run: null }]]);
    const html = seatsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "idle" }] },
      { index: plain, now },
    );
    expect(html).toContain(`<span class="seat-title">No run</span>`);
    expect(html).toContain(`<span class="seat-where">build</span>`);
    expect(html).not.toContain("elapsed");
  });

  test("a compact held off-board seat shows its duration in the seat and aria-label", () => {
    const folded = new Map([[ID, { title: "Off-board card", column: "review", sub_column: null, last_run: run }]]);
    const html = seatsHTML(
      { held: 1, slots: 5, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index: folded, now },
    );
    expect(html).not.toContain(`data-wide="1"`);
    expect(html).toContain(`<span class="elapsed" data-started-at="2026-12-21T19:47:46Z">12m 04s</span>`);
    expect(html).toContain(`aria-label="Off-board card · review · 12m 04s"`);
  });

  test("the pool count reads held / slots and the stepper carries its deltas", () => {
    const html = seatsHTML(
      { held: 1, slots: 3, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index, now },
    );
    expect(html).toContain(`<span class="seats-count">1 / 3</span>`);
    expect(html).toContain(`data-pool="-1"`);
    expect(html).toContain(`data-pool="1"`);
    expect(html).toContain(`>−</button>`);
    expect(html).toContain(`>+</button>`);
  });

  test("a pool of four or fewer marks the seats wide", () => {
    expect(seatsHTML({ held: 0, slots: 4 }, { index, now })).toContain(`data-wide="1"`);
    expect(seatsHTML({ held: 0, slots: 5 }, { index, now })).not.toContain(`data-wide="1"`);
  });

  test("the seat escapes a card title containing markup", () => {
    const hostile = new Map([[ID, { title: `<img src=x>`, column: "build", sub_column: "ready", last_run: null }]]);
    const html = seatsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index: hostile, now },
    );
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x&gt;");
  });

  test("no seat prints the card UUID", () => {
    const html = seatsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index, now },
    );
    const stripped = html.replace(/data-id="[^"]*"/g, "").replace(/aria-label="[^"]*"/g, "");
    expect(stripped).not.toContain(ID);
  });

  test("seatsHTML defaults to an empty index and the current clock", () => {
    const html = seatsHTML({ held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] });
    expect(html).toContain(`<span class="seat-title">386573dd</span>`);
    expect(html).not.toContain("elapsed");
  });

  test("sessionSeatHTML renders distinct button with idle, working, replied states and sparkles icon", () => {
    const idle = sessionSeatHTML("idle", "build");
    expect(idle).toContain(`class="session-seat idle"`);
    expect(idle).toContain(`aria-label="Session idle · build"`);
    expect(idle).toContain(`title="Session idle · build"`);
    expect(idle).toContain("lucide-sparkles");
    expect(idle).not.toContain("data-id");

    const working = sessionSeatHTML("working", "build");
    expect(working).toContain(`class="session-seat working"`);
    expect(working).toContain(`aria-label="Session working · build"`);
    expect(working).toContain(`title="Session working · build"`);

    const replied = sessionSeatHTML("replied", "build");
    expect(replied).toContain(`class="session-seat replied"`);
    expect(replied).toContain(`aria-label="Session replied · build"`);
    expect(replied).toContain(`title="Session replied · build"`);

    const fallback = sessionSeatHTML("unknown");
    expect(fallback).toContain(`class="session-seat idle"`);
    expect(fallback).toContain(`aria-label="Session idle"`);
    expect(sessionSeatHTML("unknown", "build")).toContain(`aria-label="Session idle · build"`);
  });
});

