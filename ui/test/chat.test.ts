import { describe, expect, test } from "bun:test";
import {
  composerMode,
  draftKey,
  historyPush,
  historyRecall,
  loadDraft,
  messageBody,
  parseSlash,
  saveDraft,
  slashCompletions,
  unreadCue,
  chatEntryHTML,
  truncatedRow,
} from "../src/chat";

describe("draftKey, loadDraft, saveDraft", () => {
  test("generates draftKey per project and board", () => {
    expect(draftKey("acme/tools", "build")).toBe("harness:draft:acme/tools:build");
    expect(draftKey("acme/tools", "team/review")).toBe("harness:draft:acme/tools:team/review");
    expect(draftKey("")).toBe("harness:draft::");
    expect(draftKey("acme/tools", "")).toBe("harness:draft:acme/tools:");
  });

  test("loadDraft and saveDraft isolate drafts per board", () => {
    const store: Record<string, string> = {};
    const fakeStorage = {
      getItem: (k: string) => store[k] ?? null,
      setItem: (k: string, v: string) => {
        store[k] = v;
      },
      removeItem: (k: string) => {
        delete store[k];
      },
    };

    expect(loadDraft("acme/tools", "build", fakeStorage as any)).toBe("");
    saveDraft("acme/tools", "build", "my draft text", fakeStorage as any);
    expect(loadDraft("acme/tools", "build", fakeStorage as any)).toBe("my draft text");
    expect(loadDraft("acme/tools", "review", fakeStorage as any)).toBe("");
    saveDraft("acme/tools", "review", "review draft", fakeStorage as any);
    expect(loadDraft("acme/tools", "build", fakeStorage as any)).toBe("my draft text");
    expect(store).toEqual({
      "harness:draft:acme/tools:build": "my draft text",
      "harness:draft:acme/tools:review": "review draft",
    });

    saveDraft("acme/tools", "build", "", fakeStorage as any);
    expect(loadDraft("acme/tools", "build", fakeStorage as any)).toBe("");
    expect(loadDraft("acme/tools", "review", fakeStorage as any)).toBe("review draft");
  });

  test("loadDraft and saveDraft handle storage errors and empty project or board safely", () => {
    const throwStorage = {
      getItem: () => {
        throw new Error("storage failed");
      },
      setItem: () => {
        throw new Error("quota exceeded");
      },
      removeItem: () => {
        throw new Error("failed");
      },
    };
    expect(loadDraft("p", "b", throwStorage as any)).toBe("");
    expect(() => saveDraft("p", "b", "text", throwStorage as any)).not.toThrow();

    expect(loadDraft("", "b", null as any)).toBe("");
    expect(() => saveDraft("", "b", "text", null as any)).not.toThrow();
    expect(loadDraft("p", "", null as any)).toBe("");
    expect(() => saveDraft("p", "", "text", null as any)).not.toThrow();
    expect(loadDraft("p", "", throwStorage as any)).toBe("");
    expect(() => saveDraft("", "b", "text", throwStorage as any)).not.toThrow();
    expect(() => saveDraft("p", "", "text", throwStorage as any)).not.toThrow();
    expect(loadDraft("", "", throwStorage as any)).toBe("");
  });
});

describe("parseSlash", () => {
  test("returns null for non-slash or non-string inputs", () => {
    expect(parseSlash("")).toBeNull();
    expect(parseSlash(null as any)).toBeNull();
    expect(parseSlash("hello world")).toBeNull();
  });

  test("parses /new, /compact, /reset, /model with and without arguments", () => {
    expect(parseSlash("/new")).toEqual({ command: "new", arg: null });
    expect(parseSlash("/compact")).toEqual({ command: "compact", arg: null });
    expect(parseSlash("/reset main")).toEqual({ command: "reset", arg: "main" });
    expect(parseSlash("/model reasoning")).toEqual({ command: "model", arg: "reasoning" });
  });

  test("returns unknown for unrecognised slash commands", () => {
    expect(parseSlash("/foo bar")).toEqual({ unknown: "foo" });
  });
});

