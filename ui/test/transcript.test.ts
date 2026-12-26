import { describe, expect, test } from "bun:test";
import {
  entryKeys,
  toolExit,
  durationText,
  entryHTML,
  exitCodeText,
  gutterLabel,
  keyArg,
  logBodyClass,
  nearBottom,
  relPath,
  replayMarker,
  isReplayMarker,
  replyTurnHTML,
  toolVerb,
  THOUGHT_CHARS,
  THOUGHT_LINES,
  thoughtLong,
  toolIcon,
  transcriptHTML,
} from "../src/transcript";

const START = "2026-12-21T19:47:46Z";
const opts = { runStartedAt: START, showThinking: true, showToolResults: true };

describe("toolIcon", () => {
  test("maps known tool names and falls back to the terminal glyph", () => {
    expect(toolIcon("bash")).toContain("lucide-terminal");
    expect(toolIcon("read")).toContain("lucide-log-in");
    expect(toolIcon("write_file")).toContain("lucide-send");
    expect(toolIcon("web_fetch")).toContain("lucide-link");
    expect(toolIcon("something-new")).toContain("lucide-terminal");
    expect(toolIcon(undefined)).toContain("lucide-terminal");
  });
});

describe("toolVerb", () => {
  test("labels known tool families with verbs and falls back to the raw name or tool", () => {
    expect(toolVerb("read")).toBe("Read");
    expect(toolVerb("read_file")).toBe("Read");
    expect(toolVerb("edit")).toBe("Edited");
    expect(toolVerb("edit_file")).toBe("Edited");
    expect(toolVerb("write")).toBe("Wrote");
    expect(toolVerb("write_file")).toBe("Wrote");
    expect(toolVerb("grep")).toBe("Searched");
    expect(toolVerb("find")).toBe("Searched");
    expect(toolVerb("search")).toBe("Searched");
    expect(toolVerb("bash")).toBe("Ran");
    expect(toolVerb("shell")).toBe("Ran");
    expect(toolVerb("command")).toBe("Ran");
    expect(toolVerb("terminal")).toBe("Ran");
    expect(toolVerb("BASH")).toBe("Ran");
    expect(toolVerb("something-new")).toBe("something-new");
    expect(toolVerb(null)).toBe("tool");
    expect(toolVerb("")).toBe("tool");
    expect(toolVerb(undefined)).toBe("tool");
  });
});

describe("toolExit", () => {
  test("extracts Pi's trailing non-zero exit code for shell tools and treats everything else as an error", () => {
    const shell = { name: "bash", error: true };
    expect(toolExit({ ...shell, result: "no match\n\nCommand exited with code 1" })).toBe(1);
    expect(toolExit({ ...shell, name: "shell", result: "boom\n\nCommand exited with code 2" })).toBe(2);
    expect(toolExit({ ...shell, name: "command", result: "Command exited with code 3" })).toBe(3);
    expect(toolExit({ ...shell, name: "terminal", result: "Command exited with code 4   \n" })).toBe(4);
    expect(toolExit({ ...shell, name: "BASH", result: "Command exited with code 5" })).toBe(5);
    expect(toolExit({ ...shell, result: "Command exited with code 0" })).toBeNull();
    expect(toolExit({ ...shell, error: false, result: "no match\n\nCommand exited with code 1" })).toBeNull();
    expect(toolExit({ ...shell, result: "ENOENT" })).toBeNull();
    expect(toolExit({ ...shell, result: "Command exited with code 1\n\nmore" })).toBeNull();
    expect(toolExit({ ...shell, result: "no match", truncated: true })).toBeNull();
    expect(toolExit({ ...shell, result: 42 })).toBeNull();
    expect(toolExit({ name: "bash", error: true })).toBeNull();
    expect(toolExit({ name: "read", error: true, result: "Command exited with code 1" })).toBeNull();
    expect(toolExit({ error: true, result: "Command exited with code 1" })).toBeNull();
    expect(toolExit(null)).toBeNull();
  });
});

describe("keyArg", () => {
  test("prefers command, path, file_path, pattern and url in order", () => {
    expect(keyArg({ command: "ls -la", path: "/x" })).toBe("ls -la");
    expect(keyArg({ path: "/tmp/x", url: "https://x" })).toBe("/tmp/x");
    expect(keyArg({ file_path: "a.ts", pattern: "foo" })).toBe("a.ts");
    expect(keyArg({ pattern: "TODO", url: "https://x" })).toBe("TODO");
    expect(keyArg({ url: "https://example.com" })).toBe("https://example.com");
  });

  test("falls back to the first string value, then empty for hostile or absent args", () => {
    expect(keyArg({ query: "needle", count: 2 })).toBe("needle");
    expect(keyArg({ command: "", path: "" })).toBe("");
    expect(keyArg({ count: 2, flag: true })).toBe("");
    expect(keyArg(null)).toBe("");
    expect(keyArg(undefined)).toBe("");
    expect(keyArg("nope")).toBe("");
  });
});

