import { describe, expect, test } from "bun:test";
import { actionsHTML, agentsHTML, boardHTML, cardHTML, esc, holdingHTML, listHTML, metaBits, short, where } from "../src/html";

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

const ctx = (selected: string | null = null, prev: Record<string, string> = {}) => ({
  selected,
  positions: new Map<string, string>(Object.entries(prev)),
});

describe("esc, short, where, metaBits", () => {
  test("esc ends a hostile title harmless and short keeps eight characters", () => {
    expect(esc(`<img src=x onerror="alert('x')"> & co`)).toBe("&lt;img src=x onerror=&quot;alert('x')&quot;&gt; &amp; co");
    expect(esc(undefined)).toBe("");
    expect(short(ID)).toBe("386573dd");
  });

  test("where names the column and the sub-column when there is one", () => {
    expect(where(card())).toBe("build / doing");
    expect(where(card({ position: { column: "draft" } }))).toBe("draft");
  });

  test("metaBits lists the failing and active state of a card", () => {
    expect(metaBits(card())).toBe("386573dd · build / doing · normal · rev 3");
    expect(metaBits(card({ running: "build", awaiting: "review", failed: true, attempts: 2 }))).toBe(
      "386573dd · build / doing · normal · rev 3 · running build · awaits review · FAILED after 2",
    );
  });
});

describe("cardHTML, listHTML, holdingHTML", () => {
  test("cards carry the failed, running, awaiting, selected and flash classes and tags", () => {
    const failed = card({ title: `<img src=x onerror=alert(1)>`, priority: "high", failed: true, attempts: 2 });
    const html = cardHTML(failed, "build/doing", ctx(ID, { [ID]: "build/ready" }));
    expect(html).toContain(`class="card failed sel flash"`);
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).toContain(`<span class="tag high">high</span>`);
    expect(html).toContain(`<span class="tag fail">failed</span>`);
    expect(html).toContain(`tries 2`);

    const running = cardHTML(card({ running: "build" }), "build/doing", ctx());
    expect(running).toContain(`class="card running"`);
    expect(running).toContain("▶ build");

    const awaiting = cardHTML(card({ awaiting: "review" }), "review", ctx());
    expect(awaiting).toContain(`class="card awaiting"`);
    expect(awaiting).toContain("awaits review");

    const plain = ctx();
    const same = cardHTML(card(), "build/doing", plain);
    expect(same).toContain(`class="card"`);
    expect(same).not.toContain("flash");
    expect(plain.positions.get(ID)).toBe("build/doing");
    expect(cardHTML(card(), "build/doing", plain)).not.toContain("flash");
  });

  test("an empty list renders the placeholder and a non-empty list renders the cards", () => {
    expect(listHTML([], "draft", ctx())).toContain(`<div class="empty">—</div>`);
    expect(listHTML(undefined, "draft", ctx())).toContain(`<div class="empty">—</div>`);
    expect(listHTML([card()], "draft", ctx())).toContain(`data-id="${ID}"`);
  });

  test("holding columns show their name and count", () => {
    const empty = holdingHTML("draft", [], ctx());
    expect(empty).toContain("<span>draft</span><span>0</span>");
    expect(empty).toContain(`<div class="empty">—</div>`);
    const held = holdingHTML("closed", [card()], ctx());
    expect(held).toContain("<span>closed</span><span>1</span>");
  });
});

describe("boardHTML", () => {
  const column = (over: Record<string, unknown> = {}) => ({
    id: "build",
    action: "build",
    wip: 2,
    gates: ["go", "ui-test"],
    publish: "auto",
    full: false,
    ready: [],
    doing: [],
    done: [],
    published: [],
    ...over,
  });

  test("column headings carry the entry marker, meta line, gates and publish rules", () => {
    const board = {
      draft: [card({ id: "draft000-0000-0000-0000-000000000000", position: { column: "draft" } })],
      entry: "build",
      columns: [
        column({ full: true, gates: ["go", "ui-test"], publish: "keep", published: [card()], ready: [card()], doing: [card()] }),
        column({ id: "land", action: "land", wip: null, gates: [], publish: "auto" }),
        column({ id: "review", action: "review", wip: null, gates: [], publish: "keep", published: [] }),
      ],
      closed: [card({ position: { column: "closed" } })],
      stranded: [card({ position: { column: "stranded" } })],
    };
    const html = boardHTML(board, ctx());

    expect(html).toContain(`<span>build ⤵</span><span>3</span>`);
    expect(html).toContain(`<div class="column full">`);
    expect(html).toContain("build · wip 2 · gates: go, ui-test · publish: keep");
    expect(html).toContain(`<div class="sub"><div class="sub-name">published</div>`);

    expect(html).toContain(`<span>land</span>`);
    expect(html).not.toContain("land ⤵");
    const land = html.slice(html.indexOf(`<span>land</span>`), html.indexOf(`<span>review</span>`));
    expect(land).toContain("land · wip ∞ · publish: auto");
    expect(land).not.toContain("gates:");
    expect(html).toContain(`<div class="column holding"><h2><span>draft</span><span>1</span></h2>`);
    expect(html).toContain(`<div class="column holding"><h2><span>closed</span><span>1</span></h2>`);
    expect(html).toContain(`<h2><span>stranded</span><span>1</span></h2>`);

    // review keeps publish=keep with no published cards, so it has no published sub-column
    const review = html.slice(html.indexOf('<span>review</span>'));
    expect(review).not.toContain("published");
  });

  test("a board with no stranded cards omits the stranded column", () => {
    const html = boardHTML({ draft: [], entry: "build", columns: [column({ wip: 0, gates: [], publish: "" })], closed: [] }, ctx());
    expect(html).not.toContain("stranded");
    expect(html).toContain("build · wip ∞");
    expect(html).not.toContain("publish:");
  });
});