describe("slashCompletions", () => {
  test("returns empty list for non-slash inputs", () => {
    expect(slashCompletions("hello")).toEqual([]);
    expect(slashCompletions(null as any)).toEqual([]);
  });

  test("returns all top-level commands when query is just /", () => {
    const res = slashCompletions("/");
    expect(res.map((c) => c.name)).toEqual(["/new", "/reset", "/model", "/compact"]);
  });

  test("filters top-level commands by prefix", () => {
    const res = slashCompletions("/re");
    expect(res.map((c) => c.name)).toEqual(["/reset"]);
  });

  test("suggests models when completing /model", () => {
    const models = ["fast", "reasoning", "flash"];
    const res = slashCompletions("/model ", models);
    expect(res.map((c) => c.name)).toEqual(["/model fast", "/model reasoning", "/model flash"]);

    const filtered = slashCompletions("/model f", models);
    expect(filtered.map((c) => c.name)).toEqual(["/model fast", "/model flash"]);
  });
});

describe("composerMode", () => {
  test("returns send mode when idle", () => {
    expect(composerMode(false)).toEqual({ primary: "send", secondary: null });
  });

  test("returns stop and steer when busy", () => {
    expect(composerMode(true)).toEqual({ primary: "stop", secondary: "steer" });
  });
});

describe("messageBody", () => {
  test("constructs basic prompt message body", () => {
    expect(messageBody("hello")).toEqual({ text: "hello" });
  });

  test("adds mode when supplied", () => {
    expect(messageBody("hello", { mode: "steer" })).toEqual({ text: "hello", mode: "steer" });
  });

  test("adds context when card or file is supplied", () => {
    expect(messageBody("hello", { context: { card: "81b3" } })).toEqual({
      text: "hello",
      context: { card: "81b3" },
    });
    expect(messageBody("hello", { context: { file: "src/main.js" } })).toEqual({
      text: "hello",
      context: { file: "src/main.js" },
    });
    expect(messageBody("hello", { context: { card: "81b3", file: "src/main.js" } })).toEqual({
      text: "hello",
      context: { card: "81b3", file: "src/main.js" },
    });
    expect(messageBody("hello", { context: {} })).toEqual({ text: "hello" });
  });
});

describe("historyPush and historyRecall", () => {
  test("historyPush appends non-empty text, avoids immediate duplicates, and honours limit", () => {
    let list: string[] = [];
    list = historyPush(list, "");
    expect(list).toEqual([]);
    list = historyPush(list, "   ");
    expect(list).toEqual([]);
    list = historyPush(list, null as any);
    expect(list).toEqual([]);

    list = historyPush(list, "one");
    expect(list).toEqual(["one"]);
    list = historyPush(list, "one");
    expect(list).toEqual(["one"]);

    list = historyPush(list, "two");
    expect(list).toEqual(["one", "two"]);

    list = historyPush(list, "three", 2);
    expect(list).toEqual(["two", "three"]);
  });

  test("historyRecall recalls text at clamped cursor position", () => {
    expect(historyRecall([], 0)).toEqual({ text: "", cursor: -1 });

    const list = ["first", "second", "third"];
    expect(historyRecall(list, 0)).toEqual({ text: "first", cursor: 0 });
    expect(historyRecall(list, 2)).toEqual({ text: "third", cursor: 2 });
    expect(historyRecall(list, -5)).toEqual({ text: "first", cursor: 0 });
    expect(historyRecall(list, 10)).toEqual({ text: "third", cursor: 2 });
  });
});

describe("unreadCue", () => {
  test("returns working, replied, or null according to flags", () => {
    expect(unreadCue({ working: true, replied: false })).toBe("working");
    expect(unreadCue({ working: true, replied: true })).toBe("working");
    expect(unreadCue({ working: false, replied: true })).toBe("replied");
    expect(unreadCue({ working: false, replied: false })).toBeNull();
    expect(unreadCue()).toBeNull();
  });
});