describe("relPath", () => {
  test("shortens paths inside a card or session workspace and leaves the rest alone", () => {
    const ws = "/Users/me/.ai-harness/workspaces/owner/repo/ws1/";
    expect(relPath(`${ws}ui/src/main.js`)).toBe("ui/src/main.js");
    expect(relPath("cat /h/workspaces/o/r/session/a.md /h/workspaces/o/r/ws12/b.md")).toBe("cat a.md b.md");
    expect(relPath("/etc/hosts")).toBe("/etc/hosts");
    expect(relPath(undefined)).toBe("");
  });

  test("keyArg shows workspace paths relative to the clone", () => {
    expect(keyArg({ path: "/h/workspaces/o/r/ws1/.harness/card.md" })).toBe(".harness/card.md");
    expect(keyArg({ query: "/h/workspaces/o/r/ws1/x" })).toBe("x");
  });
});

describe("logBodyClass", () => {
  test("maps the log format to the timeline or terminal body class", () => {
    expect(logBodyClass("transcript")).toBe("log-body transcript");
    expect(logBodyClass("text")).toBe("log-body terminal");
    expect(logBodyClass("")).toBe("log-body");
    expect(logBodyClass(undefined)).toBe("log-body");
  });
});

describe("durationText", () => {
  test("formats a finished span and stays empty while running or unparseable", () => {
    expect(durationText(START, "2026-12-21T20:00:06Z")).toBe("12m 20s");
    expect(durationText(START, "")).toBe("");
    expect(durationText(START, undefined)).toBe("");
    expect(durationText("nope", START)).toBe("");
    expect(durationText(START, "nope")).toBe("");
  });
});

describe("gutterLabel", () => {
  test("shows the offset from the run start and null when either time is unparseable", () => {
    expect(gutterLabel(START, START)).toBe("+0s");
    expect(gutterLabel("2026-12-21T19:59:50Z", START)).toBe("+12m 04s");
    expect(gutterLabel(START, "2026-12-21T19:59:50Z")).toBe("+0s");
    expect(gutterLabel("nope", START)).toBeNull();
    expect(gutterLabel(START, "nope")).toBeNull();
    expect(gutterLabel(undefined, START)).toBeNull();
  });
});

describe("nearBottom", () => {
  test("pins within the threshold and releases further up", () => {
    expect(nearBottom(0, 100, 61)).toBe(true);
    expect(nearBottom(0, 100, 60.5)).toBe(true);
    expect(nearBottom(0, 100, 60)).toBe(false);
    expect(nearBottom(0, 200, 100)).toBe(false);
    expect(nearBottom(100, 200, 100)).toBe(true);
  });
});

describe("exitCodeText", () => {
  test("names a command exit code, including zero, and ignores absent values", () => {
    expect(exitCodeText({ exit_code: 0 })).toBe("exit 0");
    expect(exitCodeText({ exit_code: 2 })).toBe("exit 2");
    expect(exitCodeText({ exit_code: null })).toBe("");
    expect(exitCodeText({})).toBe("");
    expect(exitCodeText(null)).toBe("");
  });
});