describe("actionsHTML", () => {
  test("draft cards get submit and reorder, open cards get restart, closed get refresh only", () => {
    const draft = actionsHTML(card({ position: { column: "draft" } }));
    expect(draft).toContain(`data-act="submit" class="primary"`);
    expect(draft).toContain(`data-act="top"`);
    expect(draft).not.toContain(`data-act="restart"`);

    const open = actionsHTML(card({ awaiting: "review" }));
    expect(open).toContain(`data-act="pass" class="primary"`);
    expect(open).toContain(`data-act="fail" class="danger"`);
    expect(open).toContain(`data-act="restart" class=""`);
    expect(open).toContain(`data-act="up"`);
    expect(open).toContain(`data-act="down"`);
    expect(open).toContain(`data-act="refresh" class="ghost"`);

    const failed = actionsHTML(card({ failed: true }));
    expect(failed).toContain(`data-act="restart" class="primary"`);

    const closed = actionsHTML(card({ position: { column: "closed" } }));
    expect(closed).toBe(`<button data-act="refresh" class="ghost">⟳</button>`);
  });
});

describe("agentsHTML", () => {
  test("free and held slots are named with the slot card's state", () => {
    const html = agentsHTML({
      held: 1,
      slots: 2,
      running: [{ slot: 0, cardId: ID, piStatus: "running" }],
    });
    expect(html).toContain("agents 1/2");
    expect(html).toContain(`<span class="slot running" data-id="${ID}" title="${ID}">#0 386573dd running</span>`);
    expect(html).toContain(`<span class="slot" title="free">#1 free</span>`);
  });

  test("a pool with no running entries shows every slot free", () => {
    const html = agentsHTML({ held: 0, slots: 1 });
    expect(html).toContain(`<span class="slot" title="free">#0 free</span>`);
  });

  test("a running slot shows its elapsed time and run tooltip", () => {
    const run = {
      started_at: "2026-12-21T19:47:46Z",
      ended_at: "",
      column: "build",
      step: "action",
      model: "pi/claude-sonnet",
    };
    const now = Date.parse("2026-12-21T19:59:50Z");
    const html = agentsHTML(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { runs: new Map([[ID, run]]), now },
    );
    expect(html).toContain(`<span class="elapsed">12m 04s</span>`);
    expect(html).toContain(`title="${ID} · build / action · pi/claude-sonnet"`);
    expect(html).toContain("#0 386573dd running <span class=\"elapsed\">12m 04s</span></span>");
  });

  test("an idle slot and a free slot show no timer", () => {
    const OTHER = "11111111-aaaa-bbbb-cccc-000000000002";
    const finished = {
      started_at: "2026-12-21T19:47:46Z",
      ended_at: "2026-12-21T19:49:00Z",
      column: "build",
      step: "action",
      model: "pi/claude-sonnet",
    };
    const html = agentsHTML(
      {
        held: 2,
        slots: 3,
        running: [
          { slot: 0, cardId: ID, piStatus: "idle" },
          { slot: 1, cardId: OTHER, piStatus: "running" },
        ],
      },
      { runs: new Map([[ID, finished]]), now: Date.parse("2026-12-21T19:59:50Z") },
    );
    expect(html).not.toContain("elapsed");
    expect(html).toContain(`<span class="slot idle" data-id="${ID}" title="${ID}">#0 386573dd idle</span>`);
    expect(html).toContain(`<span class="slot running" data-id="${OTHER}" title="${OTHER}">#1 11111111 running</span>`);
    expect(html).toContain(`<span class="slot" title="free">#2 free</span>`);
  });

  test("agentsHTML defaults to no runs and the current clock", () => {
    const html = agentsHTML({ held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] });
    expect(html).toContain(`<span class="slot running" data-id="${ID}" title="${ID}">#0 386573dd running</span>`);
    expect(html).not.toContain("elapsed");
  });
});
