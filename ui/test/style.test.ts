import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { atRule, contrast, parseCSS, specificity, withoutRoot } from "./css";
import { BOARD } from "../src/zoom";
import { NAV_SIZE } from "../src/navigator";

// The stylesheet contract: only the decisions the card fixed are asserted here, never every
// declaration.
const raw = readFileSync(new URL("../public/style.css", import.meta.url), "utf8");
const indexHTML = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");
const css = raw.replace(/\/\*[\s\S]*?\*\//g, "");
const proseRaw = readFileSync(new URL("../public/prose.css", import.meta.url), "utf8");
const rules = parseCSS(raw);
const proseRules = parseCSS(proseRaw);
const decl = (selector: string, prop: string) => rules.get(selector)?.get(prop);

const PALETTE: Record<string, string> = {
  "--canvas": "#F6F3EE",
  "--well": "#EBE6DC",
  "--card": "#FFFDF8",
  "--ink": "#1F1C18",
  "--muted": "#6F6A63",
  "--faint": "#9A948C",
  "--hairline": "#E4DFD6",
  "--pine": "#2F5D50",
  "--pine-soft": "#DCE8E3",
  "--ochre": "#B8873A",
  "--ochre-soft": "#F4E9D2",
  "--tide": "#2E5F7A",
  "--tide-soft": "#DDE9EC",
  "--rust": "#9C4A32",
  "--fjord": "#3D5568",
  "--moss": "#5A7A4E",
};

describe("hidden", () => {
  test("[hidden] beats every author display rule, so hidden panel views take no space", () => {
    expect(decl("[hidden]", "display")).toBe("none !important");
    expect(decl(".files-tab-view", "display")).toBe("flex");
  });
});

describe("report view", () => {
  test("report view centres 1280px content on canvas with card charts", () => {
    expect(decl(".report-view", "background")).toBe("var(--canvas)");
    expect(decl(".report-view", "overflow")).toBe("auto");
    expect(decl(".report-view", "flex")).toBe("1");
    expect(decl(".report-page", "max-width")).toBe("1280px");
    expect(decl(".report-page", "margin-inline")).toBe("auto");
    expect(decl(".report-page", "padding")).toBe("var(--space-4)");
    expect(decl(".report-section", "background")).toBe("var(--card)");
    expect(decl(".report-chart", "background")).toBe("var(--card)");
    expect(decl(".flow", "background")).toBe("var(--card)");
    const shell = indexHTML.slice(indexHTML.indexOf('<div id="board-shell">'), indexHTML.indexOf('<aside id="panel"'));
    expect(shell).toContain('<main id="board"><div id="board-sizer"><div id="board-canvas"></div></div></main>');
    expect(shell).toContain('id="report-view"');
    expect(shell).toContain('data-action="back-to-board"');
    expect(indexHTML).not.toContain('id="report-tab"');
  });
});

describe("overview wordmark", () => {
  test("the wordmark keeps the one-line header and uses only root tokens", () => {
    expect(indexHTML).toContain('id="wordmark"');
    expect(indexHTML).toContain('id="wordmark-dest"');
    expect(indexHTML).toContain('id="wordmark-glyph"');
    expect(indexHTML).not.toContain("<strong>ai-harness</strong>");
    expect(decl("header", "height")).toBe("var(--header-h)");
    expect(decl("header", "flex-wrap")).toBe("nowrap");
    expect(decl(".wordmark", "flex")).toBe("0 0 auto");
    expect(decl(".wordmark", "white-space")).toBe("nowrap");
    expect(decl(".wordmark", "color")).toBe("var(--ink)");
    expect(decl(".wordmark-dest", "background")).toBe("var(--card)");
    expect(decl(".wordmark-dest", "color")).toBe("var(--muted)");
    expect(decl(".wm-needs", "background")).toBe("var(--ochre-soft)");
    expect(decl(".wm-needs", "color")).toBe("var(--ochre)");
    expect(decl(".wm-working", "background")).toBe("var(--pine-soft)");
    expect(decl(".wm-working", "color")).toBe("var(--pine)");
    expect(decl(".wm-warning", "background")).toBe("var(--ochre-soft)");
    expect(decl(".wm-warning", "color")).toBe("var(--rust)");
    expect(decl(".wordmark-glyph", "display")).toBe("inline-flex");
  });
});

describe("overview board strips and summary", () => {
  test("summary and board strips use root tokens without literal colours", () => {
    expect(decl(".ov-summary", "display")).toBe("flex");
    expect(decl(".ov-summary", "flex-wrap")).toBe("wrap");
    expect(decl(".ov-summary", "background")).toBe("var(--card)");
    expect(decl(".ov-summary", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-health-item", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-health-item", "color")).toBe("var(--rust)");
    expect(decl(".ov-health-ok", "background")).toBe("var(--pine-soft)");
    expect(decl(".ov-health-ok", "color")).toBe("var(--pine)");
    expect(decl(".ov-health-stream_disconnected", "background")).toBe("var(--well)");
    expect(decl(".ov-health-stream_disconnected", "color")).toBe("var(--muted)");
    expect(decl(".ov-seat-capacity", "color")).toBe("var(--muted)");
    expect(decl(".ov-throughput", "display")).toBe("flex");
    expect(decl(".ov-throughput", "flex-wrap")).toBe("wrap");
    expect(decl(".ov-throughput-project", "background")).toBeUndefined();
    expect(decl(".ov-throughput-project", "color")).toBe("var(--ink)");
    expect(decl(".ov-strips", "display")).toBe("flex");
    expect(decl(".ov-strips", "flex-direction")).toBe("column");
    expect(decl(".ov-strip-owner", "display")).toBe("flex");
    expect(decl(".ov-strip-owner", "flex-direction")).toBe("column");
    expect(decl(".ov-strip-owner-name", "color")).toBe("var(--ink)");
    expect(decl(".ov-strip-owner-name", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-strip-project", "display")).toBe("flex");
    expect(decl(".ov-strip-project", "flex-direction")).toBe("column");
    expect(decl(".ov-strip-project-name", "color")).toBe("var(--muted)");
    expect(decl(".ov-strip-board", "background")).toBe("var(--card)");
    expect(decl(".ov-strip-board", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-strip-board-head", "display")).toBe("flex");
    expect(decl(".ov-strip-board-head", "flex-wrap")).toBe("wrap");
    expect(decl(".ov-strip-board-name", "margin")).toBe("0");
    expect(decl('.ov-strip-board[data-inactive="true"]', "background")).toBe("var(--well)");
    expect(decl('.ov-strip-board[data-inactive="true"]', "color")).toBe("var(--faint)");
    expect(decl('.ov-strip-board[data-inactive="true"] .ov-strip-board-name .ov-board-link', "color")).toBe("var(--faint)");
    expect(decl('.ov-strip-board[data-inactive="true"] .ov-activity', "color")).toBe("var(--faint)");
    expect(decl(".ov-strip-cols", "display")).toBe("flex");
    expect(decl(".ov-strip-cols", "flex-wrap")).toBe("wrap");
    expect(decl(".ov-strip-cols", "min-width")).toBe("0");
    expect(decl(".ov-strip-cols", "overflow-x")).toBeUndefined();
    expect(decl(".ov-strip-col", "background")).toBe("var(--well)");
    expect(decl(".ov-strip-col", "color")).toBe("var(--ink)");
    expect(decl(".ov-strip-col", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("button.ov-strip-col:hover", "border-color")).toBe("var(--hairline)");
    expect(decl('button.ov-strip-col[aria-expanded="true"]', "border-color")).toBe("var(--hairline)");
    expect(decl("button.ov-strip-col:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".ov-strip-col-name", "font-weight")).toBe("600");
    expect(decl(".ov-strip-col-count", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ov-strip-col-mark", "width")).toBe("12px");
    expect(decl('.ov-strip-col[data-state="blocked"]', "color")).toBe("var(--rust)");
    expect(decl('.ov-strip-col[data-state="blocked"]', "font-weight")).toBe("700");
    expect(decl('.ov-strip-col[data-state="human"]', "color")).toBe("var(--tide)");
    expect(decl('.ov-strip-col[data-state="human"]', "font-weight")).toBe("700");
    expect(decl('.ov-strip-col[data-state="waiting"]', "color")).toBe("var(--ochre)");
    expect(decl('.ov-strip-col[data-state="waiting"]', "font-weight")).toBe("700");
    expect(decl('.ov-strip-col[data-state="ok"]', "color")).toBe("var(--pine)");
    expect(decl('.ov-strip-col[data-state="ok"]', "font-weight")).toBe("700");
    expect(decl('.ov-strip-col[data-state="idle"]', "color")).toBe("var(--muted)");
    expect(decl('.ov-strip-col[data-state="idle"]', "font-weight")).toBe("400");
    expect(decl('.ov-strip-col[data-full="true"]', "background")).toBe("var(--ochre-soft)");
    expect(decl('.ov-strip-col[data-full="true"]', "color")).toBe("var(--rust)");
    expect(decl('.ov-strip-col[data-full="true"] .ov-strip-col-count', "color")).toBe("var(--rust)");
    expect(decl('.ov-strip-col[data-zero="true"] .ov-strip-col-count', "color")).toBe("var(--faint)");
    expect(decl(".ov-activity-dot", "background")).toBe("var(--faint)");
    expect(decl(".ov-activity-working", "color")).toBe("var(--pine)");
    expect(decl(".ov-activity-needs_you", "color")).toBe("var(--ochre)");
    expect(decl(".ov-activity-stalled", "color")).toBe("var(--ochre)");
    expect(decl(".ov-activity-silent", "color")).toBe("var(--faint)");
    expect(decl(".ov-board-link", "color")).toBe("var(--ink)");
    expect(decl(".ov-board-link:hover", "color")).toBe("var(--pine)");
    for (const removed of [
      ".ov-columns",
      ".ov-column",
      ".ov-column[data-full=\"true\"]",
      ".ov-card-link",
      ".ov-card-title",
      ".ov-card-id",
      ".ov-card-verbs",
      ".ov-verb",
      ".ov-verb-running",
      ".ov-log-tail",
      ".ov-seams",
      ".ov-seam",
      ".ov-board-oldest",
      ".ov-board-empty",
      ".ov-project-head",
      ".ov-group-name",
      ".ov-summary-facts",
      ".ov-oldest",
      ".ov-spark",
      ".ov-spark-bar",
      ".ov-wip-item",
      ".ov-wip-limits",
      ".ov-wip-at-limit",
      ".ov-wip-full",
      ".ov-wip-none",
      ".ov-pipeline",
      ".ov-project-group",
      ".ov-board-row",
      ".ov-row-project",
      ".ov-board-age",
      ".ov-board-thin",
      ".ov-col-tokens",
      ".ov-col-token",
      ".ov-col-name",
      ".ov-col-occ",
      ".ov-col-zero",
      ".ov-col-full",
      ".ov-quiet-line",
      ".ov-quiet-project",
      ".ov-quiet-toggle",
      ".ov-quiet-silent",
      ".ov-quiet-frozen",
      ".ov-quiet-label",
      ".ov-quiet-board",
    ]) {
      expect(rules.has(removed)).toBe(false);
    }
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
  });

  test("the cards in progress panel is a header-less card-surface block with owner headings, board blocks and divided rows", () => {
    expect(decl(".ov-progress", "display")).toBe("flex");
    expect(decl(".ov-progress", "flex-direction")).toBe("column");
    expect(decl(".ov-progress", "gap")).toBe("var(--space-3)");
    expect(decl(".ov-progress", "padding")).toBe("var(--space-4)");
    expect(decl(".ov-progress", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress", "border-radius")).toBe("var(--r-col)");
    expect(decl(".ov-progress", "background")).toBe("var(--card)");
    expect(rules.has(".ov-progress-head")).toBe(false);
    expect(rules.has(".ov-progress-heading")).toBe(false);
    expect(rules.has(".ov-progress-total")).toBe(false);
    expect(decl(".ov-progress-owner-group", "display")).toBe("flex");
    expect(decl(".ov-progress-owner-group", "flex-direction")).toBe("column");
    expect(decl(".ov-progress-owner-group", "gap")).toBe("var(--space-3)");
    expect(decl(".ov-progress-owner", "margin")).toBe("0");
    expect(decl(".ov-progress-owner", "padding-bottom")).toBe("var(--space-1)");
    expect(decl(".ov-progress-owner", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress-owner", "color")).toBe("var(--ink)");
    expect(decl(".ov-progress-owner", "font-size")).toBe("13px");
    expect(decl(".ov-progress-owner", "text-transform")).toBeUndefined();
    expect(decl(".ov-progress-owner", "letter-spacing")).toBeUndefined();
    expect(decl(".ov-progress-owner", "font-weight")).not.toBe("600");
    for (const prop of ["margin", "padding-bottom", "border-bottom", "color", "font-size"]) {
      expect(decl(".ov-progress-owner", prop)).toBe(decl(".ov-strip-owner-name", prop));
    }
    expect(decl(".ov-progress-project-group", "display")).toBe("flex");
    expect(decl(".ov-progress-project-group", "flex-direction")).toBe("column");
    expect(decl(".ov-progress-project-group", "gap")).toBe("var(--space-2)");
    expect(decl(".ov-progress-project", "margin")).toBe("0");
    expect(decl(".ov-progress-project", "color")).toBe("var(--ink)");
    expect(decl(".ov-progress-project", "font-size")).toBe("13px");
    expect(decl(".ov-progress-project", "font-weight")).toBe("600");
    expect(decl(".ov-progress-board-group", "display")).toBe("flex");
    expect(decl(".ov-progress-board-group", "flex-direction")).toBe("column");
    expect(decl(".ov-progress-board-group", "overflow")).toBe("hidden");
    expect(decl(".ov-progress-board-group", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress-board-group", "border-radius")).toBe("var(--r-card)");
    expect(decl(".ov-progress-board-group", "background")).toBe("var(--canvas)");
    expect(decl(".ov-progress-board", "display")).toBe("flex");
    expect(decl(".ov-progress-board", "align-items")).toBe("center");
    expect(decl(".ov-progress-board", "gap")).toBe("var(--space-2)");
    expect(decl(".ov-progress-board", "margin")).toBe("0");
    expect(decl(".ov-progress-board", "padding")).toBe("var(--space-2) var(--space-3)");
    expect(decl(".ov-progress-board", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress-board", "background")).toBe("var(--well)");
    expect(decl(".ov-progress-board", "color")).toBe("var(--ink)");
    expect(decl(".ov-progress-board", "font-size")).toBe("12px");
    expect(decl(".ov-progress-board", "font-weight")).toBe("600");
    expect(decl(".ov-progress-count", "margin-left")).toBe("auto");
    expect(decl(".ov-progress-count", "color")).toBe("var(--muted)");
    expect(decl(".ov-progress-count", "font-size")).toBe("12px");
    expect(decl(".ov-progress-count", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ov-progress-cards", "display")).toBe("flex");
    expect(decl(".ov-progress-cards", "flex-direction")).toBe("column");
    expect(decl(".ov-progress-column", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-column", "padding")).toBe("0 5px");
    expect(decl(".ov-progress-column", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress-column", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".ov-progress-column", "background")).toBe("var(--canvas)");
    expect(decl(".ov-progress-column", "color")).toBe("var(--muted)");
    expect(decl(".ov-progress-column", "font-size")).toBe("11px");
    expect(decl(".ov-progress-column", "font-weight")).toBe("500");
    expect(decl(".ov-progress-title", "flex")).toBe("1 1 0");
    expect(decl(".ov-progress-title", "min-width")).toBe("0");
    expect(decl(".ov-progress-tail", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-tail", "display")).toBe("inline-flex");
    expect(decl(".ov-progress-tail", "align-items")).toBe("center");
    expect(decl(".ov-progress-tail", "gap")).toBe("var(--space-2)");
    expect(decl(".ov-progress-tail", "margin-left")).toBe("auto");
    expect(decl(".ov-progress-tail", "min-width")).toBe("0");
    expect(decl(".ov-progress-tail", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress-detail", "flex")).toBe("0 1 auto");
    expect(decl(".ov-progress-detail", "min-width")).toBe("0");
    expect(decl(".ov-progress-detail", "overflow")).toBe("hidden");
    expect(decl(".ov-progress-detail", "text-overflow")).toBe("ellipsis");
    expect(decl(".ov-progress-detail", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress-age", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-age", "margin-left")).toBe("0");
    expect(decl(".ov-progress-age", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress .ov-progress-card", "min-height")).toBe("32px");
    expect(decl(".ov-progress .ov-progress-card", "padding")).toBe("var(--space-2) var(--space-3)");
    expect(decl(".ov-progress .ov-progress-card", "border-top")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-progress .ov-progress-card", "border-radius")).toBe("0");
    expect(decl(".ov-progress .ov-progress-card", "background")).toBe("var(--card)");
    expect(decl(".ov-progress-cards .ov-progress-card:first-child", "border-top")).toBe("0");
    expect(decl(".ov-progress .ov-progress-card:hover", "background")).toBe("var(--well)");
    expect(decl(".ov-progress .ov-progress-card:focus-visible", "background")).toBe("var(--well)");
    expect(specificity(".ov-progress .ov-progress-card:hover")).toBeGreaterThan(specificity(".ov-progress-card:hover"));
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
    expect(withoutRoot(raw).match(/\bhsla?\(/g)).toBeNull();
  });

  test("compact card rows remain for the column popover with tide awaiting-human chips", () => {
    expect(decl(".ov-progress-card", "display")).toBe("flex");
    expect(decl(".ov-progress-card", "align-items")).toBe("center");
    expect(decl(".ov-progress-card", "min-height")).toBe("22px");
    expect(decl(".ov-progress-card", "padding")).toBe("var(--space-1) var(--space-2)");
    expect(decl(".ov-progress-card", "border")).toBe("none");
    expect(decl(".ov-progress-card", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".ov-progress-card", "background")).toBe("var(--well)");
    expect(decl(".ov-progress-card", "color")).toBe("var(--ink)");
    expect(decl(".ov-progress-card", "font-size")).toBe("12px");
    expect(decl(".ov-progress-card:hover", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-progress-card:focus-visible", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-progress-verb", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-verb", "padding")).toBe("1px 5px");
    expect(decl(".ov-progress-verb", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".ov-progress-verb", "background")).toBe("var(--well)");
    expect(decl(".ov-progress-verb", "color")).toBe("var(--muted)");
    expect(decl(".ov-progress-verb", "font-weight")).toBe("600");
    for (const selector of [".ov-progress-verb-running", ".ov-progress-verb-delivering"]) {
      expect(decl(selector, "background")).toBe("var(--pine-soft)");
      expect(decl(selector, "color")).toBe("var(--pine)");
    }
    expect(decl(".ov-progress-verb-failed", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-progress-verb-failed", "color")).toBe("var(--rust)");
    expect(decl(".ov-progress-verb-awaiting_human", "background")).toBe("var(--tide-soft)");
    expect(decl(".ov-progress-verb-awaiting_human", "color")).toBe("var(--tide)");
    for (const selector of [".ov-progress-verb-waiting_on_dependency", ".ov-progress-verb-waiting_for_seat"]) {
      expect(decl(selector, "background")).toBe("var(--well)");
      expect(decl(selector, "color")).toBe("var(--muted)");
    }
    expect(decl(".ov-progress-title", "color")).toBe("var(--ink)");
    expect(decl(".ov-progress-title", "font-weight")).toBe("600");
    expect(decl(".ov-progress-title", "flex")).toBe("1 1 0");
    expect(decl(".ov-progress-title", "min-width")).toBe("0");
    expect(decl(".ov-progress-title", "overflow")).toBe("hidden");
    expect(decl(".ov-progress-title", "text-overflow")).toBe("ellipsis");
    expect(decl(".ov-progress-title", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress-tail", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-tail", "display")).toBe("inline-flex");
    expect(decl(".ov-progress-tail", "align-items")).toBe("center");
    expect(decl(".ov-progress-tail", "gap")).toBe("var(--space-2)");
    expect(decl(".ov-progress-tail", "margin-left")).toBe("auto");
    expect(decl(".ov-progress-tail", "min-width")).toBe("0");
    expect(decl(".ov-progress-tail", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress-detail", "color")).toBe("var(--muted)");
    expect(decl(".ov-progress-detail", "flex")).toBe("0 1 auto");
    expect(decl(".ov-progress-detail", "min-width")).toBe("0");
    expect(decl(".ov-progress-detail", "overflow")).toBe("hidden");
    expect(decl(".ov-progress-detail", "text-overflow")).toBe("ellipsis");
    expect(decl(".ov-progress-detail", "white-space")).toBe("nowrap");
    expect(decl(".ov-progress-age", "margin-left")).toBe("0");
    expect(decl(".ov-progress-age", "flex")).toBe("0 0 auto");
    expect(decl(".ov-progress-age", "color")).toBe("var(--muted)");
    expect(decl(".ov-progress-age", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ov-progress-age", "white-space")).toBe("nowrap");
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
    expect(withoutRoot(raw).match(/\bhsla?\(/g)).toBeNull();
    expect(rules.has(".ov-progress-verb-running")).toBe(true);
    expect(rules.has(".ov-verb")).toBe(false);
    expect(rules.has(".ov-verb-running")).toBe(false);
  });
});

describe("overview attention rail", () => {
  test("attention rail uses tokens without literal colours", () => {
    expect(decl(".ov-attention-rail", "background")).toBe("var(--card)");
    expect(decl(".ov-attention-rail", "border-left")).toBe("3px solid var(--ochre)");
    expect(decl(".ov-attention-link", "background")).toBe("var(--well)");
    expect(decl(".ov-attention-link", "color")).toBe("var(--ink)");
    expect(decl(".ov-attention-verb", "background")).toBe("var(--well)");
    expect(decl(".ov-attention-verb", "color")).toBe("var(--muted)");
    expect(decl(".ov-attention-verb-failed", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-attention-verb-failed", "color")).toBe("var(--rust)");
    expect(decl(".ov-attention-verb-awaiting_human", "background")).toBe("var(--tide-soft)");
    expect(decl(".ov-attention-verb-awaiting_human", "color")).toBe("var(--tide)");
    expect(decl(".ov-attention-age", "color")).toBe("var(--muted)");
    expect(decl(".ov-attention-step", "color")).toBe("var(--muted)");
    expect(rules.has(".ov-attention-attempts")).toBe(false);
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
  });
});

describe("overview shell", () => {
  test("overview view occupies the work area on canvas with token surfaces", () => {
    expect(decl(".overview-view", "background")).toBe("var(--canvas)");
    expect(decl(".overview-view", "overflow")).toBe("auto");
    expect(decl(".overview-view", "flex")).toBe("1");
    expect(decl(".overview-page", "margin-inline")).toBe("auto");
    expect(decl(".overview-page", "padding")).toBe("var(--space-4)");
    expect(decl(".ov-state", "background")).toBe("var(--card)");
    expect(decl(".ov-state", "border")).toBe("1px solid var(--hairline)");
    const shell = indexHTML.slice(indexHTML.indexOf('<div id="board-shell">'), indexHTML.indexOf('<aside id="panel"'));
    expect(shell).toContain('id="overview-view"');
    expect(shell).toContain('id="overview-content"');
    expect(indexHTML).toContain('id="overview-peek"');
    expect(indexHTML).toContain('<div id="overview-col-pop" class="ov-col-pop" role="dialog" hidden></div>');
  });
});

describe("overview hover peek", () => {
  test("the hover peek layers above the overview on card tokens", () => {
    expect(decl(".overview-peek", "position")).toBe("fixed");
    expect(Number(decl(".overview-peek", "z-index"))).toBeGreaterThan(1);
    expect(decl(".overview-peek", "background")).toBe("var(--card)");
    expect(decl(".overview-peek", "color")).toBe("var(--ink)");
    expect(decl(".overview-peek", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".overview-peek", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl(".overview-peek", "pointer-events")).toBe("none");
    expect(decl(".ov-peek-step", "color")).toBe("var(--ink)");
    expect(decl(".ov-peek-status", "background")).toBe("var(--well)");
    expect(decl(".ov-peek-status", "color")).toBe("var(--muted)");
    expect(decl(".ov-peek-tail", "color")).toBe("var(--muted)");
    expect(decl(".ov-peek-tail", "white-space")).toBe("nowrap");
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
  });
});

describe("overview column popover", () => {
  test("the column card popover sits on the overlay plane above strips and below the hover peek", () => {
    expect(decl(".ov-col-pop", "position")).toBe("fixed");
    expect(Number(decl(".ov-col-pop", "z-index"))).toBe(20);
    expect(Number(decl(".ov-col-pop", "z-index"))).toBeLessThan(Number(decl(".overview-peek", "z-index")));
    expect(Number(decl(".ov-col-pop", "z-index"))).toBeLessThan(60);
    expect(decl(".ov-col-pop", "display")).toBe("flex");
    expect(decl(".ov-col-pop", "flex-direction")).toBe("column");
    expect(decl(".ov-col-pop", "gap")).toBe("var(--space-1)");
    expect(decl(".ov-col-pop", "overflow-y")).toBe("auto");
    expect(decl(".ov-col-pop", "background")).toBe("var(--card)");
    expect(decl(".ov-col-pop", "color")).toBe("var(--ink)");
    expect(decl(".ov-col-pop", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".ov-col-pop", "border-radius")).toBe("var(--r-card)");
    expect(decl(".ov-col-pop", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl(".ov-col-pop-head", "display")).toBe("flex");
    expect(decl(".ov-col-pop-head", "align-items")).toBe("baseline");
    expect(decl(".ov-col-pop-name", "color")).toBe("var(--ink)");
    expect(decl(".ov-col-pop-name", "font-weight")).toBe("600");
    expect(decl(".ov-col-pop-count", "color")).toBe("var(--muted)");
    expect(decl(".ov-col-pop-count", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ov-col-pop-list", "display")).toBe("flex");
    expect(decl(".ov-col-pop-list", "flex-direction")).toBe("column");
    expect(decl(".ov-col-pop-list", "gap")).toBe("var(--space-1)");
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
  });
});

describe("tokens", () => {
  test("the linen-and-pine palette is declared once on :root", () => {
    const root = rules.get(":root")!;
    for (const [name, hex] of Object.entries(PALETTE)) {
      expect(root.get(name)).toBe(hex);
    }
    // each palette token appears exactly once in the sheet
    for (const name of Object.keys(PALETTE)) {
      expect(css.match(new RegExp(`\\${name}\\s*:`, "g"))?.length).toBe(1);
    }
  });

  test("structure tokens name the radii, spacing and elevation", () => {
    const root = rules.get(":root")!;
    expect(root.get("--space-1")).toBe("4px");
    expect(root.get("--space-2")).toBe("6px");
    expect(root.get("--space-3")).toBe("10px");
    expect(root.get("--space-4")).toBe("16px");
    expect(root.get("--r-col")).toBe("12px");
    expect(root.get("--r-card")).toBe("8px");
    expect(root.get("--r-ctl")).toBe("8px");
    expect(root.get("--shadow-raised")).toBe("0 1px 2px rgba(31,28,24,.06)");
    expect(root.get("--shadow-overlay")).toBe("0 8px 24px rgba(31,28,24,.12)");
    expect(root.get("--header-h")).toBe("44px");
  });

  test("withoutRoot strips the token block before scanning chrome", () => {
    expect(withoutRoot(":root { --a: #fff; } body { color: #000; }")).toBe(" body { color: #000; }");
  });

  test("no colour literal survives outside :root", () => {
    const chrome = withoutRoot(raw);
    expect(chrome.match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
    expect(chrome.match(/\brgba?\(/g)).toBeNull();
    expect(chrome.match(/\bhsla?\(/g)).toBeNull();
  });

  test("chrome uses the tokens instead of Primer values", () => {
    expect(decl("body", "background")).toBe("var(--canvas)");
    expect(decl("body", "color")).toBe("var(--ink)");
    expect(decl(".column", "background")).toBe("var(--well)");
    expect(decl(".card", "background")).toBe("var(--card)");
    expect(decl("aside#panel", "background")).toBe("var(--card)");
    expect(rules.get(":root")!.get("--scrim")).toBe("rgba(31,28,24,.42)");
    expect(decl(".column", "border-radius")).toBe("var(--r-col)");
    expect(decl(".card", "border-radius")).toBe("var(--r-card)");
    expect(decl("button", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".card:hover", "box-shadow")).toBe("var(--shadow-raised)");
    expect(decl("aside#panel", "box-shadow")).toBeUndefined();
    expect(decl("aside#panel", "border-left")).toBe("1px solid var(--hairline)");
    expect(decl("#card-tab", "display")).toBe("flex");
    expect(decl("#card-tab", "flex-direction")).toBe("column");
    expect(decl("button.primary", "background")).toBe("var(--moss)");
    expect(decl("button.danger", "background")).toBe("var(--rust)");
    for (const primer of ["#24292f", "#0969da", "#1f883d", "#cf222e", "#8250df", "#fd8c73"]) {
      expect(css.toLowerCase()).not.toContain(primer);
    }
  });
});

describe("state colour", () => {
  test("running, awaiting, failed, done and mechanical resolve to their tokens", () => {
    expect(decl(".card.running", "border-left")).toBe("4px solid var(--pine)");
    expect(decl(".seat.held", "background")).toBe("var(--pine)");
    expect(decl(".card.awaiting", "border-left")).toBe("4px solid var(--tide)");
    expect(decl(".state.awaiting", "color")).toBe("var(--tide)");
    expect(decl(".state.unavailable", "color")).toBe("var(--ochre)");
    expect(decl(".card.failed", "border-left")).toBe("4px solid var(--rust)");
    expect(decl(".state.failed", "color")).toBe("var(--rust)");
    expect(decl(".state.done", "color")).toBe("var(--moss)");
    expect(decl(".state.published", "color")).toBe("var(--fjord)");
    expect(decl(".pill.bad", "background")).toBe("var(--rust)");
    expect(decl(".pill.ok", "background")).toBe("var(--moss)");
    expect(decl(".dep.ok", "color")).toBe("var(--moss)");
    expect(decl(".sub-done", "border-left-color")).toBe("var(--moss)");
    expect(decl(".sub-published", "border-left-color")).toBe("var(--fjord)");
  });

  test("awaiting human uses tide while waiting, warning and priority cues stay ochre", () => {
    expect(decl(".card.awaiting", "border-left")).toBe("4px solid var(--tide)");
    expect(decl(".state.awaiting", "color")).toBe("var(--tide)");
    expect(decl(".nav-card.awaiting", "fill")).toBe("var(--tide)");
    expect(decl(".now-strip.awaiting", "border-left-color")).toBe("var(--tide)");
    expect(decl(".ci-ic-human", "color")).toBe("var(--tide)");
    expect(decl(".ci-gate-human", "border-left-color")).toBe("var(--tide)");
    expect(decl(".prio", "background")).toBe("var(--ochre)");
    expect(decl(".wm-needs", "background")).toBe("var(--ochre-soft)");
    expect(decl(".wm-needs", "color")).toBe("var(--ochre)");
    expect(decl(".wm-warning", "background")).toBe("var(--ochre-soft)");
    expect(decl(".wm-warning", "color")).toBe("var(--rust)");
    expect(decl(".dep.wait", "background")).toBe("var(--ochre-soft)");
    expect(decl(".dep.wait", "border-color")).toBe("var(--ochre)");
    expect(decl(".dep.wait", "color")).toBe("var(--ochre)");
    expect(decl(".thread.ochre", "stroke")).toBe("var(--ochre)");
    expect(decl(".endcap.ochre", "stroke")).toBe("var(--ochre)");
    expect(decl(".endcap.ochre", "fill")).toBe("var(--ochre)");
    expect(decl(".tool-state.exit", "background")).toBe("var(--ochre-soft)");
    expect(decl(".tool-state.exit", "color")).toBe("var(--ochre)");
    expect(decl(".ansi-fg-yellow", "color")).toBe("var(--ochre)");
    expect(decl(".ansi-bg-bright-yellow", "background")).toBe("var(--ochre-soft)");
    expect(decl(".filetab-conflict-banner", "background")).toBe("var(--ochre-soft)");
    expect(decl(".filetab-conflict-banner", "color")).toBe("var(--ochre)");
    expect(decl(".filetab-conflict-banner", "border-bottom")).toBe("1px solid var(--ochre)");
    expect(decl(".seat-detail-rework", "background")).toBe("var(--ochre-soft)");
    expect(decl(".seat-detail-rework", "color")).toBe("var(--ochre)");
    expect(decl(".ov-health-item", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ov-health-item", "color")).toBe("var(--rust)");
    expect(decl('.ov-strip-col[data-full="true"]', "background")).toBe("var(--ochre-soft)");
    expect(decl('.ov-strip-col[data-full="true"]', "color")).toBe("var(--rust)");
    expect(decl(".ov-activity-needs_you", "color")).toBe("var(--ochre)");
    expect(decl(".ov-activity-stalled", "color")).toBe("var(--ochre)");
    expect(decl(".ov-attention-rail", "border-left")).toBe("3px solid var(--ochre)");
    expect(decl(".ov-progress-card:hover", "background")).toBe("var(--ochre-soft)");
    for (const [selector, background, color] of [
      [".ov-attention-verb-failed", "var(--ochre-soft)", "var(--rust)"],
      [".ov-attention-verb-awaiting_human", "var(--tide-soft)", "var(--tide)"],
      [".ov-progress-verb-failed", "var(--ochre-soft)", "var(--rust)"],
      [".ov-progress-verb-awaiting_human", "var(--tide-soft)", "var(--tide)"],
    ]) {
      expect(decl(selector, "background")).toBe(background);
      expect(decl(selector, "color")).toBe(color);
    }
    const root = rules.get(":root")!;
    expect(root.get("--chart-tide-1")).toBe("var(--tide)");
    expect(root.get("--chart-tide-2")).toBe("color-mix(in oklch, var(--tide) 78%, var(--card))");
    expect(root.get("--chart-tide-3")).toBe("color-mix(in oklch, var(--tide) 58%, var(--card))");
    expect(root.get("--chart-tide-4")).toBe("color-mix(in oklch, var(--tide) 42%, var(--card))");
    expect(contrast(PALETTE["--tide"], PALETTE["--card"])).toBeGreaterThanOrEqual(4.5);
    expect(contrast(PALETTE["--tide"], PALETTE["--tide-soft"])).toBeGreaterThanOrEqual(4.5);
  });

  test("selection and the active tab use pine, not coral or blue", () => {
    expect(decl(".card.sel", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".tabs button.active", "border-bottom-color")).toBe("var(--pine)");
  });

  test("the old tag family is gone", () => {
    expect(css).not.toContain(".tag");
  });
});

describe("card faces", () => {
  test("priority, dependency count and fact gems paint from tokens", () => {
    expect(decl(".prio", "background")).toBe("var(--ochre)");
    expect(decl(".prio", "display")).toBe("inline-block");
    expect(decl(".dep-count", "color")).toBe("var(--muted)");
    expect(decl(".dep-count", "display")).toBe("inline-flex");
    expect(decl(".fact", "display")).toBe("inline-flex");
    expect(decl(".fact.branch", "color")).toBe("var(--ink)");
    expect(decl(".fact.sha", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".fact.url", "color")).toBe("var(--muted)");
    expect(decl(".fact.url a", "color")).toBe("inherit");
    expect(decl(".fact.kv", "color")).toBe("var(--muted)");
  });

  test("the hero meta line styles each part and keeps elapsed tabular", () => {
    expect(decl(".card .m .sep", "color")).toBe("var(--faint)");
    expect(decl(".card .m .model", "color")).toBe("var(--muted)");
    expect(decl(".card .m .step", "color")).toBe("var(--muted)");
    expect(decl(".card .m .outcome", "color")).toBe("var(--muted)");
    expect(decl(".card .m .elapsed", "color")).toBe("var(--ink)");
    expect(decl(".card .m .elapsed", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".card .m .attempt", "color")).toBe("var(--rust)");
    expect(decl(".card .m .attempt", "font-variant-numeric")).toBe("tabular-nums");
  });
});

describe("family chips", () => {
  test("family chips use existing tokens and wrap inside faces and the Family block", () => {
    expect(decl(".family", "display")).toBe("flex");
    expect(decl(".family", "flex-wrap")).toBe("wrap");
    expect(decl(".family", "gap")).toBe("var(--space-1)");
    expect(decl(".family:empty", "display")).toBe("none");
    expect(decl(".family-chip", "display")).toBe("inline-flex");
    expect(decl(".family-chip", "max-width")).toBe("100%");
    expect(decl(".family-chip", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".family-chip", "background")).toBe("var(--well)");
    expect(decl(".family-chip", "color")).toBe("var(--ink)");
    expect(decl(".family-chip", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".family-chip:hover", "border-color")).toBe("var(--pine)");
    expect(decl(".family-chip:hover", "color")).toBe("var(--pine)");
    expect(decl(".family-title", "text-overflow")).toBe("ellipsis");
    expect(decl(".family-chip small", "color")).toBe("var(--muted)");
    expect(decl(".family-block", "display")).toBe("flex");
    expect(decl(".family-row", "display")).toBe("flex");
    expect(decl(".family-role", "color")).toBe("var(--muted)");
    expect(decl(".family-list", "display")).toBe("flex");
    expect(decl(".family-list", "flex-wrap")).toBe("wrap");
    expect(decl(".d-family", "font-size")).toBe("12px");
    expect(decl(".d-family:empty", "display")).toBe("none");
  });
});

describe("covers and ribbons", () => {
  test("an empty cover collapses and a painted cover stays inside the card", () => {
    expect(decl(".cover", "display")).toBe("flex");
    expect(decl(".cover:empty", "display")).toBe("none");
    expect(decl(".cover pre.mermaid", "max-width")).toBe("100%");
    expect(decl(".cover pre.mermaid", "max-height")).toBe("120px");
    expect(decl(".cover svg", "max-width")).toBe("100%");
    expect(decl(".cover svg", "max-height")).toBe("120px");
  });

  test("progress is tabular and the ribbon is muted mono on one line", () => {
    expect(decl(".cover-progress", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ribbon", "font-family")).toContain("ui-monospace");
    expect(decl(".ribbon", "color")).toBe("var(--muted)");
    expect(decl(".ribbon", "white-space")).toBe("nowrap");
    expect(decl(".ribbon", "overflow")).toBe("hidden");
    expect(decl(".ribbon", "text-overflow")).toBe("ellipsis");
  });

  test("reduced motion keeps the ribbon static", () => {
    const reduced = parseCSS(atRule(raw, "@media (prefers-reduced-motion: reduce)"));
    expect(reduced.get(".ribbon")?.get("animation")).toBe("none");
  });
});


describe("run picker and timed header", () => {
  test("empty picker and header collapse like the cover shell", () => {
    expect(decl(".run-picker", "display")).toBe("flex");
    expect(decl(".run-picker:empty", "display")).toBe("none");
    expect(decl(".run-head:empty", "display")).toBe("none");
  });

  test("run marks use pine, moss and rust, and the active row sits on pine-soft", () => {
    expect(decl(".run-state.live", "color")).toBe("var(--pine)");
    expect(decl(".run-state.ok", "color")).toBe("var(--moss)");
    expect(decl(".run-state.bad", "color")).toBe("var(--rust)");
    expect(decl(".run-state.unavailable", "color")).toBe("var(--ochre)");
    expect(decl(".run.active", "background")).toBe("var(--pine-soft)");
    expect(decl(".run-head .elapsed", "font-variant-numeric")).toBe("tabular-nums");
  });
});

describe("run timeline and terminal", () => {
  test("transcript rows, gutters and system notes paint from tokens", () => {
    expect(decl(".log-controls", "display")).toBe("flex");
    expect(decl(".log-filter", "display")).toBe("inline-flex");
    expect(decl(".log-filter input", "accent-color")).toBe("var(--pine)");
    expect(decl(".log-view", "display")).toBe("inline-flex");
    expect(decl(".log-view[hidden]", "display")).toBe("none");
    expect(decl(".log-view-btn", "background")).toBe("transparent");
    expect(decl(".log-view-btn", "color")).toBe("var(--muted)");
    expect(decl(".log-view-btn + .log-view-btn", "border-left")).toBe("1px solid var(--hairline)");
    expect(decl(".log-view-btn:hover", "color")).toBe("var(--ink)");
    expect(decl(".log-view-btn.active", "background")).toBe("var(--pine-soft)");
    expect(decl(".log-view-btn.active", "color")).toBe("var(--pine)");
    expect(decl(".log-body.transcript", "display")).toBe("flex");
    expect(decl(".log-body.transcript", "flex-direction")).toBe("column");
    expect(decl(".entry", "display")).toBe("flex");
    expect(decl(".gutter", "color")).toBe("var(--faint)");
    expect(decl(".gutter", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".entry.text .entry-main", "color")).toBe("var(--ink)");
    expect(decl(".entry.thinking .thought", "background")).toBe("var(--well)");
    expect(decl(".entry.thinking .thought", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".thought-body.prose", "color")).toBe("var(--ink)");
    expect(decl(".thought-body.clamped", "-webkit-line-clamp")).toBe("3");
    expect(decl(".thought-body.clamped", "overflow")).toBe("hidden");
    expect(decl(".thought .prose code", "background")).toBe("var(--card)");
    expect(decl(".thought-toggle", "color")).toBe("var(--muted)");
    expect(decl(".tool-copy", "color")).toBe("var(--muted)");
    expect(decl(".entry.tool.failed .tool-row", "color")).toBe("var(--rust)");
    expect(decl(".tool-state.ok", "color")).toBe("var(--moss)");
    expect(decl(".tool-state.bad", "color")).toBe("var(--rust)");
    expect(decl(".tool-state.exit", "color")).toBe("var(--ochre)");
    expect(decl(".tool-state.exit", "background")).toBe("var(--ochre-soft)");
    expect(decl(".spinner", "border-top-color")).toBe("var(--pine)");
    expect(decl(".entry.system", "color")).toBe("var(--muted)");
    expect(decl(".entry.system.error", "color")).toBe("var(--rust)");
    expect(decl(".entry.system.stderr", "color")).toBe("var(--rust)");
    expect(decl(".run-head .exit.ok", "color")).toBe("var(--moss)");
    expect(decl(".run-head .exit.bad", "color")).toBe("var(--rust)");
  });

  test("only the log body scrolls; the top bar, run switch and results never trap the wheel", () => {
    expect(decl("#tab-log", "display")).toBe("flex");
    expect(decl("#tab-log", "overflow")).toBe("hidden");
    expect(decl(".tab", "min-height")).toBe("0");
    expect(decl(".log-top", "flex-shrink")).toBe("0");
    expect(decl(".log-body", "flex")).toBe("1");
    expect(decl(".log-body", "overflow")).toBe("auto");
    expect(decl(".log-body", "overscroll-behavior")).toBe("contain");
    expect(decl(".tool-output", "max-height")).toBeUndefined();
    expect(decl(".tool-output", "overflow")).toBeUndefined();
    expect(decl(".run-switch[open] > .run-picker", "position")).toBe("absolute");
    expect(decl(".run-switch[open] > .run-picker", "overflow")).toBe("auto");
    expect(decl("#log-follow[hidden]", "display")).toBe("none");
    expect(decl(".log-filter[hidden]", "display")).toBe("none");
  });

  test("tool rows and thinking stay on one line until expanded", () => {
    expect(decl(".tool-row", "white-space")).toBe("nowrap");
    expect(decl(".tool-row", "flex-wrap")).toBeUndefined();
    expect(decl(".tool-arg", "flex")).toBe("1");
    expect(decl(".tool-arg", "text-overflow")).toBe("ellipsis");
    expect(decl("summary.tool-row", "cursor")).toBe("pointer");
    expect(decl("summary.tool-row:hover", "background")).toBe("var(--well)");
    expect(rules.has(".thinking-details")).toBe(false);
    expect(rules.has(".thinking-full")).toBe(false);
  });

  test("terminal output and ANSI classes map to tokens, never literals", () => {
    expect(decl(".log-body.terminal", "background")).toBe("var(--well)");
    expect(decl(".log-body.terminal", "font")).toContain("ui-monospace");
    expect(decl(".log-body.terminal", "white-space")).toBe("pre-wrap");
    expect(decl(".terminal-note", "color")).toBe("var(--muted)");
    expect(decl(".ansi-fg-red", "color")).toBe("var(--rust)");
    expect(decl(".ansi-fg-green", "color")).toBe("var(--moss)");
    expect(decl(".ansi-fg-blue", "color")).toBe("var(--fjord)");
    expect(decl(".ansi-bg-yellow", "background")).toBe("var(--ochre)");
    expect(decl(".ansi-bg-bright-yellow", "background")).toBe("var(--ochre-soft)");
    expect(decl(".ansi-bold", "font-weight")).toBe("600");
    expect(decl(".ansi-italic", "font-style")).toBe("italic");
    expect(decl(".ansi-underline", "text-decoration")).toBe("underline");
    for (const [selector, decls] of rules) {
      if (!/^\.ansi-(fg|bg)-/.test(selector)) continue;
      for (const value of decls.values()) expect(value).toMatch(/^var\(--[a-z-]+\)$/);
    }
  });

  test("reduced motion keeps the spinner static", () => {
    const reduced = parseCSS(atRule(raw, "@media (prefers-reduced-motion: reduce)"));
    expect(reduced.get(".spinner")?.get("animation")).toBe("none");
  });
});

describe("dependency threads", () => {
  test("the overlay covers the board without intercepting clicks", () => {
    expect(decl("main", "position")).toBe("relative");
    expect(decl("#threads", "position")).toBe("absolute");
    expect(decl("#threads", "top")).toBe("0");
    expect(decl("#threads", "left")).toBe("0");
    expect(decl("#threads", "width")).toBe("100%");
    expect(decl("#threads", "height")).toBe("100%");
    expect(decl("#threads", "pointer-events")).toBe("none");
    expect(decl("#threads", "z-index")).toBe("1");
    expect(decl("#threads", "overflow")).toBe("hidden");
  });

  test("threads and end-caps paint satisfied pine and waiting ochre from tokens", () => {
    expect(decl(".thread", "fill")).toBe("none");
    expect(decl(".thread", "stroke-width")).toBe("1");
    expect(decl(".thread.pine", "stroke")).toBe("var(--pine)");
    expect(decl(".thread.ochre", "stroke")).toBe("var(--ochre)");
    expect(decl(".endcap.pine", "stroke")).toBe("var(--pine)");
    expect(decl(".endcap.pine", "fill")).toBe("var(--pine)");
    expect(decl(".endcap.ochre", "stroke")).toBe("var(--ochre)");
    expect(decl(".endcap.ochre", "fill")).toBe("var(--ochre)");
    expect(decl(".endcap path", "fill")).toBe("none");
  });

  test("the old purple dependency highlight rule is gone", () => {
    expect(css).not.toContain(".card.dep-of");
    expect(css).not.toContain(".card.blocks");
  });
});

describe("column header", () => {
  test("the column header paints occupancy and marks the limit", () => {
    expect(decl(".chead", "background-image")).toBe(
      "linear-gradient(to right, var(--pine-soft) 0 var(--fill), transparent var(--fill))",
    );
    expect(decl(".cwip.limit", "color")).toBe("var(--rust)");
    expect(decl(".column.at-limit", "background")).toBe("var(--hairline)");
  });

  test("the gate popover is hidden until hover or focus", () => {
    expect(decl(".cpop", "display")).toBe("none");
    expect(decl(".chead:hover .cpop", "display")).toBe("block");
    expect(decl(".chead:focus-within .cpop", "display")).toBe("block");
  });
});

describe("centring", () => {
  test("pills, slot chips and deps sit on their line's centre", () => {
    for (const selector of [".pill", ".seat", ".dep"]) {
      expect(decl(selector, "display")).toBe("inline-flex");
      expect(decl(selector, "align-items")).toBe("center");
      expect(decl(selector, "line-height")).toBe("18px");
    }
  });
});

describe("type", () => {
  test("the UI self-hosts one grotesk and never links a font CDN", () => {
    expect(decl("@font-face", "font-family")).toBe('"Schibsted Grotesk"');
    expect(decl("@font-face", "src")).toBe('url(/font.woff2) format("woff2")');
    expect(decl("@font-face", "font-weight")).toBe("400 700");
    expect(decl("@font-face", "font-display")).toBe("swap");
    expect(decl("body", "font")).toMatch(/^14px\/1\.4 "Schibsted Grotesk",/);
    expect(css).not.toContain("fonts.google");
    expect(css).not.toContain("gstatic");
    expect(indexHTML).not.toContain("fonts.google");
    expect(indexHTML).not.toContain("gstatic");
    expect(indexHTML).not.toMatch(/<link[^>]*href="(https?:)?\/\//);
  });

  test("counts, elapsed and ids use tabular figures", () => {
    expect(decl(".cwip", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".cstep", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".seats-count", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".elapsed", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".card .m", "font-variant-numeric")).toBe("tabular-nums");
  });
});

describe("header", () => {
  test("the header stays on one line and the sheet is gone", () => {
    expect(decl(":root", "--header-h")).toBe("44px");
    expect(decl("header", "height")).toBe("var(--header-h)");
    expect(decl("header", "flex-wrap")).toBe("nowrap");
    expect(decl("header .wordmark", "flex-shrink")).toBe("0");
    expect(rules.has("header select")).toBe(false);
    expect(decl(".board-picker", "flex")).toBe("0 0 auto");
    expect(decl(".agents", "flex-wrap")).toBe("nowrap");
    expect(css).not.toContain("aside#drawer");
    expect(css).not.toContain("#scrim");
    expect(css).not.toContain("sheet-in");
    expect(decl(":root", "--header-h")).toBe("44px");
    expect(decl("header", "height")).toBe("var(--header-h)");
  });

  test("the board selector measures its full label without shrinking the one-line header", () => {
    expect(decl(".board-select-measure", "position")).toBe("absolute");
    expect(decl(".board-select-measure", "visibility")).toBe("hidden");
    expect(decl(".board-select-measure", "pointer-events")).toBe("none");
    expect(decl(".board-select-measure", "white-space")).toBe("pre");
    expect(decl(".board-picker", "position")).toBe("relative");
    expect(decl("header .board-trigger", "padding")).toBe("4px 6px");
    expect(decl("header .board-trigger", "flex")).toBe("0 0 auto");
    expect(decl("header .board-trigger", "max-width")).toBe("none");
    expect(decl("header .board-trigger", "white-space")).toBe("nowrap");
    expect(decl(".chat-meta-select", "max-width")).toBe("120px");
  });

  test("the header sits on the canvas", () => {
    expect(decl("header", "background")).toBe("var(--canvas)");
    expect(decl("header", "color")).toBe("var(--ink)");
    expect(decl("header", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(css.toLowerCase()).not.toContain("#24292f");
  });
});

describe("board picker, freeze controls and banner", () => {
  test("the picker popover layers above the board with token surfaces and status cues", () => {
    expect(decl("header", "overflow")).toBe("visible");
    expect(decl(".board-popover", "position")).toBe("absolute");
    expect(decl(".board-popover", "background")).toBe("var(--card)");
    expect(decl(".board-popover", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".board-popover", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl(".board-group-head", "color")).toBe("var(--muted)");
    expect(decl(".board-row-select.current", "background")).toBe("var(--pine-soft)");
    expect(decl(".board-row-select.current", "color")).toBe("var(--pine)");
    expect(decl(".board-row-select .board-status", "color")).toBe("var(--muted)");
    expect(decl(`.board-row-toggle[data-action="resume"]`, "color")).toBe("var(--ochre)");
    expect(decl(".board-popover-footer", "border-top")).toBe("1px solid var(--hairline)");
    expect(decl(".board-bulk", "flex")).toBe("1");
  });

  test("frozen banner sits in the canvas flow and waiting cue is quiet", () => {
    expect(decl(".board-banner", "position")).toBeUndefined();
    expect(decl(".board-banner", "padding")).toBe("var(--space-2) var(--space-4)");
    expect(decl(".board-banner", "background")).toBe("var(--ochre-soft)");
    expect(decl(".board-banner", "color")).toBe("var(--ink)");
    expect(decl(".board-banner", "border-bottom")).toBe("1px solid var(--ochre)");
    expect(decl(".board-banner", "font-size")).toBe("12px");
    expect(decl(".waiting-frozen", "color")).toBe("var(--muted)");
    expect(decl(".waiting-frozen", "font-size")).toBe("11px");
  });

  test("dependency wait cue matches the quiet waiting cue", () => {
    expect(decl(".waiting-deps", "color")).toBe(decl(".waiting-frozen", "color"));
    expect(decl(".waiting-deps", "color")).toBe("var(--muted)");
    expect(decl(".waiting-deps", "font-size")).toBe(decl(".waiting-frozen", "font-size"));
    expect(decl(".waiting-deps", "font-size")).toBe("11px");
  });
});

describe("project panel shell", () => {
  test("the panel is a flex sibling of the board inside #app, never an overlay", () => {
    expect(indexHTML).toContain(`<div id="app">`);
    expect(indexHTML).toContain(`<div id="board-shell">`);
    expect(indexHTML).toContain(`<main id="board"><div id="board-sizer"><div id="board-canvas"></div></div></main>`);
    expect(indexHTML).toContain(`<div id="zoom" class="zoom-ctl" role="group" aria-label="Board zoom"></div>`);
    expect(indexHTML).toContain(`<aside id="panel" hidden aria-label="Panel">`);
    expect(indexHTML).toContain(`id="panel-resize"`);
    expect(indexHTML).toContain(`id="tabstrip"`);
    expect(indexHTML).toContain(`id="panel-body"`);
    expect(indexHTML).toContain(`id="panel-toggle"`);
    expect(indexHTML.indexOf(`id="app"`)).toBeLessThan(indexHTML.indexOf(`id="board"`));
    expect(indexHTML.indexOf(`id="board"`)).toBeLessThan(indexHTML.indexOf(`id="panel"`));
  });

  test("the panel sits beside the board with a hairline edge and no fixed overlay", () => {
    expect(decl("#app", "display")).toBe("flex");
    expect(decl("#app", "flex")).toBe("1");
    expect(decl("#app", "min-height")).toBe("0");
    expect(decl("main", "min-width")).toBe("0");
    expect(decl("aside#panel", "flex")).toBe("0 0 auto");
    expect(decl("aside#panel", "display")).toBe("flex");
    expect(decl("aside#panel", "flex-direction")).toBe("column");
    expect(decl("aside#panel", "background")).toBe("var(--card)");
    expect(decl("aside#panel", "border-left")).toBe("1px solid var(--hairline)");
    expect(decl("aside#panel", "position")).toBe("relative");
    expect(decl("aside#panel", "box-shadow")).toBeUndefined();
    expect(decl("aside#panel[hidden]", "display")).toBe("none");
  });

  test("the resize handle and tab strip are quiet tokens", () => {
    expect(decl(".panel-resize", "cursor")).toBe("col-resize");
    expect(decl(".panel-resize", "position")).toBe("absolute");
    expect(decl(".tabstrip", "display")).toBe("flex");
    expect(decl(".tabstrip", "overflow-x")).toBe("auto");
    expect(decl(".tabstrip", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".tab-item", "display")).toBe("inline-flex");
    expect(decl(".tab-item.active", "border-bottom-color")).toBe("var(--pine)");
    expect(decl(".tab-label", "text-overflow")).toBe("ellipsis");
    expect(decl(".tab-close", "color")).toBe("var(--muted)");
    expect(decl("#panel-body", "flex")).toBe("1");
    expect(decl("#panel-body", "min-height")).toBe("0");
  });
});

describe("pdf document frame", () => {
  test("the PDF frame fills the file tab body", () => {
    expect(decl(".filetab-pdf-view", "height")).toBe("100%");
    expect(decl(".filetab-pdf-frame", "width")).toBe("100%");
    expect(decl(".filetab-pdf-frame", "height")).toBe("100%");
    expect(decl(".filetab-pdf-frame", "border")).toBe("none");
  });
});

describe("closed tab", () => {
  test("the closed tab body is a scrolling card list under a token filter bar", () => {
    expect(indexHTML).toContain(`<div id="closed-tab" class="closed-tab-view" hidden></div>`);
    expect(decl(".closed-tab-view", "display")).toBe("flex");
    expect(decl(".closed-tab-view", "flex-direction")).toBe("column");
    expect(decl(".closed-tab-view", "height")).toBe("100%");
    expect(decl(".closed-tab-view", "overflow")).toBe("hidden");
    expect(decl(".closed-body", "overflow")).toBe("auto");
    expect(decl(".closed-body", "flex")).toBe("1");
    expect(decl(".closed-body", "min-height")).toBe("0");
    expect(decl(".closed-filter-bar", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".closed-filter-input", "background")).toBe("var(--canvas)");
    expect(decl(".closed-filter-input", "color")).toBe("var(--ink)");
    expect(decl(".closed-filter-input", "border")).toBe("1px solid var(--hairline)");
  });
});

describe("studio sheet", () => {
  test("the header carries icon actions and the meta line has state and a copyable id", () => {
    expect(decl(".drawer-head-actions", "display")).toBe("flex");
    expect(decl(".actions button", "width")).toBe("28px");
    expect(decl(".actions button", "height")).toBe("28px");
    expect(decl(".actions button", "padding")).toBe("0");
    expect(decl(".d-meta .sep", "color")).toBe("var(--faint)");
    expect(decl(".d-sub", "display")).toBe("inline-flex");
    expect(decl(".copy-id span", "font-variant-numeric")).toBe("tabular-nums");
  });

  test("the now strip reads step, model and elapsed and hides when empty", () => {
    expect(decl(".d-now:empty", "display")).toBe("none");
    expect(decl(".d-evidence:empty", "display")).toBe("none");
    expect(decl(".now-strip", "border-left")).toBe("3px solid var(--pine)");
    expect(decl(".now-strip.awaiting", "border-left-color")).toBe("var(--tide)");
    expect(decl(".now-meta", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".now-meta .elapsed", "color")).toBe("var(--ink)");
    expect(decl(".now-log:empty", "display")).toBe("none");
  });

  test("evidence uses the fact vocabulary and outcome colours", () => {
    expect(decl(".evidence", "background")).toBe("var(--card)");
    expect(decl(".facts", "display")).toBe("flex");
    expect(decl(".fact-row dt", "color")).toBe("var(--muted)");
    expect(decl(".outcome.ok", "color")).toBe("var(--moss)");
    expect(decl(".outcome.bad", "color")).toBe("var(--rust)");
    expect(decl(".attempt", "font-variant-numeric")).toBe("tabular-nums");
  });
});

describe("rails and spacing", () => {
  test("each sub-column carries a distinct quiet rail that cannot be mistaken for a card state", () => {
    expect(decl(".sub", "border-left")).toBe("3px solid var(--hairline)");
    expect(decl(".sub", "padding-left")).toBe("var(--space-2)");
    const rails = [".sub-ready", ".sub-doing", ".sub-done", ".sub-published"].map((sel) => decl(sel, "border-left-color"));
    expect(rails.every((colour) => /^var\(--[a-z-]+\)$/.test(colour || ""))).toBe(true);
    expect(new Set(rails).size).toBe(4);
    for (const colour of rails) expect(["var(--rust)", "var(--ochre)", "var(--pine)"]).not.toContain(colour);
  });

  test("the header stepper centres its icons and counts", () => {
    expect(decl(".cstep", "display")).toBe("flex");
    expect(decl(".cstep", "align-items")).toBe("center");
    expect(decl(".cstep", "gap")).toBe("var(--space-2)");
    expect(decl(".step", "display")).toBe("inline-flex");
    expect(decl(".step", "align-items")).toBe("center");
  });

  test("groups are separated by a hairline", () => {
    expect(decl(".sub + .sub", "border-top")).toBe("1px solid var(--hairline)");
  });

  test("columns are 296px and the empty placeholder is not italic", () => {
    expect(decl(".column", "width")).toBe("296px");
    expect(decl(".column", "min-width")).toBe("296px");
    expect(decl(".empty", "font-style")).toBeUndefined();
    expect(css).not.toContain(".column.empty");
    expect(css).not.toContain("main.compact");
  });

  test("the board spacing is the tuned one", () => {
    expect(decl("#board-canvas", "gap")).toBe("12px");
    expect(decl("#board-canvas", "padding")).toBe("var(--space-4)");
    expect(decl(".column", "padding")).toBe("var(--space-3)");
    expect(decl(".card", "padding")).toBe("7px 9px");
    expect(decl(".card", "margin-bottom")).toBe("var(--space-2)");
    expect(decl(".card .m", "gap")).toBe("var(--space-1) var(--space-2)");
  });
});

describe("add-project dialog styles", () => {
  test("add-project dialog styles use tokens with no italic copy", () => {
    expect(decl("dialog.add-project", "background")).toBe("var(--card)");
    expect(decl("dialog.add-project", "color")).toBe("var(--ink)");
    expect(decl("dialog.add-project", "border")).toBe("1px solid var(--hairline)");
    expect(decl("dialog.add-project", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("dialog.add-project", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("dialog.add-project::backdrop", "background")).toBe("var(--scrim)");
    expect(decl(".add-project-hint", "color")).toBe("var(--muted)");
    expect(decl(".add-project-error", "color")).toBe("var(--rust)");
    expect(decl(".add-project-hint", "font-style")).toBeUndefined();
    expect(decl(".add-project-error", "font-style")).toBeUndefined();
    expect(indexHTML).toContain('id="dlg-add-project"');
    expect(indexHTML).toContain('id="add-project-url"');
    expect(indexHTML).toContain('role="alert"');
    expect(indexHTML).not.toContain("italic");
  });
});

describe("setup wizard dialog styles", () => {
  test("the setup dialog scrolls a wide body and styles previews", () => {
    expect(decl("dialog.setup", "width")).toBe("min(880px, 92vw)");
    expect(decl("dialog.setup", "background")).toBe("var(--card)");
    expect(decl("dialog.setup", "color")).toBe("var(--ink)");
    expect(decl("dialog.setup", "border")).toBe("1px solid var(--hairline)");
    expect(decl("dialog.setup", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("dialog.setup", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("dialog.setup::backdrop", "background")).toBe("var(--scrim)");
    expect(decl(".setup-body", "overflow")).toBe("auto");
    expect(decl(".setup-body", "max-height")).toBe("60vh");
    expect(decl(".setup-file-preview", "overflow")).toBe("auto");
    expect(decl(".setup-file-preview", "background")).toBe("var(--canvas)");
    expect(decl(".setup-file-preview", "white-space")).toBe("pre");
    expect(decl(".setup-compare-link", "color")).toBe("var(--ink)");
    expect(decl(".setup-compare-link", "text-decoration")).toBe("underline");
    expect(decl(".setup-compare-link", "font-style")).toBeUndefined();
    expect(decl(".setup-error", "color")).toBe("var(--rust)");
    expect(decl(".setup-error", "font-style")).toBeUndefined();
    expect(indexHTML).toContain('id="dlg-setup"');
    expect(indexHTML).toContain('id="setup-error"');
    expect(indexHTML).toContain('role="alert"');
    expect(indexHTML.indexOf('id="dlg-setup"')).toBeGreaterThan(indexHTML.indexOf('id="dlg-add-project"'));
    expect(indexHTML).not.toContain("italic");
  });
});

describe("board canvas and zoom control", () => {
  test("main is the scroll container and #board-canvas takes the flex row and CSS zoom", () => {
    expect(decl("main", "position")).toBe("relative");
    expect(decl("main", "min-width")).toBe("0");
    expect(decl("main", "overflow")).toBe("auto");
    expect(decl("main", "--board-zoom")).toBe("1");
    expect(decl("main", "display")).toBeUndefined();
    expect(decl("main", "gap")).toBeUndefined();
    expect(decl("main", "padding")).toBeUndefined();
    expect(decl("#board-sizer", "overflow")).toBe("hidden");
    expect(decl("#board-canvas", "zoom")).toBe("var(--board-zoom)");
    expect(decl("#board-canvas", "display")).toBe("flex");
    expect(decl("#board-canvas", "gap")).toBe("12px");
    expect(decl("#board-canvas", "padding")).toBe("var(--space-4)");
    expect(decl("#board-canvas", "align-items")).toBe("flex-start");
    expect(decl("#board-canvas", "width")).toBe("max-content");
  });

  test("#board-shell owns the floating control outside the scroll container", () => {
    expect(decl("#board-shell", "position")).toBe("relative");
    expect(decl("#board-shell", "flex")).toBe("1");
    expect(decl("#board-shell", "min-width")).toBe("0");
    expect(decl("#board-shell", "display")).toBe("flex");
    expect(decl("#zoom", "position")).toBe("absolute");
    expect(decl("#zoom", "right")).toBe("var(--space-3)");
    expect(decl("#zoom", "bottom")).toBe("var(--space-3)");
    expect(decl("#zoom", "z-index")).toBe("2");
    expect(decl("#zoom", "border")).toBe("1px solid var(--hairline)");
    expect(decl("#zoom", "background")).toBe("var(--card)");
    expect(decl("#zoom", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("#zoom", "box-shadow")).toBe("var(--shadow-raised)");
    expect(css).not.toContain("main.compact");
  });

  test("the fit maths constants match the stylesheet", () => {
    const px = (value: string | undefined) => Number((value || "").replace("px", ""));
    expect(px(decl(".column", "width"))).toBe(BOARD.column);
    expect(px(decl("#board-canvas", "gap"))).toBe(BOARD.gap);
    expect(px(decl(":root", "--space-4"))).toBe(BOARD.pad);
  });
});

describe("board navigator", () => {
  test("#navigator sits inside #board-shell in index.html", () => {
    const shell = indexHTML.indexOf('<div id="board-shell">');
    const navigator = indexHTML.indexOf('id="navigator"');
    const zoom = indexHTML.indexOf('id="zoom"');
    const panel = indexHTML.indexOf('<aside id="panel"');
    expect(shell).toBeGreaterThanOrEqual(0);
    expect(navigator).toBeGreaterThan(shell);
    expect(navigator).toBeLessThan(panel);
    expect(navigator).toBeLessThan(zoom);
    expect(indexHTML).toContain(
      '<div id="navigator" role="group" aria-label="Board navigator" tabindex="0" hidden></div>',
    );
  });

  test("the navigator floats above the zoom control at the fixed NAV_SIZE", () => {
    const px = (value: string | undefined) => Number((value || "").replace("px", ""));
    expect(decl("#navigator", "position")).toBe("absolute");
    expect(decl("#navigator", "right")).toBe("var(--space-3)");
    expect(decl("#navigator", "bottom")).toBe("calc(var(--space-3) + 44px)");
    expect(px(decl("#navigator", "width"))).toBe(NAV_SIZE.width);
    expect(px(decl("#navigator", "height"))).toBe(NAV_SIZE.height);
    expect(decl("#navigator", "z-index")).toBe("2");
    expect(decl("#navigator", "opacity")).toBe(".9");
    expect(decl("#navigator", "background")).toBe("var(--card)");
    expect(decl("#navigator", "border")).toBe("1px solid var(--hairline)");
    expect(decl("#navigator", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("#navigator", "box-shadow")).toBe("var(--shadow-raised)");
    expect(decl("#navigator", "overflow")).toBe("hidden");
    expect(decl("#navigator", "cursor")).toBe("pointer");
    expect(decl("#navigator:hover", "opacity")).toBe("1");
    expect(decl("#navigator:focus-visible", "opacity")).toBe("1");
  });

  test("minimap marks, holding columns and the viewport use state and structure tokens", () => {
    expect(decl(".nav-col", "fill")).toBe("var(--well)");
    expect(decl(".nav-col", "stroke")).toBe("var(--hairline)");
    expect(decl(".nav-col.holding", "fill")).toBe("var(--canvas)");
    expect(decl(".nav-col.holding", "stroke")).toBe("var(--hairline)");
    expect(decl(".nav-col.holding", "stroke-dasharray")).toBe("2 2");
    expect(decl(".nav-card", "fill")).toBe("var(--muted)");
    expect(decl(".nav-card.failed", "fill")).toBe("var(--rust)");
    expect(decl(".nav-card.awaiting", "fill")).toBe("var(--tide)");
    expect(decl(".nav-card.running", "fill")).toBe("var(--pine)");
    expect(decl(".nav-viewport", "fill")).toBe("var(--pine-soft)");
    expect(decl(".nav-viewport", "fill-opacity")).toBe(".35");
    expect(decl(".nav-viewport", "stroke")).toBe("var(--pine)");
    expect(decl(".nav-viewport", "stroke-width")).toBe("1.5");
  });
});

describe("seats", () => {
  test("seats are hairline squares and a held seat is pine", () => {
    expect(decl(".seats", "display")).toBe("flex");
    expect(decl(".seats", "flex-wrap")).toBe("nowrap");
    expect(decl(".seat", "width")).toBe("28px");
    expect(decl(".seat", "height")).toBe("28px");
    expect(decl(".seat", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".seat", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".seat", "background")).toBe("var(--canvas)");
    expect(decl(".seat.held", "background")).toBe("var(--pine)");
    expect(decl(".seat.held", "color")).toBe("var(--card)");
    expect(decl(".seat.held.starting", "background")).toBe("var(--pine-soft)");
    expect(decl(".seat.held.starting", "color")).toBe("var(--pine)");
    expect(decl(".seat-title", "display")).toBe("none");
    expect(decl(".seat-where", "display")).toBe("none");
    expect(decl(".seats[data-wide=\"1\"] .seat.held .seat-title", "display")).toBe("inline-block");
    expect(decl(".session-seat", "width")).toBe("28px");
    expect(decl(".session-seat", "height")).toBe("28px");
    expect(decl(".session-seat.idle", "border-style")).toBe("dashed");
    expect(decl(".session-seat.working", "color")).toBe("var(--pine)");
    expect(decl(".session-seat.replied::after", "background")).toBe("var(--ochre)");
  });


  test("the seat count is hidden until the header is narrow", () => {
    expect(decl(".seats-count", "display")).toBe("none");
    const narrow = parseCSS(atRule(raw, "@media (max-width: 900px)"));
    expect(narrow.get(".seats .seats-count")?.get("display")).toBe("inline-flex");
    expect(narrow.get(".seats .seat")?.get("display")).toBe("none");
  });

  test("the elapsed and the pool count use tabular figures", () => {
    expect(decl(".seats-count", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".elapsed", "font-variant-numeric")).toBe("tabular-nums");
  });

  test("a compact held seat shows its duration nowrap with no extra margin", () => {
    expect(decl(".seat.held", "width")).toBe("auto");
    expect(decl(".seat.held", "white-space")).toBe("nowrap");
    expect(decl(".seat.held", "background")).toBe("var(--pine)");
    expect(decl(".seat.held.starting", "background")).toBe("var(--pine-soft)");
    expect(decl(".seat .elapsed", "margin-left")).toBe("0");
    expect(decl(".seat .elapsed", "white-space")).toBe("nowrap");
    expect(decl(".elapsed", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl('.seats[data-wide="1"] .seat.held', "max-width")).toBe("220px");
  });

  test("atRule returns the block body for a media query", () => {
    const body = atRule(raw, "@media (max-width: 900px)");
    expect(body).toContain(".seats .seat");
    expect(body).not.toContain("@media");
    expect(atRule(raw, "@media (min-width: 1px)")).toBe("");
    expect(atRule("x", "x")).toBe("");
    expect(atRule("a { b {", "a")).toBe("");
  });
});

describe("focus, palette and confirmations", () => {
  test("focus rings use pine on cards, buttons and palette rows", () => {
    expect(decl(".card.focus", "outline")).toBe("2px solid var(--pine)");
    for (const selector of [
      "button:focus-visible",
      "[tabindex]:focus-visible",
      ".card:focus-visible",
      ".seat:focus-visible",
      ".palette-item:focus-visible",
    ]) {
      expect(decl(selector, "outline")).toBe("2px solid var(--pine)");
    }
  });

  test("the palette and shortcut overlays sit on the overlay plane", () => {
    for (const selector of [".palette", ".keys"]) {
      expect(decl(selector, "background")).toBe("var(--card)");
      expect(decl(selector, "box-shadow")).toBe("var(--shadow-overlay)");
      expect(decl(selector, "position")).toBe("fixed");
      expect(decl(selector, "z-index")).toBe("30");
    }
    expect(decl(".palette[hidden]", "display")).toBe("none");
    expect(decl(".keys[hidden]", "display")).toBe("none");
    expect(decl(".palette-item.active", "background")).toBe("var(--pine-soft)");
    expect(decl(".palette-hint", "color")).toBe("var(--muted)");
  });

  test("confirmations share the token language and the header notice is reused", () => {
    expect(decl("dialog.confirm", "background")).toBe("var(--card)");
    expect(decl("dialog.confirm", "color")).toBe("var(--ink)");
    expect(decl("dialog.confirm", "border")).toBe("1px solid var(--hairline)");
    expect(decl("dialog.confirm", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("dialog.confirm::backdrop", "background")).toBe("var(--scrim)");
    expect(decl(".confirm p", "color")).toBe("var(--muted)");
    expect(raw).toContain(".notice {");
    expect(indexHTML).toContain(`id="notice" class="notice"`);
  });

  test("chat styling uses tokens for bubbles, composer and cues", () => {
    expect(decl(".chat-tab", "display")).toBe("flex");
    expect(decl(".chat-bubble", "background")).toBe("var(--pine)");
    expect(decl(".chat-bubble", "color")).toBe("var(--card)");
    expect(decl(".chat-bubble", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".entry.chat-user", "justify-content")).toBe("flex-end");
    expect(decl(".chat-btn-primary", "background")).toBe("var(--pine)");
    expect(decl(".chat-btn-stop", "background")).toBe("var(--rust)");
    expect(decl(".chat-slash-menu", "background")).toBe("var(--card)");
    expect(decl(".chat-slash-menu", "box-shadow")).toBe("var(--shadow-raised)");
    expect(decl(".slash-item .slash-name", "color")).toBe("var(--pine)");
  });

  test("folded turns keep the header quiet and work behind a pine-accented fold", () => {
    expect(decl(".entry.turn", "flex-direction")).toBe("column");
    expect(decl(".turn-reply", "display")).toBe("flex");
    expect(decl(".turn-head", "font-size")).toBe("11px");
    expect(decl(".turn-head", "color")).toBe("var(--muted)");
    expect(decl(".turn-head", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".turn-mark", "color")).toBe("var(--pine)");
    expect(decl(".turn-sep", "color")).toBe("var(--faint)");
    expect(decl(".turn-time", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".turn-aborted", "color")).toBe("var(--rust)");
    expect(decl(".turn-summary", "cursor")).toBe("pointer");
    expect(decl(".turn-summary", "list-style")).toBe("none");
    expect(decl(".turn-steps", "border-left")).toBe("1px solid var(--hairline)");
    expect(decl(".tool-group-label", "color")).toBe("var(--pine)");
    expect(decl(".tool-group-label", "cursor")).toBe("pointer");
    expect(decl(".tool-group-rows", "border-left")).toBe("1px solid var(--hairline)");
  });

  test("live turn line carries activity, elapsed and Stop in pine ink", () => {
    expect(decl(".turn-live-row", "display")).toBe("flex");
    expect(decl(".turn-live-line", "display")).toBe("flex");
    expect(decl(".turn-live-line", "list-style")).toBe("none");
    expect(decl(".turn-live-line", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".turn-live-dot", "background")).toBe("var(--pine)");
    expect(decl(".turn-live-activity", "color")).toBe("var(--ink)");
    expect(decl(".turn-live-elapsed", "color")).toBe("var(--muted)");
    expect(decl(".turn-answer.streaming::after", "color")).toBe("var(--pine)");
    expect(decl(".turn-stop", "flex")).toBe("none");
  });

  test("answer actions stay quiet until hovered", () => {
    expect(decl(".answer-actions", "display")).toBe("flex");
    expect(decl(".answer-actions", "gap")).toBe("var(--space-2)");
    expect(decl(".answer-copy", "color")).toBe("var(--muted)");
    expect(decl(".answer-copy", "font-size")).toBe("11px");
    expect(decl(".answer-open-card", "text-decoration")).toBe("none");
    expect(decl(".answer-copy:hover", "color")).toBe("var(--pine)");
    expect(decl(".answer-copy:hover", "border-radius")).toBe("var(--r-ctl)");
  });
});

describe("chat model select", () => {
  test("the chat header has an active board pill before the branch pill", () => {
    const start = indexHTML.indexOf('<div class="chat-status-strip">');
    const end = indexHTML.indexOf('<div class="chat-controls">', start);
    const strip = indexHTML.slice(start, end);
    expect(strip).toContain(`<span id="chat-board" class="chat-meta-pill" title="Active board"></span>`);
    expect(strip.indexOf(`id="chat-board"`)).toBeGreaterThan(-1);
    expect(strip.indexOf(`id="chat-board"`)).toBeLessThan(strip.indexOf(`id="chat-branch"`));
  });

  test("the model select sits left of the connection pill in index.html", () => {
    const start = indexHTML.indexOf('<div class="chat-status-strip">');
    const end = indexHTML.indexOf('<div class="chat-controls">', start);
    const strip = indexHTML.slice(start, end);
    expect(strip).not.toContain(`<span id="chat-model"`);
    expect(strip).toContain(`<select id="chat-model" class="chat-meta-select" title="Configured model" aria-label="Session model" hidden></select>`);
    expect(strip.indexOf(`class="chat-spacer"`)).toBeLessThan(strip.indexOf(`id="chat-model"`));
    expect(strip.indexOf(`id="chat-model"`)).toBeLessThan(strip.indexOf(`id="chat-conn"`));
  });

  test("the model select is compact and token-coloured", () => {
    expect(decl(".chat-meta-select", "font-size")).toBe("11px");
    expect(decl(".chat-meta-select", "color")).toBe("var(--muted)");
    expect(decl(".chat-meta-select", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".chat-meta-select", "background")).toBe("var(--card)");
    expect(decl(".chat-meta-select", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".chat-meta-select", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".chat-meta-select", "min-width")).toBe("0");
    expect(decl(".chat-meta-select", "max-width")).toBe("120px");
    expect(decl(".chat-meta-select", "padding")).toBe("1px var(--space-1)");
  });
});

describe("operator bubble", () => {
  test("the operator bubble is pine with warm-white text that out-specifies prose", () => {
    expect(decl(".entry.chat-user .chat-bubble", "background")).toBe("var(--pine)");
    expect(decl(".entry.chat-user .chat-bubble", "color")).toBe("var(--card)");
    expect(indexHTML.indexOf("/prose.css")).toBeGreaterThan(indexHTML.indexOf("/style.css"));
    expect(specificity(".entry.chat-user .chat-bubble")).toBeGreaterThan(specificity(".prose"));
    expect(contrast(PALETTE["--pine"], PALETTE["--card"])).toBeGreaterThanOrEqual(4.5);
    expect(contrast(PALETTE["--pine"], PALETTE["--ink"])).toBeLessThan(4.5);
  });

  test("links and inline code inside the pine bubble stay legible", () => {
    expect(decl(".entry.chat-user .chat-bubble a:not(.mention-chip)", "color")).toBe(
      "var(--card)",
    );
    expect(decl(".entry.chat-user .chat-bubble a:not(.mention-chip):hover", "color")).toBe(
      "var(--pine-soft)",
    );
    expect(decl(".entry.chat-user .chat-bubble code", "color")).toBe("var(--ink)");
    expect(proseRules.get(".prose code")?.get("background")).toBe("var(--well)");
    expect(specificity(".entry.chat-user .chat-bubble a:not(.mention-chip)")).toBeGreaterThan(
      specificity(".prose a"),
    );
    expect(
      specificity(".entry.chat-user .chat-bubble a:not(.mention-chip):hover"),
    ).toBeGreaterThan(specificity(".prose a:hover"));
    expect(specificity(".entry.chat-user .chat-bubble code")).toBeGreaterThan(
      specificity(".prose code"),
    );
    expect(contrast(PALETTE["--ink"], PALETTE["--well"])).toBeGreaterThanOrEqual(4.5);
  });

  test("the file mention chip takes ink inside the pine bubble", () => {
    expect(decl(".entry.chat-user .chat-bubble .mention-chip.file", "color")).toBe("var(--ink)");
    expect(decl(".mention-chip.file", "background")).toBe("var(--well)");
    expect(specificity(".entry.chat-user .chat-bubble .mention-chip.file")).toBeGreaterThan(
      specificity(".mention-chip.file"),
    );
    expect(contrast(PALETTE["--ink"], PALETTE["--well"])).toBeGreaterThanOrEqual(4.5);
  });

  test("the card mention chip keeps pine on pine-soft inside the pine bubble", () => {
    expect(decl(".mention-chip.card", "background")).toBe("var(--pine-soft)");
    expect(decl(".mention-chip.card", "color")).toBe("var(--pine)");
    // The bubble's anchor repaint must exclude chips, or card chips become card-on-pine-soft
    // (1.24:1) and vanish on hover; every scoped anchor rule must carry the :not guard.
    const bubbleAnchors = [...rules.keys()].filter((k) =>
      k.startsWith(".entry.chat-user .chat-bubble a"),
    );
    expect(bubbleAnchors.length).toBe(2);
    for (const selector of bubbleAnchors) {
      expect(selector).toContain(":not(.mention-chip)");
      expect(specificity(selector)).toBeGreaterThan(specificity(".mention-chip.card"));
    }
    expect(contrast(PALETTE["--pine"], PALETTE["--pine-soft"])).toBeGreaterThanOrEqual(4.5);
  });
});

describe("css contract helpers", () => {
  test("specificity weighs ids over classes over elements", () => {
    expect(specificity(".prose")).toBe(10);
    expect(specificity("a")).toBe(1);
    expect(specificity(".prose a")).toBe(11);
    expect(specificity(".prose a:hover")).toBe(21);
    expect(specificity("[hidden]")).toBe(10);
    expect(specificity(":root")).toBe(10);
    expect(specificity("::after")).toBe(10);
    expect(specificity("#x .y div")).toBe(111);
    expect(specificity("main section h1")).toBe(3);
  });

  test("contrast is the WCAG ratio of the two colours", () => {
    expect(contrast("#000000", "#FFFFFF")).toBeCloseTo(21, 5);
    expect(contrast("#FFFFFF", "#000000")).toBeCloseTo(21, 5);
    expect(contrast("#2F5D50", "#FFFDF8")).toBeCloseTo(7.37, 2);
    expect(contrast("#2F5D50", "#2F5D50")).toBeCloseTo(1, 5);
  });
});

describe("agent seat detail popover", () => {
  test("the seat detail overlay uses the overlay surface and linen-and-pine tokens", () => {
    expect(decl("#seat-detail", "position")).toBe("fixed");
    expect(decl("#seat-detail", "z-index")).toBe("20");
    expect(decl("#seat-detail", "width")).toBe("min(320px, calc(100vw - 32px))");
    expect(decl("#seat-detail", "max-height")).toBe("calc(100vh - 32px)");
    expect(decl("#seat-detail", "background")).toBe("var(--card)");
    expect(decl("#seat-detail", "border")).toBe("1px solid var(--hairline)");
    expect(decl("#seat-detail", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("#seat-detail", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("#seat-detail", "color")).toBe("var(--ink)");
    expect(decl("#seat-detail", "font-size")).toBe("12px");
    expect(decl("#seat-detail", "padding")).toBe("var(--space-3)");
    expect(decl("#seat-detail", "gap")).toBe("var(--space-2)");
    expect(decl("#seat-detail", "pointer-events")).toBe("none");
    expect(decl("#seat-detail", "animation")).toBeUndefined();
    expect(decl("#seat-detail", "transition")).toBeUndefined();
    expect(decl(".seat-detail-id", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".seat-detail-elapsed", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".seat-detail-duration", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".seat-detail-rework", "background")).toBe("var(--ochre-soft)");
    expect(decl(".seat-detail-rework", "color")).toBe("var(--ochre)");
    expect(css).not.toContain(".seat-detail a");
    expect(indexHTML).toContain(`<div id="seat-detail" class="seat-detail" role="tooltip" hidden></div>`);
    expect(indexHTML.indexOf('id="seat-detail"')).toBeGreaterThan(indexHTML.indexOf('id="col-info"'));
  });
});

describe("column info popover", () => {
  test("the overlay surface uses the linen-and-pine tokens and fixed placement", () => {
    expect(decl("#col-info", "position")).toBe("fixed");
    expect(decl("#col-info", "z-index")).toBe("20");
    expect(decl("#col-info", "width")).toBe("min(760px, calc(100vw - 32px))");
    expect(decl("#col-info", "max-height")).toBe("calc(100vh - 32px)");
    expect(decl("#col-info", "background")).toBe("var(--card)");
    expect(decl("#col-info", "border")).toBe("1px solid var(--hairline)");
    expect(decl("#col-info", "border-radius")).toBe("var(--r-col)");
    expect(decl("#col-info", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("#col-info", "color")).toBe("var(--ink)");
    expect(decl("#col-info", "font-size")).toBe("13px");
    expect(decl("#col-info", "animation")).toBe("ci-in 150ms ease-out");
    expect(decl("#col-info", "display")).toBe("flex");
    expect(decl("#col-info", "flex-direction")).toBe("column");
  });

  test("the head stays put and the body scrolls as a two-column grid", () => {
    expect(decl(".ci-head", "flex")).toBe("0 0 auto");
    expect(decl(".ci-head", "padding")).toBe("var(--space-4)");
    expect(decl(".ci-head", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".ci-wip", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".ci-wip.limit", "color")).toBe("var(--rust)");
    expect(decl(".ci-desc", "font-size")).toBe("12px");
    expect(decl(".ci-body", "flex")).toBe("1 1 auto");
    expect(decl(".ci-body", "min-height")).toBe("0");
    expect(decl(".ci-body", "max-height")).toBe("min(70vh, 640px)");
    expect(decl(".ci-body", "overflow-y")).toBe("auto");
    expect(decl(".ci-body", "scrollbar-gutter")).toBe("stable");
    expect(decl(".ci-body", "scrollbar-width")).toBe("thin");
    expect(decl(".ci-body", "scrollbar-color")).toBe("var(--muted) transparent");
    expect(decl(".ci-body", "display")).toBe("grid");
    expect(decl(".ci-body", "grid-template-columns")).toBe("248px 1fr");
    expect(decl(".ci-body", "gap")).toBe("var(--space-4)");
    expect(decl(".ci-body", "padding")).toBe("var(--space-4)");
    expect(decl(".ci-body", "align-items")).toBe("start");
    expect(decl(".ci-body::-webkit-scrollbar", "width")).toBe("8px");
    expect(decl(".ci-body::-webkit-scrollbar", "background")).toBe("transparent");
    expect(decl(".ci-body::-webkit-scrollbar-track", "background")).toBe("transparent");
    expect(decl(".ci-body::-webkit-scrollbar-thumb", "background")).toBe("var(--muted)");
    expect(decl(".ci-body::-webkit-scrollbar-thumb", "border-radius")).toBe("999px");
    const narrow = parseCSS(atRule(raw, "@media (max-width: 700px)"));
    expect(narrow.get(".ci-body")?.get("grid-template-columns")).toBe("1fr");
  });

  test("sections and pipeline colours paint from tokens", () => {
    expect(decl(".ci-sec + .ci-sec", "border-top")).toBe("1px solid var(--hairline)");
    expect(decl(".ci-sec + .ci-sec", "padding-top")).toBe("var(--space-3)");
    expect(decl(".ci-sec + .ci-sec", "margin-top")).toBe("var(--space-3)");
    expect(decl(".ci-h", "font-size")).toBe("11px");
    expect(decl(".ci-h", "color")).toBe("var(--muted)");
    expect(decl(".ci-h", "display")).toBe("inline-flex");
    expect(decl(".ci-h", "gap")).toBe("var(--space-1)");
    expect(decl(".ci-ic-agent", "color")).toBe("var(--pine)");
    expect(decl(".ci-ic-human", "color")).toBe("var(--tide)");
    expect(decl(".ci-ic-command", "color")).toBe("var(--fjord)");
    expect(decl(".ci-ic-ink", "color")).toBe("var(--ink)");
    expect(decl(".ci-lead", "font-size")).toBe("12px");
    expect(decl(".ci-lead", "color")).toBe("var(--ink)");
    expect(decl(".ci-kv", "font-size")).toBe("11px");
    expect(decl(".ci-kv", "color")).toBe("var(--muted)");
    expect(decl(".ci-kv", "overflow-wrap")).toBe("anywhere");
    expect(decl(".ci-mono", "font-family")).toContain("ui-monospace");
    expect(decl(".ci-mono", "overflow-wrap")).toBe("anywhere");
    expect(decl(".ci-mono", "color")).toBe("var(--ink)");
    expect(decl(".ci-model", "color")).toBe("var(--ink)");
    expect(decl(".ci-rung-desc", "font-size")).toBe("11px");
    expect(decl(".ci-rung-desc", "color")).toBe("var(--muted)");
    expect(decl(".ci-none", "font-size")).toBe("11px");
    expect(decl(".ci-none", "color")).toBe("var(--faint)");
    expect(decl(".ci-none", "font-style")).toBe("italic");
    expect(decl(".ci-when", "font-family")).toContain("ui-monospace");
  });

  test("popover prose styles inline code from the well token and resets block margins", () => {
    expect(decl(".ci-prose p", "margin")).toBe("0 0 var(--space-1)");
    expect(decl(".ci-prose ul", "margin")).toBe("0 0 var(--space-1)");
    expect(decl(".ci-prose ol", "margin")).toBe("0 0 var(--space-1)");
    expect(decl(".ci-prose > :first-child", "margin-top")).toBe("0");
    expect(decl(".ci-prose > :last-child", "margin-bottom")).toBe("0");
    expect(decl(".ci-prose code", "background")).toBe("var(--well)");
    expect(decl(".ci-prose code", "border-radius")).toBe("4px");
    expect(decl(".ci-prose code", "font")).toContain("ui-monospace");
    expect(decl(".ci-prose a", "text-decoration")).toBe("underline");
    expect(decl(".ci-prose a:hover", "color")).toBe("var(--pine)");
    expect(decl(".ci-prose a:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".ci-prose a:focus-visible", "outline-offset")).toBe("2px");
    expect(decl(".ci-prose pre", "background")).toBe("var(--well)");
    expect(decl(".ci-prompt", "margin")).toBe("0 0 var(--space-2)");
    expect(decl(".ci-prompt-label", "display")).toBe("block");
    expect(decl(".ci-prompt-label", "font-family")).toContain("ui-monospace");
    expect(decl(".ci-prompt-label", "color")).toBe("var(--muted)");
  });

  test("gates carry a typed rail and readable row details", () => {
    expect(decl(".ci-gate", "border-left")).toBe("2px solid var(--hairline)");
    expect(decl(".ci-gate-command", "border-left-color")).toBe("var(--fjord)");
    expect(decl(".ci-gate-card", "border-left-color")).toBe("var(--ink)");
    expect(decl(".ci-gate-human", "border-left-color")).toBe("var(--tide)");
    expect(decl(".ci-gate-llm", "border-left-color")).toBe("var(--pine)");
    expect(decl(".ci-gate-id", "font-family")).toContain("ui-monospace");
    expect(decl(".ci-gate-desc", "font-size")).toBe("12px");
    expect(decl(".ci-gate-desc", "color")).toBe("var(--ink)");
    expect(decl(".ci-gate-time", "font-variant-numeric")).toBe("tabular-nums");
  });

  test("the fixed popover footer and file links use ink and pine tokens", () => {
    expect(decl(".ci-foot", "flex")).toBe("0 0 auto");
    expect(decl(".ci-foot", "padding")).toBe("var(--space-2) var(--space-4)");
    expect(decl(".ci-foot", "border-top")).toBe("1px solid var(--hairline)");
    expect(decl(".ci-foot", "font-family")).toContain("ui-monospace");
    expect(decl(".ci-foot", "font-size")).toBe("11px");
    expect(decl(".ci-file", "color")).toBe("var(--ink)");
    expect(decl(".ci-file", "text-decoration")).toBe("underline");
    expect(decl(".ci-file", "text-underline-offset")).toBe("2px");
    expect(decl(".ci-file:hover", "color")).toBe("var(--pine)");
    expect(decl(".ci-file:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".ci-file:focus-visible", "outline-offset")).toBe("2px");
    expect(decl(".ci-file-link", "color")).toBe("var(--ink)");
    expect(decl(".ci-file-link", "text-decoration")).toBe("underline");
    expect(decl(".ci-file-link", "text-underline-offset")).toBe("2px");
    expect(decl(".ci-file-link:hover", "color")).toBe("var(--pine)");
    expect(decl(".ci-file-link:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".ci-file-link:focus-visible", "outline-offset")).toBe("2px");
  });

  test("the info button is quiet until hovered or focused", () => {
    expect(decl(".cinfo", "display")).toBe("inline-flex");
    expect(decl(".cinfo", "align-items")).toBe("center");
    expect(decl(".cinfo", "justify-content")).toBe("center");
    expect(decl(".cinfo", "width")).toBe("18px");
    expect(decl(".cinfo", "height")).toBe("18px");
    expect(decl(".cinfo", "padding")).toBe("0");
    expect(decl(".cinfo", "border")).toBe("0");
    expect(decl(".cinfo", "background")).toBe("transparent");
    expect(decl(".cinfo", "color")).toBe("var(--faint)");
    expect(decl(".cinfo:hover", "color")).toBe("var(--ink)");
    expect(decl(".cinfo:focus", "color")).toBe("var(--ink)");
  });

  test("the open animation is disabled under reduced motion and the dialog is outside the board", () => {
    const reduced = parseCSS(atRule(raw, "@media (prefers-reduced-motion: reduce)"));
    expect(reduced.get("#col-info")?.get("animation")).toBe("none");
    expect(indexHTML).toContain(`<div id="col-info" class="col-info" role="dialog" aria-label="Column definition" hidden></div>`);
    expect(indexHTML.indexOf(`id="col-info"`)).toBeGreaterThan(indexHTML.indexOf(`</main>`));
    expect(indexHTML.indexOf(`id="col-info"`)).toBeGreaterThan(indexHTML.indexOf(`</div>`, indexHTML.indexOf(`id="board-shell"`)));
  });
});

describe("charts", () => {
  test("chart tokens and classes stay inside linen and pine", () => {
    const root = rules.get(":root")!;
    for (const [hue, token] of [["pine", "--pine"], ["fjord", "--fjord"], ["tide", "--tide"]]) {
      expect(root.get(`--chart-${hue}-1`)).toBe(`var(${token})`);
      expect(root.get(`--chart-${hue}-2`)).toBe(`color-mix(in oklch, var(${token}) 78%, var(--card))`);
      expect(root.get(`--chart-${hue}-3`)).toBe(`color-mix(in oklch, var(${token}) 58%, var(--card))`);
      expect(root.get(`--chart-${hue}-4`)).toBe(`color-mix(in oklch, var(${token}) 42%, var(--card))`);
    }
    expect(decl(".chart", "background")).toBe("var(--card)");
    expect(decl(".chart", "margin")).toBe("0 0 48px");
    expect(decl(".chart", "border")).toBe("0");
    expect(decl(".chart", "box-shadow")).toBe("none");
    expect(decl(".chart-title", "font-size")).toBe("15px");
    expect(decl(".chart-title", "font-weight")).toBe("600");
    expect(decl(".chart-title", "color")).toBe("var(--ink)");
    expect(decl(".chart-subtitle", "font-size")).toBe("12px");
    expect(decl(".chart-subtitle", "color")).toBe("var(--muted)");
    expect(decl(".chart-plot", "display")).toBe("block");
    expect(decl(".chart-plot", "width")).toBe("100%");
    expect(decl(".chart-plot", "outline")).toBe("none");
    expect(decl(".chart-plot:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".chart-grid", "stroke")).toBe("var(--hairline)");
    expect(decl(".chart-grid", "stroke-width")).toBe("1");
    expect(decl(".chart-baseline", "stroke")).toBe("var(--ink)");
    expect(decl(".chart-baseline", "stroke-opacity")).toBe(".4");
    expect(decl(".chart-label", "font-size")).toBe("11px");
    expect(decl(".chart-label", "fill")).toBe("var(--muted)");
    expect(decl(".chart-label", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".chart-direct-label", "font-weight")).toBe("500");
    expect(decl(".chart-tooltip", "background")).toBe("var(--card)");
    expect(decl(".chart-tooltip", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl(".chart-tooltip", "border-radius")).toBe("8px");
    expect(decl(".chart-tooltip", "font-size")).toBe("12px");
    expect(decl(".chart-tooltip", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".chart-tooltip", "padding")).toBe("8px 10px");
    expect(decl(".chart-crosshair", "stroke")).toBe("var(--ink)");
    expect(decl(".chart-crosshair", "stroke-opacity")).toBe(".25");
    expect(decl(".chart-marker", "stroke")).toBe("var(--pine)");
    expect(decl(".chart-marker", "stroke-opacity")).toBe(".5");
    expect(decl(".chart-marker .chart-marker-label", "display")).toBe("none");
    expect(decl(".chart-marker.shown .chart-marker-label", "display")).toBe("block");
    expect(decl(".chart-marker:hover .chart-marker-label", "display")).toBe("block");
    expect(decl(".chart-marker:focus-visible .chart-marker-label", "display")).toBe("block");
    expect(decl(".chart-legend", "display")).toBe("flex");
    expect(decl(".chart-legend", "font-size")).toBe("11px");
    expect(decl(".chart-legend", "color")).toBe("var(--muted)");
    expect(decl(".chart-swatch", "width")).toBe("8px");
    expect(decl(".chart-swatch", "height")).toBe("8px");
    expect(decl(".chart-range", "display")).toBe("inline-flex");
    expect(decl(".chart-range-option", "color")).toBe("var(--muted)");
    expect(decl(".chart-range-option.active", "color")).toBe("var(--ink)");
    expect(decl(".chart-range-option.active", "font-weight")).toBe("600");
    expect(decl(".chart-range-option.active", "border-bottom")).toBe("2px solid var(--pine)");
    expect(decl(".headline", "display")).toBe("grid");
    expect(decl(".headline-label", "font-size")).toBe("11px");
    expect(decl(".headline-label", "color")).toBe("var(--muted)");
    expect(decl(".headline-value", "font-size")).toBe("32px");
    expect(decl(".headline-value", "font-weight")).toBe("500");
    expect(decl(".headline-value", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".headline-spark", "height")).toBe("24px");
    expect(decl(".headline-delta", "font-size")).toBe("12px");
    expect(decl(".headline-delta.better", "color")).toBe("var(--moss)");
    expect(decl(".headline-delta.worse", "color")).toBe("var(--rust)");
    expect(decl(".headline-delta.better", "background")).toBeUndefined();
    expect(decl(".headline-delta.worse", "background")).toBeUndefined();
    expect(decl(".chart-empty", "font-size")).toBe("12px");
    expect(decl(".chart-empty", "color")).toBe("var(--faint)");
    expect(decl(".chart-table", "font-variant-numeric")).toBe("tabular-nums");
    expect(decl(".report-section", "margin")).toBe("0 0 48px");
    expect(decl(".report-section:last-child", "margin-bottom")).toBe("0");
    expect(decl(".report-section-label", "font-size")).toBe("12px");
    expect(decl(".report-section-label", "color")).toBe("var(--muted)");
    expect(decl(".report-section > .chart-range", "margin-bottom")).toBe("var(--space-3)");
    expect(decl(".report-chart", "background")).toBe("var(--card)");
    expect(decl(".report-chart", "margin")).toBe("0 0 48px");
    expect(decl(".report-chart:last-child", "margin-bottom")).toBe("0");
    expect(decl(".report-chart .chart", "margin-bottom")).toBe("0");
    expect(decl(".report-cycle-figures", "display")).toBe("grid");
    expect(decl(".report-cycle-figures", "grid-template-columns")).toBe("repeat(3, minmax(0, 1fr))");
    expect(decl(".report-cycle-figures", "gap")).toBe("var(--space-4)");
    expect(decl(".report-retries-main", "display")).toBe("grid");
    expect(decl(".report-retries-main", "grid-template-columns")).toBe("minmax(0, 1fr) 220px");
    expect(decl(".report-retries-main", "gap")).toBe("var(--space-4)");
    expect(decl(".chart-cause-label", "font-size")).toBe("12px");
    expect(decl(".chart-cause-label", "color")).toBe("var(--muted)");
    expect(decl(".report-retries-idle", "color")).toBe("var(--muted)");
    expect(decl(".chart-table-details", "margin-top")).toBe("var(--space-2)");
    expect(decl(".chart-table-details", "font-size")).toBe("12px");
    expect(decl(".chart-table-details", "color")).toBe("var(--muted)");
    expect(decl(".chart-table-details summary", "cursor")).toBe("pointer");
    expect(decl(".chart-table-details[open] summary", "margin-bottom")).toBe("var(--space-2)");
    expect(decl(".chart-bar", "stroke")).toBe("none");
    expect(decl(".chart-bar-compare", "fill-opacity")).toBe(".35");
    expect(decl(".chart-scatter[data-card]", "cursor")).toBe("pointer");
    expect(decl(".chart-scatter:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
    expect(withoutRoot(raw).match(/\bhsla?\(/g)).toBeNull();
  });

  test("flow hover dims other ribbons to 25% using palette tokens", () => {
    expect(decl(".flow:hover .flow-ribbon", "opacity")).toBe(".25");
    expect(decl(".flow:hover .flow-rework", "opacity")).toBe(".25");
    expect(decl(".flow .flow-ribbon:hover", "opacity")).toBe("1");
    expect(decl(".flow .flow-rework:hover", "opacity")).toBe("1");
    expect(decl(".flow-rework", "stroke")).toBe("var(--rust)");
    expect(decl(".flow-node-well", "fill")).toBe("var(--well)");
    expect(decl(".flow-delta.moss", "fill")).toBe("var(--moss)");
    expect(decl(".flow-delta.rust", "fill")).toBe("var(--rust)");
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
  });
});

describe("burn-up editor and table", () => {
  test("the selection editor, warnings and table use chart tokens", () => {
    expect(decl(".burnup", "display")).toBe("flex");
    expect(decl(".burnup", "flex-direction")).toBe("column");
    expect(decl(".burnup-controls", "display")).toBe("flex");
    expect(decl(".burnup-controls", "justify-content")).toBe("space-between");
    expect(decl(".burnup-editor", "display")).toBe("flex");
    expect(decl(".burnup-field", "flex-direction")).toBe("column");
    expect(decl(".burnup-field", "color")).toBe("var(--muted)");
    expect(decl(".burnup-field input", "background")).toBe("var(--card)");
    expect(decl(".burnup-field input", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".burnup-field input", "border-radius")).toBe("var(--r-ctl)");
    expect(decl(".burnup-field input:focus-visible", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".burnup-matches", "list-style")).toBe("none");
    expect(decl(".burnup-matches code", "font-family")).toBe("ui-monospace, SFMono-Regular, Menlo, monospace");
    expect(decl(".burnup-warn", "color")).toBe("var(--rust)");
    expect(decl(".burnup-table", "font-variant-numeric")).toBe("tabular-nums");
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
  });
});

describe("report grid and editorial breakpoints", () => {
  test("report layout uses equal headline tiles and the 720 and 960 breakpoints", () => {
    expect(decl(".report-headline", "display")).toBe("grid");
    expect(decl(".report-headline", "grid-template-columns")).toBe("repeat(4, minmax(0, 1fr))");
    expect(decl(".report-headline", "gap")).toBe("var(--space-4)");
    expect(decl(".report-grid-2", "display")).toBe("grid");
    expect(decl(".report-grid-2", "grid-template-columns")).toBe("repeat(2, minmax(0, 1fr))");
    expect(decl(".report-grid-2", "gap")).toBe("var(--space-4)");
    expect(decl(".report-grid-2 > *", "min-width")).toBe("0");
    expect(decl(".report-flow", "grid-column")).toBe("1 / -1");
    expect(decl(".report-section-label-row", "display")).toBe("flex");
    expect(decl(".report-section-label-row", "align-items")).toBe("baseline");
    expect(css).not.toContain(".report-section-head");
    expect(css).not.toContain(".report-section-title");
    expect(css).not.toContain(".report-section-meta");
    expect(css).not.toContain(".report-cycle-columns");
    expect(decl(".headline-label", "font-size")).toBe("11px");
    expect(decl(".headline-label", "color")).toBe("var(--muted)");
    expect(decl(".headline-value", "font-size")).toBe("32px");

    const narrow = parseCSS(atRule(raw, "@media (max-width: 960px)"));
    expect(narrow.get(".report-page .report-grid-2")?.get("grid-template-columns")).toBe("minmax(0, 1fr)");
    expect(narrow.get(".report-page .report-retries-main")?.get("grid-template-columns")).toBe("minmax(0, 1fr)");
    const phone = parseCSS(atRule(raw, "@media (max-width: 720px)"));
    expect(phone.get(".report-page .report-headline")?.get("grid-template-columns")).toBe("repeat(2, minmax(0, 1fr))");
    expect(atRule(raw, "@media (max-width: 720px)")).not.toContain(".report-grid-2");
  });

  test("focused chart rows use the pine outline", () => {
    expect(decl(".chart-hrow.focus", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".chart-hrow.focus", "outline-offset")).toBe("2px");
    expect(decl(".chart-hrow.focus .chart-bar", "stroke")).toBe("var(--pine)");
    expect(decl(".chart-hrow.focus .chart-bar", "stroke-width")).toBe("2px");
    expect(decl(".chart-series.selected", "outline")).toBe("2px solid var(--pine)");
    expect(decl(".chart-series.selected", "outline-offset")).toBe("2px");
    expect(decl(".chart-series.selected .chart-line:not(.chart-line-compare)", "stroke")).toBe("var(--pine)");
    expect(decl(".chart-series.selected .chart-line:not(.chart-line-compare)", "stroke-width")).toBe("2");
    expect(css).not.toContain(".report-retries-chart.focus");
    expect(css).not.toContain(".report-cycle-column.focus");
  });
});

describe("restart overlay", () => {
  test("the restart overlay is a fixed full-screen token-only sheet that hides when [hidden]", () => {
    expect(decl("#restart-overlay", "position")).toBe("fixed");
    expect(decl("#restart-overlay", "inset")).toBe("0");
    expect(decl("#restart-overlay", "z-index")).toBe("60");
    expect(decl("#restart-overlay", "display")).toBe("flex");
    expect(decl("#restart-overlay", "align-items")).toBe("center");
    expect(decl("#restart-overlay", "justify-content")).toBe("center");
    expect(decl("#restart-overlay", "background")).toBe("var(--scrim)");
    expect(decl("#restart-overlay[hidden]", "display")).toBe("none");
    expect(decl(".restart-sheet", "background")).toBe("var(--card)");
    expect(decl(".restart-sheet", "color")).toBe("var(--ink)");
    expect(decl(".restart-sheet", "border")).toBe("1px solid var(--hairline)");
    expect(decl(".restart-sheet", "border-radius")).toBe("var(--r-col)");
    expect(decl(".restart-sheet", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl(".restart-sheet", "padding")).toBe("var(--space-4)");
    expect(decl(".restart-sheet p", "color")).toBe("var(--muted)");
    expect(decl(".restart-log code", "color")).toBe("var(--ink)");
    expect(decl("#restart-reload", "background")).toBe("var(--pine)");
    expect(decl("#restart-reload", "color")).toBe("var(--card)");
    expect(decl("#restart-reload", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("#restart-reload[hidden]", "display")).toBe("none");
    expect(indexHTML).toContain(
      `<div id="restart-overlay" class="restart-overlay" role="alertdialog" aria-modal="true" aria-labelledby="restart-title" hidden>`,
    );
    expect(indexHTML).toContain(`id="restart-title"`);
    expect(indexHTML).toContain(`id="restart-detail"`);
    expect(indexHTML).toContain(`id="restart-log"`);
    expect(indexHTML).toContain(`id="restart-reload"`);
  });
});

describe("card progress popover", () => {
  test("card progress overlay is fixed, clickable and scrollable in linen-and-pine tokens", () => {
    expect(decl("#card-progress", "position")).toBe("fixed");
    expect(decl("#card-progress", "z-index")).toBe("20");
    expect(decl("#card-progress", "width")).toBe("min(360px, calc(100vw - 32px))");
    expect(decl("#card-progress", "max-height")).toBe("calc(100vh - 32px)");
    expect(decl("#card-progress", "display")).toBe("flex");
    expect(decl("#card-progress", "flex-direction")).toBe("column");
    expect(decl("#card-progress", "overflow")).toBe("hidden");
    expect(decl("#card-progress", "gap")).toBe("var(--space-2)");
    expect(decl("#card-progress", "background")).toBe("var(--card)");
    expect(decl("#card-progress", "border")).toBe("1px solid var(--hairline)");
    expect(decl("#card-progress", "border-radius")).toBe("var(--r-ctl)");
    expect(decl("#card-progress", "box-shadow")).toBe("var(--shadow-overlay)");
    expect(decl("#card-progress", "color")).toBe("var(--ink)");
    expect(decl("#card-progress", "font-size")).toBe("12px");
    expect(decl("#card-progress", "padding")).toBe("var(--space-3)");
    expect(decl("#card-progress", "pointer-events")).toBe("auto");
    expect(decl("#card-progress", "animation")).toBeUndefined();
    expect(decl("#card-progress", "transition")).toBeUndefined();
    expect(decl("#card-progress .card-progress-body", "flex")).toBe("1 1 auto");
    expect(decl("#card-progress .card-progress-body", "min-height")).toBe("0");
    expect(decl("#card-progress .card-progress-body", "overflow-y")).toBe("auto");
    expect(decl("#card-progress .card-progress-body", "scrollbar-gutter")).toBe("stable");
    expect(decl("#card-progress .card-progress-body", "scrollbar-width")).toBe("thin");
    expect(decl("#card-progress .card-progress-body", "scrollbar-color")).toBe("var(--muted) transparent");
    expect(decl("#card-progress .card-progress-body", "display")).toBe("flex");
    expect(decl("#card-progress .card-progress-body", "flex-direction")).toBe("column");
    expect(decl("#card-progress .card-progress-body", "gap")).toBe("var(--space-2)");
    expect(css).not.toContain("#card-progress a");
  });

  test("info buttons show an open state and the card progress dialog sits after the seat detail", () => {
    expect(decl(`.cinfo[aria-expanded="true"]`, "color")).toBe("var(--ink)");
    expect(indexHTML).toContain(
      `<div id="card-progress" class="card-progress" role="dialog" aria-label="Card progress" hidden></div>`,
    );
    expect(indexHTML.indexOf('id="card-progress"')).toBeGreaterThan(indexHTML.indexOf('id="seat-detail"'));
    expect(indexHTML.indexOf('id="card-progress"')).toBeLessThan(indexHTML.indexOf('id="restart-overlay"'));
    expect(indexHTML.indexOf('id="card-progress"')).toBeGreaterThan(
      indexHTML.indexOf("</div>", indexHTML.indexOf('id="board-shell"')),
    );
    expect(indexHTML.indexOf('id="card-progress"')).toBeGreaterThan(indexHTML.indexOf("</aside>"));
  });
});

describe("documented board sizing", () => {
  test("ui-ux.md documents navigator size from the laid-out zoomed board", () => {
    const doc = readFileSync(new URL("../../docs/ui-ux.md", import.meta.url), "utf8").replace(/\s+/g, " ");
    expect(doc).toContain("laid-out zoomed canvas");
    expect(doc).toContain("#board-canvas");
    expect(doc).toContain("--board-zoom");
    expect(doc).toContain("scrollWidth");
    expect(doc).toContain("scrollHeight");
    expect(doc).toContain("#board-sizer");
    expect(doc).toContain("navigator");
    expect(doc).toContain("threads");
  });

  test("codebase map and technical design name the laid-out board measurement", () => {
    const map = readFileSync(new URL("../../docs/codebase-map.md", import.meta.url), "utf8");
    const design = readFileSync(new URL("../../docs/technical-design.md", import.meta.url), "utf8");
    expect(map).toContain("laidOutContent");
    expect(map).toContain("#board-sizer");
    expect(design).toContain("laidOutContent");
    expect(design).toContain("#board-sizer");
  });
});