describe("entryHTML", () => {
  test("returns nothing for a missing or unknown entry", () => {
    expect(entryHTML(null, opts)).toBe("");
    expect(entryHTML({}, opts)).toBe("");
    expect(entryHTML({ kind: "mystery" }, opts)).toBe("");
    expect(entryHTML({ kind: "text", text: "hi" }, undefined)).toContain("hi");
  });

  test("renders assistant text as sanitised markdown with a time gutter", () => {
    const html = entryHTML(
      {
        at: "2026-12-21T19:48:58Z",
        kind: "text",
        text: "## Hello\n\n<script>alert(1)</script>\n\n**bold**",
      },
      opts,
    );
    expect(html).toContain(`class="entry text"`);
    expect(html).toContain("<h2>Hello</h2>");
    expect(html).toContain("<strong>bold</strong>");
    expect(html).not.toContain("<script");
    expect(html).toContain(`<span class="gutter" title="`);
    expect(html).toContain(">+1m 12s</span>");
  });

  test("uses the local stamp in the gutter when the run start is unknown and omits an invalid at", () => {
    const html = entryHTML({ at: "2026-12-21T19:48:58Z", kind: "note", text: "note" }, { runStartedAt: "nope" });
    expect(html).toContain(`class="gutter"`);
    expect(html).not.toContain("+");
    const bare = entryHTML({ at: "nope", kind: "note", text: "note" }, opts);
    expect(bare).not.toContain("gutter");
  });

  test("thoughtLong is a three-line or 180-character heuristic", () => {
    expect(THOUGHT_LINES).toBe(3);
    expect(THOUGHT_CHARS).toBe(180);
    expect(thoughtLong("short one liner")).toBe(false);
    expect(thoughtLong("a\nb\nc")).toBe(false);
    expect(thoughtLong("a\nb\nc\n")).toBe(false);
    expect(thoughtLong("x".repeat(180))).toBe(false);
    expect(thoughtLong("a\nb\nc\nd")).toBe(true);
    expect(thoughtLong("x".repeat(181))).toBe(true);
    expect(thoughtLong("a\n\n\nb\nc\n")).toBe(false);
    expect(thoughtLong(null)).toBe(false);
    expect(thoughtLong(undefined)).toBe(false);
  });

  test("renders long thoughts expanded by default with an explicit Show less toggle", () => {
    const short = entryHTML({ at: START, kind: "thinking", text: "**bold** \`code\`\n- item" }, opts);
    expect(short).toContain("entry thinking");
    expect(short).toContain(`<div class="thought"><div class="thought-body prose">`);
    expect(short).toContain("<strong>bold</strong>");
    expect(short).toContain("<code>code</code>");
    expect(short).toContain("<li>item</li>");
    expect(short).not.toContain("clamped");
    expect(short).not.toContain("data-thought-toggle");
    expect(short).toContain(`<span class="gutter" title="`);
    expect(short).toContain(">+0s</span>");
    const shortKey = `thought:thinking:${START}#0`;
    const shortFolded = entryHTML(
      { at: START, kind: "thinking", text: "short line" },
      { ...opts, folds: new Map([[shortKey, false]]) },
    );
    expect(shortFolded).not.toContain("clamped");
    expect(shortFolded).not.toContain("data-thought-toggle");

    const long = entryHTML({ at: START, kind: "thinking", text: "line one\nline two\nline three\nline four" }, opts);
    expect(long).toContain(`class="thought-body prose"`);
    expect(long).not.toContain("clamped");
    const key = `thought:thinking:${START}#0`;
    expect(long).toContain(
      `<button class="thought-toggle" type="button" data-thought-toggle data-fold-key="${key}" aria-expanded="true">Show less</button>`,
    );
    const collapsed = entryHTML(
      { at: START, kind: "thinking", text: "line one\nline two\nline three\nline four" },
      { ...opts, folds: new Map([[key, false]]) },
    );
    expect(collapsed).toContain(`class="thought-body prose clamped"`);
    expect(collapsed).toContain(
      `<button class="thought-toggle" type="button" data-thought-toggle data-fold-key="${key}" aria-expanded="false">Show more</button>`,
    );
    const reopened = entryHTML(
      { at: START, kind: "thinking", text: "line one\nline two\nline three\nline four" },
      { ...opts, folds: new Map([[key, true]]) },
    );
    expect(reopened).toContain(`class="thought-body prose"`);
    expect(reopened).toContain(">Show less</button>");
    const foreign = entryHTML(
      { at: START, kind: "thinking", text: "line one\nline two\nline three\nline four" },
      { ...opts, folds: { [key]: false } },
    );
    expect(foreign).toContain(`class="thought-body prose"`);

    const hostile = entryHTML({ kind: "thinking", text: "safe <script>alert(1)</script>" }, opts);
    expect(hostile).not.toContain("<script");
    expect(hostile).toContain("safe");

    expect(entryHTML({ kind: "thinking", text: "   \n  " }, opts)).toBe("");
    expect(entryHTML({ kind: "thinking", text: "x" }, { showThinking: false })).toBe("");
  });

  test("keys entries stably across appends and tool merges", () => {
    const first = { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "one" };
    const second = { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "two" };
    const toolStart = { at: "2026-12-24T04:00:02Z", kind: "tool", call_id: "c1", name: "bash" };
    const keys = entryKeys([first, null, 3, "x", second, toolStart]);
    expect(keys.get(first)).toBe("thinking:2026-12-24T04:00:01Z#0");
    expect(keys.get(second)).toBe("thinking:2026-12-24T04:00:01Z#1");
    expect(keys.get(toolStart)).toBe("tool:2026-12-24T04:00:02Z#0");
    expect(keys.size).toBe(3);

    const appended = [{ at: "2026-12-24T04:00:03Z", kind: "text", text: "later" }];
    const withAppend = entryKeys([first, second, toolStart, ...appended]);
    expect(withAppend.get(first)).toBe(keys.get(first));
    expect(withAppend.get(second)).toBe(keys.get(second));
    expect(withAppend.get(toolStart)).toBe(keys.get(toolStart));

    const merged = { ...toolStart, ended_at: "2026-12-24T04:00:03Z", result: "ok" };
    const mergedKeys = entryKeys([first, second, merged]);
    expect(mergedKeys.get(merged)).toBe(keys.get(toolStart));
    expect(entryKeys(undefined).size).toBe(0);
    expect(entryKeys("nope").size).toBe(0);
  });

  test("labels tool rows with verbs and keeps unknown names raw", () => {
    const read = entryHTML({ kind: "tool", name: "read", args: { path: "a.ts" } }, opts);
    expect(read).toContain(`<span class="tool-name">Read</span>`);
    const edited = entryHTML({ kind: "tool", name: "edit_file", args: { path: "a.ts" } }, opts);
    expect(edited).toContain(`<span class="tool-name">Edited</span>`);
    const wrote = entryHTML({ kind: "tool", name: "write", args: { path: "a.ts" } }, opts);
    expect(wrote).toContain(`<span class="tool-name">Wrote</span>`);
    const searched = entryHTML({ kind: "tool", name: "grep", args: { pattern: "TODO" } }, opts);
    expect(searched).toContain(`<span class="tool-name">Searched</span>`);
    const ran = entryHTML({ kind: "tool", name: "bash", args: { command: "ls" } }, opts);
    expect(ran).toContain(`<span class="tool-name">Ran</span>`);
    const unknown = entryHTML({ kind: "tool", name: "something-new", args: { q: "x" } }, opts);
    expect(unknown).toContain(`<span class="tool-name">something-new</span>`);
    const absent = entryHTML({ kind: "tool", args: { q: "x" } }, opts);
    expect(absent).toContain(`<span class="tool-name">tool</span>`);
  });

  test("renders a running tool with icon, name, key argument and spinner", () => {
    const html = entryHTML(
      { at: START, kind: "tool", call_id: "c1", name: "bash", args: { command: "ls -la" }, started_at: START },
      opts,
    );
    expect(html).toContain("entry tool running");
    expect(html).toContain(`data-call-id="c1"`);
    expect(html).toContain("lucide-terminal");
    expect(html).toContain("tool-name");
    expect(html).toContain("ls -la");
    expect(html).toContain("spinner");
    expect(html).toContain(`<div class="tool-row">`);
    expect(html).toContain(`<span class="tool-arg" title="ls -la">ls -la</span>`);
    expect(html).not.toContain("tool-result");
    expect(html).not.toContain("tool-copy");
    expect(html).not.toContain("data-copy-output");
  });

  test("renders a completed tool row with duration, ok mark and collapsed result", () => {
    const html = entryHTML(
      {
        at: "2026-12-21T20:00:06Z",
        kind: "tool",
        call_id: "c1",
        name: "bash",
        args: { command: "ls" },
        started_at: START,
        ended_at: "2026-12-21T20:00:06Z",
        result: "out <tag>",
        error: false,
      },
      opts,
    );
    expect(html).toContain("entry tool ok");
    expect(html).toContain("12m 20s");
    expect(html).toContain("tool-state ok");
    expect(html).toContain("lucide-check");
    expect(html).toContain(`<details class="tool-result" data-fold-key="tool:c1"><summary class="tool-row">`);
    expect(html).not.toContain("Result</summary>");
    expect(html).toContain("<pre class=\"tool-output\">out &lt;tag&gt;</pre><button class=\"tool-copy\" type=\"button\" data-copy-output>Copy</button>");
    expect(html).not.toContain("truncation");
  });

  test("applies fold overrides to tool results and escapes keys", () => {
    const done = {
      at: START,
      kind: "tool",
      call_id: "c1",
      name: "bash",
      args: { command: "ls" },
      started_at: START,
      ended_at: "2026-12-21T19:47:50Z",
      result: "out",
      error: false,
    };
    expect(entryHTML(done, opts)).toContain(`<details class="tool-result" data-fold-key="tool:c1">`);
    expect(entryHTML(done, { ...opts, folds: new Map([["tool:c1", true]]) })).toContain(
      `<details class="tool-result" data-fold-key="tool:c1" open>`,
    );
    const failed = { ...done, call_id: "c2", error: true, result: "boom" };
    expect(entryHTML(failed, opts)).toContain(`<details class="tool-result" data-fold-key="tool:c2" open>`);
    expect(entryHTML(failed, { ...opts, folds: new Map([["tool:c2", false]]) })).toContain(
      `<details class="tool-result" data-fold-key="tool:c2">`,
    );
    const noId = { ...done, call_id: undefined };
    expect(entryHTML(noId, opts)).toContain(
      `<details class="tool-result" data-fold-key="tool:tool:2026-12-21T19:47:46Z#0">`,
    );
    const hostile = entryHTML({ ...done, call_id: `c" onclick="x` }, opts);
    expect(hostile).toContain(`data-fold-key="tool:c&quot; onclick=&quot;x"`);
    expect(hostile).not.toContain(`onclick="x"`);
  });

  test("renders failed tools rust with the result open and a truncation notice", () => {
    const html = entryHTML(
      {
        at: START,
        kind: "tool",
        call_id: "c2",
        name: "read",
        args: { path: "/etc/hosts" },
        started_at: START,
        ended_at: "2026-12-21T19:47:50Z",
        result: "boom",
        truncated: true,
        error: true,
      },
      opts,
    );
    expect(html).toContain("entry tool failed");
    expect(html).toContain("tool-state bad");
    expect(html).toContain("lucide-x");
    expect(html).toContain(`<details class="tool-result" data-fold-key="tool:c2" open>`);
    expect(html).toContain("Result truncated.");
    expect(html).toContain(`<button class="tool-copy" type="button" data-copy-output>Copy</button>`);
  });

  test("tags a non-zero command exit ochre instead of rust and leaves the result collapsed", () => {
    const html = entryHTML(
      {
        at: START,
        kind: "tool",
        call_id: "c4",
        name: "bash",
        args: { command: "grep nope" },
        started_at: START,
        ended_at: "2026-12-21T19:47:50Z",
        result: "no match\n\nCommand exited with code 1",
        error: true,
      },
      opts,
    );
    expect(html).toContain("entry tool exited");
    expect(html).toContain(`<span class="tool-state exit" title="Command exited with code 1">exit 1</span>`);
    expect(html).not.toContain("lucide-x");
    expect(html).toContain(`<details class="tool-result" data-fold-key="tool:c4"><summary class="tool-row">`);
    expect(html).toContain(`</pre><button class="tool-copy" type="button" data-copy-output>Copy</button></details>`);
  });

  test("keeps zero exits, missing suffixes and truncated results as rust errors", () => {
    for (const { result, truncated } of [
      { result: "no match\n\nCommand exited with code 0", truncated: false },
      { result: "ENOENT", truncated: false },
      { result: "no match", truncated: true },
    ]) {
      const html = entryHTML(
        {
          at: START,
          kind: "tool",
          name: "bash",
          args: { command: "grep nope" },
          started_at: START,
          ended_at: "2026-12-21T19:47:50Z",
          result,
          truncated,
          error: true,
        },
        opts,
      );
      expect(html).toContain("entry tool failed");
      expect(html).toContain("tool-state bad");
      expect(html).toContain("lucide-x");
      expect(html).toContain(
        `<details class="tool-result" data-fold-key="tool:tool:2026-12-21T19:47:46Z#0" open>`,
      );
    }
  });

  test("renders an end-only tool entry, escapes hostile args and can hide tool results", () => {
    const endOnly = entryHTML(
      { at: START, kind: "tool", call_id: "c3", ended_at: "2026-12-21T19:47:50Z", result: "only result" },
      opts,
    );
    expect(endOnly).toContain("only result");
    expect(endOnly).toContain("tool-name");
    expect(endOnly).toContain(`<span class="tool-arg" title=""></span>`);

    const hostile = entryHTML(
      {
        at: START,
        kind: "tool",
        name: "<b>x</b>",
        args: { command: `<img src=x onerror=1>` },
        started_at: START,
        ended_at: "2026-12-21T19:47:50Z",
        result: "ok",
      },
      { ...opts, runStartedAt: START, showToolResults: false },
    );
    expect(hostile).not.toContain("<b>x</b>");
    expect(hostile).not.toContain("<img");
    expect(hostile).toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(hostile).not.toContain("tool-result");
    expect(hostile).not.toContain("tool-copy");
    expect(hostile).not.toContain("data-copy-output");
  });

  test("renders distinct system rows for retry, error, settled, stderr and note", () => {
    const retry = entryHTML({ at: START, kind: "retry", attempt: 2, max_attempts: 3, message: "rate limit" }, opts);
    expect(retry).toContain("entry system retry");
    expect(retry).toContain("sys-label");
    expect(retry).toContain("2/3");
    expect(retry).toContain("rate limit");
    expect(entryHTML({ kind: "retry", attempt: 1 }, opts)).toContain("1");

    const err = entryHTML({ at: START, kind: "error", message: "failed <x>" }, opts);
    expect(err).toContain("entry system error");
    expect(err).toContain("failed &lt;x&gt;");
    expect(entryHTML({ kind: "error" }, opts)).toContain("sys-label");

    const settled = entryHTML({ at: START, kind: "settled", aborted: true }, opts);
    expect(settled).toContain("entry system settled");
    expect(settled).toContain("aborted");
    const cleanSettled = entryHTML({ kind: "settled", aborted: false }, opts);
    expect(cleanSettled).toContain("settled");
    expect(cleanSettled).not.toContain("sys-text");

    expect(entryHTML({ at: START, kind: "stderr", text: "warn" }, opts)).toContain("entry system stderr");
    expect(entryHTML({ at: START, kind: "note", text: "agent finished" }, opts)).toContain("agent finished");
    expect(entryHTML({ kind: "stderr" }, opts)).toContain("sys-label");
  });
  test("showGutter false omits the gutter for every row kind while default keeps it", () => {
    const rows = [
      { at: START, kind: "text", text: "answer" },
      { at: START, kind: "thinking", text: "thought" },
      { at: START, kind: "tool", name: "bash", args: { command: "ls" }, ended_at: START },
      { at: START, kind: "tool", name: "bash", args: { command: "ls" }, result: "Command exited with code 1", error: true },
      { at: START, kind: "retry", attempt: 1, max_attempts: 2, message: "again" },
      { at: START, kind: "error", message: "boom" },
      { at: START, kind: "stderr", text: "warn" },
      { at: START, kind: "note", text: "done" },
      { at: START, kind: "settled", aborted: true },
    ];
    for (const row of rows) {
      expect(entryHTML(row, { ...opts, showGutter: true })).toContain('class="gutter"');
      expect(entryHTML(row, { ...opts, showGutter: false })).not.toContain('class="gutter"');
    }
    const list = transcriptHTML(rows, { ...opts, showGutter: false });
    expect(list).not.toContain('class="gutter"');
    expect(list).toContain("answer");
  });
  test("entryHTML applies optional textTransform and toolLinks hooks", () => {
    const textEntry = { at: START, kind: "text", text: "hello 386573dd" };
    const toolEntry = {
      at: START,
      kind: "tool",
      name: "bash",
      args: { command: "harness move 386573dd" },
      ended_at: "2026-12-21T19:48:00Z",
    };

    // Default: identity textTransform, empty toolLinks
    const defaultText = entryHTML(textEntry, opts);
    expect(defaultText).toContain("hello 386573dd");

    const defaultTool = entryHTML(toolEntry, opts);
    expect(defaultTool).not.toContain("custom-tool-link");

    // With hooks passed
    const hookedText = entryHTML(textEntry, {
      ...opts,
      textTransform: (t) => t.replace("386573dd", "[card](#card/386573dd)"),
    });
    expect(hookedText).toContain('<a href="#card/386573dd">card</a>');

    const hookedTool = entryHTML(toolEntry, {
      ...opts,
      toolLinks: (e) => `<a class="custom-tool-link" href="#card/test">link</a>`,
    });
    expect(hookedTool).toContain('class="custom-tool-link"');
  });
});

