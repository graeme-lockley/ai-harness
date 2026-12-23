import { describe, expect, test } from "bun:test";
import {
  diff,
  file,
  rawFileURL,
  recheckPaths,
  status,
  statusReduce,
  tree,
  writeFile,
} from "../src/session.js";

describe("session files client", () => {
  test("tree calls GET /session/tree with project and path", async () => {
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

    const res = await tree("owner/repo", "src", { fetch: fakeFetch, origin: "http://test" });
    expect(calledMethod).toBe("GET");
    expect(calledUrl).toBe("http://test/api/session/tree?project=owner%2Frepo&path=src");
    expect(res).toEqual({ entries: [] });

    // test default path = ""
    await tree("owner/repo", undefined, { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/tree?project=owner%2Frepo&path=");
  });

  test("file calls GET /session/file with project, path, and optional raw", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ path: "a.txt", content: "hello" }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await file("owner/repo", "a.txt", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&path=a.txt");
    expect(res.content).toBe("hello");

    await file("owner/repo", "a.png", { raw: true, fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&path=a.png&raw=1");

    expect(rawFileURL("owner/repo", "a.png", "http://test")).toBe(
      "http://test/api/session/file?project=owner%2Frepo&path=a.png&raw=1"
    );
    expect(rawFileURL("owner/repo", "a.png")).toBe(
      "/api/session/file?project=owner%2Frepo&path=a.png&raw=1"
    );
  });

  test("status calls GET /session/status with project", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ entries: [{ path: "x.go", codes: " M" }] }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await status("owner/repo", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/status?project=owner%2Frepo");
    expect(res.entries.length).toBe(1);
  });

  test("diff calls GET /session/diff with project and optional path", async () => {
    let calledUrl = "";
    const fakeFetch = async (url) => {
      calledUrl = String(url);
      return new Response(JSON.stringify({ content: "--- a\n+++ b", truncated: false }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    };

    const res = await diff("owner/repo", "sub/file.js", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/diff?project=owner%2Frepo&path=sub%2Ffile.js");
    expect(res.content).toContain("--- a");

    await diff("owner/repo", "", { fetch: fakeFetch, origin: "http://test" });
    expect(calledUrl).toBe("http://test/api/session/diff?project=owner%2Frepo&path=");
  });

  test("writeFile sends PUT /session/file with content and base_version", async () => {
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

    const res = await writeFile("owner/repo", "foo.txt", "new-text", "old-sha", {
      fetch: fakeFetch,
      origin: "http://test",
    });
    expect(calledMethod).toBe("PUT");
    expect(calledUrl).toBe("http://test/api/session/file?project=owner%2Frepo&path=foo.txt");
    expect(calledBody).toEqual({
      content: "new-text",
      base_version: "old-sha",
    });
    expect(res.version).toBe("new-sha");

    // test default baseVersion = ""
    await writeFile("owner/repo", "foo.txt", "new-text", undefined, {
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
      status: {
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
      status: {},
    });
    expect(sparse).toEqual({
      live: false,
      model: "",
      branch: "",
      porcelain: [],
    });

    const fallbackFiles = statusReduce(null, {
      type: "status",
      status: {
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
