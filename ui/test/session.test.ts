import { describe, expect, test } from "bun:test";
import {
  diff,
  file,
  rawFileURL,
  recheckPaths,
  sessionBoardLabel,
  sessionSeatLabel,
  status,
  statusReduce,
  tree,
  writeFile,
} from "../src/session.js";

describe("session files client", () => {
  test("tree calls GET /session/tree with project, board and path", async () => {
    let calledUrl = "";
    let calledMethod = "";
    const fakeFetch = async (url, init) => {
      calledUrl = String(url);
      calledMethod = init?.method || "GET";
      return new Response(JSON.stringify({ entries: [] }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await tree("owner/repo", "build", "src", { fetch: fakeFetch, origin: "http://test" });
    expect(calledMethod).toBe("GET");
    expect(calledUrl).toBe("http://test/api/session/tree?project=owner%2Frepo&board=build&path=src");
    expect(res).toEqual({ entries: [] });

    // test default path = ""
    await tree("owner/repo", "build", undefined, { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/tree?project=owner%2Frepo&board=build&path=");
  });

  test("file calls GET /session/file with project, board, path, and optional raw", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ path: "a.txt", content: "hello" }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await file("owner/repo", "build", "a.txt", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&board=build&path=a.txt");
    expect(res.content).toBe("hello");

    await file("owner/repo", "build", "a.png", { raw: true, fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&board=build&path=a.png&raw=1");

    expect(rawFileURL("owner/repo", "build", "a.png", "http://test")).toBe(
      "http://test/api/session/file?project=owner%2Frepo&board=build&path=a.png&raw=1"
    );
    expect(rawFileURL("owner/repo", "build", "a.png")).toBe(
      "/api/session/file?project=owner%2Frepo&board=build&path=a.png&raw=1"
    );
  });

  test("status calls GET /session/status with project and board", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ entries: [{ path: "x.go", codes: " M" }] }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await status("owner/repo", "build", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/status?project=owner%2Frepo&board=build");
    expect(res.entries.length).toBe(1);
  });

  test("diff calls GET /session/diff with project, board and optional path", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ content: "--- a\n+++ b", truncated: false }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await diff("owner/repo", "build", "sub/file.js", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/diff?project=owner%2Frepo&board=build&path=sub%2Ffile.js");
    expect(res.content).toContain("--- a");

    await diff("owner/repo", "build", "", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/diff?project=owner%2Frepo&board=build&path=");
  });

  test("writeFile sends PUT /session/file with project, board, content and base_version", async () => {
    let calledUrl = "";
    let calledMethod = "";
    let calledBody = null;
    const fakeFetch = async (url, init) => {
      calledUrl = String(url);
      calledMethod = init?.method || "";
      calledBody = JSON.parse(init?.body);
      return new Response(JSON.stringify({ version: "new-sha" }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await writeFile("owner/repo", "build", "foo.txt", "new-text", "old-sha", {
      fetch: fakeFetch,
      origin: "http://test",
    });
    expect(calledMethod).toBe("PUT");
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&board=build&path=foo.txt");
    expect(calledBody).toEqual({
      content: "new-text",
      base_version: "old-sha",
    });
    expect(res.version).toBe("new-sha");

    // test default baseVersion = ""
    await writeFile("owner/repo", "build", "foo.txt", "new-text", undefined, {
      fetch: fakeFetch,
      origin: "http://test",
    });
    expect(calledBody.base_version).toBe("");
  });
});

describe("statusReduce", () => {
  test("reduces status messages and extracts live, model, branch, porcelain", () => {
    const prev = { live: false, model: "m0", branch: "b0", porcelain: [] };
    const msg = {
      type: "status",
      data: {
        live: true,
        model: "reasoning",
        branch: "main",
        files: [
          { path: "src/a.js", codes: "M ", renamed_from: "" },
          { path: "src/b.js", codes: "??", renamed_from: "" },
        ],
      },
    };
    const next = statusReduce(prev, msg);
    expect(next).toEqual({
      live: true,
      model: "reasoning",
      branch: "main",
      porcelain: [
        { path: "src/a.js", codes: "M ", renamed_from: "" },
        { path: "src/b.js", codes: "??", renamed_from: "" },
      ],
    });
  });

  test("ignores non-status messages or invalid payloads", () => {
    const prev = { live: true, model: "m", branch: "b", porcelain: [] };
    expect(statusReduce(prev, null)).toBe(prev);
    expect(statusReduce(prev, undefined)).toBe(prev);
    expect(statusReduce(prev, { type: "entry" })).toBe(prev);
    expect(statusReduce(prev, { type: "status" })).toBe(prev);
    expect(statusReduce(undefined, null)).toBe(null);

    // handles empty/default fields in status
    const sparse = statusReduce(null, {
      type: "status",
      data: {},
    });
    expect(sparse).toEqual({
      live: false,
      model: "",
      branch: "",
      porcelain: [],
    });

    const fallbackFiles = statusReduce(null, {
      type: "status",
      data: {
        files: [{}],
      },
    });
    expect(fallbackFiles.porcelain).toEqual([{ path: "", codes: "", renamed_from: "" }]);
  });
});

describe("recheckPaths", () => {
  test("returns only open paths present in porcelain", () => {
    const open = ["src/a.js", "src/clean.js", "README.md"];
    const porcelain = [
      { path: "src/a.js", codes: "M " },
      { path: "other.js", codes: "??" },
    ];
    expect(recheckPaths(open, porcelain)).toEqual(["src/a.js"]);
  });

  test("handles empty inputs or porcelain string list", () => {
    expect(recheckPaths([], [{ path: "a" }])).toEqual([]);
    expect(recheckPaths(["a"], [])).toEqual([]);
    expect(recheckPaths(null, null)).toEqual([]);
    expect(recheckPaths(["a", "b"], ["a", "c"])).toEqual(["a"]);
    expect(recheckPaths(["a"], [null, {}])).toEqual([]);
  });
});
import { describe, expect, test } from "bun:test";
import { sessionModels, sessionSeatState, sessionViewModel, streamEntry } from "../src/session";

describe("streamEntry", () => {
  test("unwraps the wire's data.entry and the truncated flag", () => {
    const entry = { at: "2026-12-24T04:02:00Z", kind: "text", text: "hi" };
    expect(streamEntry({ entry })).toEqual({ entry, truncated: false });
    expect(streamEntry({ entry, truncated: true })).toEqual({ entry, truncated: true });
    expect(streamEntry(undefined)).toEqual({ entry: null, truncated: false });
  });
});

describe("sessionViewModel", () => {
  test("returns empty defaults when status is null, undefined, or not an object", () => {
    const empty = {
      model: "",
      branch: "",
      dirty: 0,
      live: false,
      busy: false,
      context: null,
      startedAt: null,
      lastActivity: null,
    };
    expect(sessionViewModel(null)).toEqual(empty);
    expect(sessionViewModel(undefined)).toEqual(empty);
    expect(sessionViewModel("not an object")).toEqual(empty);
  });

  test("transforms a full status object correctly", () => {
    const raw = {
      project: "acme/repo",
      model: "reasoning",
      branch: "feat/cool",
      dirty: 3,
      live: true,
      busy: true,
      context: { tokens: 1200, limit: 8000, percent: 15.0 },
      started_at: "2026-12-23T10:00:00Z",
      last_activity: "2026-12-23T10:05:00Z",
    };
    expect(sessionViewModel(raw)).toEqual({
      model: "reasoning",
      branch: "feat/cool",
      dirty: 3,
      live: true,
      busy: true,
      context: { tokens: 1200, limit: 8000, percent: 15.0 },
      startedAt: "2026-12-23T10:00:00Z",
      lastActivity: "2026-12-23T10:05:00Z",
    });
  });

  test("handles minimal status or non-numeric context / invalid fields gracefully", () => {
    const raw = {
      model: null,
      branch: 123,
      dirty: "abc",
      live: 0,
      busy: 1,
      context: { tokens: "bad", limit: null, percent: "none" },
      started_at: "",
      last_activity: null,
    };
    expect(sessionViewModel(raw)).toEqual({
      model: "",
      branch: "",
      dirty: 0,
      live: false,
      busy: true,
      context: { tokens: 0, limit: 0, percent: 0 },
      startedAt: null,
      lastActivity: null,
    });
  });
});

describe("sessionModels", () => {
  test("returns an empty array when health is null or models is missing", () => {
    expect(sessionModels(null)).toEqual([]);
    expect(sessionModels(undefined)).toEqual([]);
    expect(sessionModels({})).toEqual([]);
    expect(sessionModels({ models: "not-array" })).toEqual([]);
  });

  test("returns a copy of the models array when populated", () => {
    const health = { models: ["fast", "reasoning"] };
    const res = sessionModels(health);
    expect(res).toEqual(["fast", "reasoning"]);
    res.push("another");
    expect(health.models).toEqual(["fast", "reasoning"]);
  });
});

describe("sessionSeatState", () => {
  test("not live returns idle regardless of busy, replied or seen", () => {
    expect(sessionSeatState()).toBe("idle");
    expect(sessionSeatState({ live: false, busy: true, replied: true, seen: false })).toBe("idle");
    expect(sessionSeatState({ live: false })).toBe("idle");
  });

  test("busy returns working when live", () => {
    expect(sessionSeatState({ live: true, busy: true })).toBe("working");
    expect(sessionSeatState({ live: true, busy: true, replied: true, seen: false })).toBe("working");
  });

  test("replied and unseen returns replied when live and not busy", () => {
    expect(sessionSeatState({ live: true, busy: false, replied: true, seen: false })).toBe("replied");
  });

  test("replied but seen returns idle when live and not busy", () => {
    expect(sessionSeatState({ live: true, busy: false, replied: true, seen: true })).toBe("idle");
  });

  test("idle when live, not busy and not replied", () => {
    expect(sessionSeatState({ live: true, busy: false, replied: false, seen: false })).toBe("idle");
  });
});


describe("sessionBoardLabel", () => {
  test("sessionBoardLabel joins project and board", () => {
    expect(sessionBoardLabel("acme/tools", "build")).toBe("acme/tools · build");
    expect(sessionBoardLabel("acme/tools", "team/review")).toBe("acme/tools · team/review");
    expect(sessionBoardLabel("", "build")).toBe("build");
    expect(sessionBoardLabel("acme/tools", "")).toBe("acme/tools");
    expect(sessionBoardLabel("", "")).toBe("");
    expect(sessionBoardLabel(undefined, undefined)).toBe("");
  });
});

describe("sessionSeatLabel", () => {
  test("sessionSeatLabel names the active board", () => {
    expect(sessionSeatLabel("idle", "build")).toBe("Session idle · build");
    expect(sessionSeatLabel("working", "team/review")).toBe("Session working · team/review");
    expect(sessionSeatLabel("replied", "build")).toBe("Session replied · build");
    expect(sessionSeatLabel("unknown", "build")).toBe("Session idle · build");
    expect(sessionSeatLabel("idle")).toBe("Session idle");
    expect(sessionSeatLabel("working", "")).toBe("Session working");
    expect(sessionSeatLabel("replied", "")).toBe("Session replied");
    expect(sessionSeatLabel()).toBe("Session idle");
  });
});
