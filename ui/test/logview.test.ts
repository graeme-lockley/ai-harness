import { describe, expect, test } from "bun:test";
import {
  LOG_VIEW_KEY,
  loadLogView,
  logViewBodyHTML,
  logViewToggleHTML,
  normalizeLogView,
  saveLogView,
} from "../src/logview";

describe("Log view persistence", () => {
  test("normalizes only summary and timeline, defaulting everything else to timeline", () => {
    expect(LOG_VIEW_KEY).toBe("harness:log-view");
    expect(normalizeLogView("summary")).toBe("summary");
    expect(normalizeLogView("timeline")).toBe("timeline");
    expect(normalizeLogView(undefined)).toBe("timeline");
    expect(normalizeLogView(null)).toBe("timeline");
    expect(normalizeLogView("SUMMARY")).toBe("timeline");
    expect(normalizeLogView(42)).toBe("timeline");
    expect(normalizeLogView({})).toBe("timeline");
  });

  test("loads stored summary and defaults on missing, invalid, absent or throwing storage", () => {
    const store: Record<string, string> = {};
    const fakeStorage = {
      getItem: (key: string) => (key in store ? store[key] : null),
      setItem: (key: string, value: string) => {
        store[key] = value;
      },
    };
    expect(loadLogView()).toBe("timeline");
    expect(loadLogView(fakeStorage as any)).toBe("timeline");
    store[LOG_VIEW_KEY] = "summary";
    expect(loadLogView(fakeStorage as any)).toBe("summary");
    store[LOG_VIEW_KEY] = "bogus";
    expect(loadLogView(fakeStorage as any)).toBe("timeline");
    const throwing = {
      getItem: () => {
        throw new Error("denied");
      },
    };
    expect(loadLogView(throwing as any)).toBe("timeline");
    expect(loadLogView(null as any)).toBe("timeline");
  });

  test("saves the normalized view word and swallows storage errors", () => {
    const store: Record<string, string> = {};
    const fakeStorage = {
      setItem: (key: string, value: string) => {
        store[key] = value;
      },
    };
    saveLogView("summary", fakeStorage as any);
    expect(store[LOG_VIEW_KEY]).toBe("summary");
    saveLogView("bogus", fakeStorage as any);
    expect(store[LOG_VIEW_KEY]).toBe("timeline");
    saveLogView("summary", null as any);
    expect(store[LOG_VIEW_KEY]).toBe("timeline");
    const throwing = {
      setItem: () => {
        throw new Error("quota");
      },
    };
    expect(() => saveLogView("summary", throwing as any)).not.toThrow();
  });
});

describe("logViewToggleHTML", () => {
  test("returns nothing unless the log format is transcript", () => {
    expect(logViewToggleHTML("summary", "text")).toBe("");
    expect(logViewToggleHTML("summary", "")).toBe("");
    expect(logViewToggleHTML("summary", undefined)).toBe("");
    expect(logViewToggleHTML("summary", "raw")).toBe("");
  });

  test("renders both buttons with the pressed state for the selected view", () => {
    const timeline = logViewToggleHTML("timeline", "transcript");
    expect(timeline).toContain('data-log-view="summary" aria-pressed="false">Summary</button>');
    expect(timeline).toContain('data-log-view="timeline" aria-pressed="true">Timeline</button>');
    expect(timeline).toContain('class="log-view-btn active" type="button" data-log-view="timeline"');
    const summary = logViewToggleHTML("summary", "transcript");
    expect(summary).toContain('data-log-view="summary" aria-pressed="true">Summary</button>');
    expect(summary).toContain('data-log-view="timeline" aria-pressed="false">Timeline</button>');
    expect(summary).toContain('class="log-view-btn active" type="button" data-log-view="summary"');
    const invalid = logViewToggleHTML("bogus", "transcript");
    expect(invalid).toContain('data-log-view="timeline" aria-pressed="true"');
  });
});

describe("logViewBodyHTML", () => {
  const entries = [
    { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "plan the work" },
    {
      at: "2026-12-24T04:00:02Z",
      kind: "tool",
      name: "read",
      args: { path: "a.ts" },
      started_at: "2026-12-24T04:00:02Z",
      ended_at: "2026-12-24T04:00:03Z",
      result: "ok",
      error: false,
    },
    { at: "2026-12-24T04:00:04Z", kind: "text", text: "## Answer" },
    { at: "2026-12-24T04:02:00Z", kind: "settled" },
  ];
  const run = {
    model: "pi",
    started_at: "2026-12-24T04:00:00Z",
    ended_at: "2026-12-24T04:02:00Z",
    outcome: "ok",
  };

  test("dispatches Timeline to transcript rows with gutters and forwards filters", () => {
    const html = logViewBodyHTML("timeline", entries, run, { runStartedAt: run.started_at });
    expect(html).toContain('class="entry thinking"');
    expect(html).toContain('class="gutter"');
    expect(html).toContain("plan the work");
    expect(html).toContain("Answer");
    expect(html).not.toContain("turn-head");
    const hidden = logViewBodyHTML("timeline", entries, run, { showThinking: false });
    expect(hidden).not.toContain("plan the work");
    const invalid = logViewBodyHTML("bogus", entries, run);
    expect(invalid).toContain('class="entry thinking"');
  });

  test("dispatches Summary to one answer-only turn for ended and live runs", () => {
    const ended = logViewBodyHTML("summary", entries, run, { showThinking: true });
    expect(ended).toContain('class="entry turn"');
    expect(ended).not.toContain("chat-user");
    expect(ended).toContain('<span class="turn-model">pi</span>');
    expect(ended).toContain('<span class="turn-outcome">ok</span>');
    expect(ended).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0">');
    expect(ended).toContain("<h2>Answer</h2>");
    expect(ended).not.toContain("answer-copy");
    expect(ended).not.toContain('class="gutter"');

    const liveEntries = [
      { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "thinking" },
      { at: "2026-12-24T04:00:02Z", kind: "text", text: "streaming" },
    ];
    const live = logViewBodyHTML(
      "summary",
      liveEntries,
      { model: "pi", started_at: "2026-12-24T04:00:00Z" },
      { now: Date.parse("2026-12-24T04:00:45Z") },
    );
    expect(live).toContain('class="entry turn live"');
    expect(live).toContain('<details class="turn-live-steps" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0" open>');
    expect(live).toContain('<span class="turn-live-activity">Thinking</span>');
    expect(live).toContain('<span class="turn-live-elapsed">45s</span>');
    expect(live).toContain('class="turn-answer streaming"');
    expect(live).not.toContain("data-stop-session");
  });

  test("handles undefined entries, run and opts safely in both views", () => {
    expect(logViewBodyHTML("timeline", undefined as any, undefined as any, undefined as any)).toBe("");
    expect(logViewBodyHTML("timeline", entries, run, null as any)).toContain("plan the work");
    const summary = logViewBodyHTML("summary", undefined as any, undefined as any, undefined as any);
    expect(summary).toContain('<span class="turn-mark">π</span>');
    expect(summary).not.toContain("turn-work");
    expect(summary).not.toContain("turn-answer");
  });
});