describe("transcriptHTML", () => {
  test("renders every entry through entryHTML and forwards options", () => {
    const entries = [
      { at: START, kind: "thinking", text: "secret" },
      { at: START, kind: "text", text: "hello" },
      { at: START, kind: "note", text: "done" },
    ];
    const html = transcriptHTML(entries, { ...opts, showThinking: false });
    expect(html).not.toContain("secret");
    expect(html).toContain("<p>hello</p>");
    expect(html).toContain("done");
    expect(transcriptHTML([], opts)).toBe("");
    expect(transcriptHTML(undefined, opts)).toBe("");
  });
});


describe("replay marker", () => {
  test("replayMarker has a dedicated shape and isReplayMarker rejects real entries", () => {
    expect(replayMarker()).toEqual({ replayGap: true });
    expect(isReplayMarker(replayMarker())).toBe(true);
    expect(isReplayMarker(null)).toBe(false);
    expect(isReplayMarker(undefined)).toBe(false);
    expect(isReplayMarker({ kind: "text", text: "hi" })).toBe(false);
    expect(isReplayMarker({ kind: "tool", truncated: true, result: "big" })).toBe(false);
  });
});

describe("replyTurnHTML", () => {
  const run = {
    model: "pi-<model>",
    started_at: "2026-12-24T04:00:00Z",
    ended_at: "2026-12-24T04:02:00Z",
    outcome: "ok",
  };
  const entries = [
    { at: "2026-12-24T04:00:10Z", kind: "thinking", text: "plan the work" },
    {
      at: "2026-12-24T04:00:20Z",
      kind: "tool",
      name: "read",
      args: { path: "a.ts" },
      started_at: "2026-12-24T04:00:20Z",
      ended_at: "2026-12-24T04:00:21Z",
      result: "ok",
      error: false,
    },
    { at: "2026-12-24T04:00:30Z", kind: "text", text: "## Done\n\nSee 4f8496df-1111-2222-3333-444444444444" },
    { at: "2026-12-24T04:02:00Z", kind: "settled" },
  ];

  test("renders an ended run as one answer-only turn with header, collapsed work and markdown answer", () => {
    const html = replyTurnHTML(entries, run, { showThinking: true, showToolResults: true });
    expect(html).toContain('class="entry turn"');
    expect(html).not.toContain("chat-user");
    expect(html).toContain('<span class="turn-mark">π</span>');
    expect(html).toContain('<span class="turn-model">pi-&lt;model&gt;</span>');
    expect(html).toMatch(/<span class="turn-time" title="[^"]+">\d\d:\d\d<\/span>/);
    expect(html).toContain('<span class="turn-duration">2m 00s</span>');
    expect(html).toContain('<span class="turn-outcome">ok</span>');
    expect(html).toContain('class="run-state ok"');
    expect(html).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:10Z#0">');
    expect(html).not.toContain('data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:10Z#0" open');
    expect(html).toContain('<summary class="turn-summary">Worked through 2 steps · read 1 file</summary>');
    expect(html).toContain("plan the work");
    expect(html).toContain('<summary class="tool-group-label">Read 1 file</summary>');
    expect(html).toContain("<h2>Done</h2>");
    expect(html).not.toContain('class="gutter"');
    expect(html).not.toContain("answer-copy");
    expect(html).not.toContain("answer-open-card");
    expect(html).not.toContain("data-stop-session");
  });

  test("keeps Chat answer actions opt-in and never renders a user bubble from mixed entries", () => {
    const index = new Map([["4f8496df-1111-2222-3333-444444444444", { title: "Stuck card" }]]);
    const html = replyTurnHTML(
      [{ kind: "user", text: "operator bubble" }, ...entries],
      run,
      { actions: true, cardIndex: index },
    );
    expect(html).not.toContain("operator bubble");
    expect(html).not.toContain("chat-user");
    expect(html).toContain('data-copy-answer="## Done\n\nSee 4f8496df-1111-2222-3333-444444444444"');
    expect(html).toContain("answer-open-card");
  });

  test("opens the work fold on a real tool error and keeps filters inside it", () => {
    const html = replyTurnHTML(
      [
        { at: "2026-12-24T04:00:10Z", kind: "thinking", text: "hidden thought" },
        {
          at: "2026-12-24T04:00:20Z",
          kind: "tool",
          name: "read",
          args: { path: "missing.ts" },
          started_at: "2026-12-24T04:00:20Z",
          ended_at: "2026-12-24T04:00:21Z",
          result: "ENOENT",
          error: true,
        },
        { at: "2026-12-24T04:02:00Z", kind: "settled", aborted: true },
      ],
      { ...run, outcome: "interrupted" },
      { showThinking: false },
    );
    expect(html).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:10Z#0" open>');
    expect(html).toContain('<details class="tool-group" data-fold-key="group:tool:2026-12-24T04:00:20Z#0" open>');
    expect(html).not.toContain("hidden thought");
    expect(html).toContain('<span class="turn-aborted">aborted</span>');
    expect(html).toContain('<span class="run-state bad"');
  });

  test("renders a live run with current activity, elapsed, folded work and streaming answer", () => {
    const liveEntries = [
      { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "reading" },
      { at: "2026-12-24T04:00:03Z", kind: "text", text: "partial answer" },
      {
        at: "2026-12-24T04:00:02Z",
        kind: "tool",
        name: "bash",
        args: { command: "harness logs 4f8496df -f" },
        started_at: "2026-12-24T04:00:02Z",
      },
    ];
    const html = replyTurnHTML(
      liveEntries,
      { model: "pi", started_at: "2026-12-24T04:00:00Z" },
      { live: true, now: Date.parse("2026-12-24T04:00:45Z") },
    );
    expect(html).toContain('class="entry turn live"');
    expect(html).not.toContain("chat-user");
    expect(html).toContain('<details class="turn-live-steps" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0">');
    expect(html).toContain('<span class="turn-live-activity">Running harness logs 4f8496df -f</span>');
    expect(html).toContain('<span class="turn-live-elapsed">45s</span>');
    expect(html).toContain('class="turn-answer streaming"');
    expect(html).toContain("partial answer");
    expect(html).not.toContain("data-stop-session");
    expect(html).not.toContain("answer-copy");

    const openLive = replyTurnHTML(
      liveEntries,
      { model: "pi", started_at: "2026-12-24T04:00:00Z" },
      { live: true, openLiveWork: true, now: Date.parse("2026-12-24T04:00:45Z") },
    );
    expect(openLive).toContain('<details class="turn-live-steps" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0" open>');
    expect(openLive).toContain("reading");
    const closedLive = replyTurnHTML(
      liveEntries,
      { model: "pi", started_at: "2026-12-24T04:00:00Z" },
      {
        live: true,
        openLiveWork: true,
        folds: new Map([["turn:thinking:2026-12-24T04:00:01Z#0", false]]),
        now: Date.parse("2026-12-24T04:00:45Z"),
      },
    );
    expect(closedLive).toContain('<details class="turn-live-steps" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0">');
    const endedOpenOpt = replyTurnHTML(
      liveEntries,
      { model: "pi", started_at: "2026-12-24T04:00:00Z", ended_at: "2026-12-24T04:00:30Z", outcome: "ok" },
      { openLiveWork: true },
    );
    expect(endedOpenOpt).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:thinking:2026-12-24T04:00:01Z#0">');
  });

  test("keeps a truncated tool result and skips the replay marker in the summary turn", () => {
    const html = replyTurnHTML(
      [
        replayMarker(),
        {
          at: "2026-12-24T04:00:20Z",
          kind: "tool",
          call_id: "big-call",
          name: "read",
          args: { path: "big.log" },
          started_at: "2026-12-24T04:00:20Z",
          ended_at: "2026-12-24T04:00:21Z",
          result: "capped output",
          truncated: true,
          error: false,
        },
        { at: "2026-12-24T04:00:30Z", kind: "text", text: "done" },
      ],
      run,
      { showThinking: true, showToolResults: true },
    );
    expect(html).toContain('<summary class="tool-group-label">Read 1 file</summary>');
    expect(html).toContain("Result truncated.");
    expect(html).toContain("capped output");
    expect(html).toContain("done");
    expect(html).not.toContain("Earlier messages not shown");
    expect(html).not.toContain("chat-truncated");
  });

  test("falls back safely for missing meta, entries, invalid timestamps and default opts", () => {
    const empty = replyTurnHTML(undefined as any);
    expect(empty).toContain('<span class="turn-mark">π</span>');
    expect(empty).not.toContain("turn-model");
    expect(empty).not.toContain("turn-time");
    expect(empty).not.toContain("turn-duration");
    expect(empty).not.toContain("turn-work");
    expect(empty).not.toContain("turn-answer");
    expect(empty).not.toContain("chat-user");

    const invalid = replyTurnHTML(
      [{ at: "bad", kind: "text", text: "still shown" }],
      { started_at: "bad", ended_at: "also-bad", outcome: "mystery" },
    );
    expect(invalid).not.toContain("turn-time");
    expect(invalid).not.toContain("turn-duration");
    expect(invalid).toContain('<span class="turn-outcome">mystery</span>');
    expect(invalid).not.toContain("run-state");
    expect(invalid).toContain("still shown");

    const liveNoElapsed = replyTurnHTML([], { started_at: "bad" }, { live: true, now: Date.parse("2026-12-24T04:00:45Z") });
    expect(liveNoElapsed).toContain("Thinking");
    expect(liveNoElapsed).not.toContain("turn-live-elapsed");

    const settledNoAt = replyTurnHTML(
      [{ kind: "text", text: "answer" }, { kind: "settled", aborted: true }],
      null,
      { actions: true },
    );
    expect(settledNoAt).toContain("answer");
    expect(settledNoAt).toContain("turn-aborted");
  });
});