describe("chatEntryHTML and truncatedRow", () => {
  test("returns empty string for null, undefined, or missing kind", () => {
    expect(chatEntryHTML(null)).toBe("");
    expect(chatEntryHTML(undefined)).toBe("");
    expect(chatEntryHTML({} as any)).toBe("");
  });

  test("renders user entry as bubble with escaped text", () => {
    const html = chatEntryHTML({ kind: "user", text: "hello <world>\nsecond line" });
    expect(html).toBe(
      '<div class="entry chat-user"><div class="chat-bubble prose">hello &lt;world&gt;<br>second line</div></div>'
    );
  });

  test("renders user entry with empty or null text safely", () => {
    const html = chatEntryHTML({ kind: "user" } as any);
    expect(html).toBe('<div class="entry chat-user"><div class="chat-bubble prose"></div></div>');
  });

  test("delegates other kinds to entryHTML", () => {
    const textHtml = chatEntryHTML({ kind: "text", text: "Assistant response" });
    expect(textHtml).toContain('class="entry text"');
    expect(textHtml).toContain("Assistant response");

    const toolHtml = chatEntryHTML({
      kind: "tool",
      name: "bash",
      args: { command: "echo hi" },
    });
    expect(toolHtml).toContain('class="entry tool');
    expect(toolHtml).toContain("echo hi");

    const thoughtHtml = chatEntryHTML({ kind: "thinking", text: "**plan** the \`work\`" });
    expect(thoughtHtml).toContain("thought-body prose");
    expect(thoughtHtml).toContain("<strong>plan</strong>");
    expect(thoughtHtml).toContain("<code>work</code>");

    const exitHtml = chatEntryHTML({
      kind: "tool",
      name: "bash",
      args: { command: "grep nope" },
      ended_at: "2026-12-24T04:02:00Z",
      result: "no match\n\nCommand exited with code 1",
      error: true,
    });
    expect(exitHtml).toContain("tool-state exit");
    expect(exitHtml).toContain("exit 1");
  });

  test("renders user entry with mention chips resolved against cardIndex", () => {
    const cardIndex = new Map([
      ["386573dd-1111-2222-3333-444455556666", { title: "Fix bug", position: "build / doing", closed: false }],
    ]);
    const html = chatEntryHTML(
      {
        kind: "user",
        text: "Please see @card 386573dd and @file ui/src/chat.js thanks",
      },
      { cardIndex } as any,
    );
    expect(html).toContain('class="mention-chip card"');
    expect(html).toContain('href="#card/386573dd-1111-2222-3333-444455556666"');
    expect(html).toContain("Fix bug");
    expect(html).toContain('class="mention-chip file"');
    expect(html).toContain("ui/src/chat.js");
  });

  test("linkifies card IDs in assistant text and renders tool card link for harness commands", () => {
    const cardIndex = new Map([
      ["386573dd-1111-2222-3333-444455556666", { title: "Fix bug", position: "build / doing", closed: false }],
    ]);
    const textHtml = chatEntryHTML(
      { kind: "text", text: "Look at card 386573dd" },
      { cardIndex } as any,
    );
    expect(textHtml).toContain('<a href="#card/386573dd-1111-2222-3333-444455556666">386573dd</a>');

    const toolHtml = chatEntryHTML(
      {
        kind: "tool",
        name: "bash",
        args: { command: "harness move 386573dd" },
      },
      { cardIndex } as any,
    );
    expect(toolHtml).toContain('class="tool-card-link"');
    expect(toolHtml).toContain('href="#card/386573dd-1111-2222-3333-444455556666"');
    expect(toolHtml).toContain("386573dd");
  });

  test("forwards showGutter to transcript entry rows", () => {
    const entry = { at: "2026-12-21T19:47:46Z", kind: "text", text: "answer" };
    expect(chatEntryHTML(entry)).toContain('class="gutter"');
    const html = chatEntryHTML(entry, { showGutter: false } as any);
    expect(html).not.toContain('class="gutter"');
    expect(html).toContain("answer");
  });

  test("truncatedRow renders quiet notice", () => {
    const row = truncatedRow();
    expect(row).toBe(
      '<div class="entry chat-truncated"><span class="chat-truncated-notice">Earlier messages not shown</span></div>'
    );
  });

  test("chatEntryHTML renders a truncated tool result without a replay notice", () => {
    const html = chatEntryHTML({
      at: "2026-12-24T04:00:00Z",
      kind: "tool",
      call_id: "capped-call",
      name: "bash",
      args: { command: "cat big.log" },
      started_at: "2026-12-24T04:00:00Z",
      ended_at: "2026-12-24T04:00:01Z",
      result: "capped output",
      truncated: true,
      error: false,
    });
    expect(html).toContain("tool-result");
    expect(html).toContain("Result truncated.");
    expect(html).toContain("capped output");
    expect(html).not.toContain("chat-truncated");
    expect(html).not.toContain("Earlier messages not shown");
  });
});

