import { describe, expect, test } from "bun:test";
import {
  CLOSED_ID,
  KINDS,
  chatTab,
  closeTab,
  closedTab,
  filesTab,
  focusTab,
  reportTab,
  REPORT_ID,
  MRU_LIMIT,
  openTab,
  panelTabs,
  reorderTabs,
  restoreTabs,
  tabKind,
  tabLabel,
  tabModel,
  tabStripHTML,
  tabsToIds,
  touchMru,
} from "../src/tabs";

const ID = "9b41c6e2-336a-4f5a-911d-4df84063e656";
const OTHER = "386573dd-aaaa-bbbb-cccc-000000000001";
const cardTab = (id: string, title = "A card") => tabModel(id, "card", title);

describe("kind registry and tabModel", () => {
  test("the card kind carries the sticky-note icon and a title label", () => {
    expect(KINDS.card.icon).toBe("sticky-note");
    const tab = tabModel(ID, "card", "Rework the drawer");
    expect(tab).toEqual({ id: ID, kind: "card", title: "Rework the drawer", icon: "sticky-note" });
    expect(tabLabel(tab)).toBe("Rework the drawer");
  });

  test("the files kind carries the files icon and label Files", () => {
    expect(KINDS.files.icon).toBe("files");
    const tab = tabModel("files", "files", "Files");
    expect(tabLabel(tab)).toBe("Files");
  });

  test("the report kind is pinned, not closable and carries the chart-column icon", () => {
    expect(REPORT_ID).toBe("report");
    expect(KINDS.report.icon).toBe("chart-column");
    expect(KINDS.report.pinned).toBe(true);
    expect(KINDS.report.closable).toBe(false);
    expect(reportTab()).toEqual({ id: "report", kind: "report", title: "Report", icon: "chart-column" });
    expect(tabLabel(reportTab())).toBe("Report");
    expect(tabLabel(tabModel("report", "report", ""))).toBe("Report");
  });

  test("the files kind is pinned and not closable", () => {
    expect(KINDS.files.pinned).toBe(true);
    expect(KINDS.files.closable).toBe(false);
    expect(filesTab()).toEqual({ id: "files", kind: "files", title: "Files", icon: "files" });
  });

  test("the file kind carries the file icon and label from title or basename", () => {
    expect(KINDS.file.icon).toBe("file");
    const tab1 = tabModel("src/main.js", "file", "main.js");
    expect(tabLabel(tab1)).toBe("main.js");
    const tab2 = tabModel("src/sub/app.js", "file", "");
    expect(tabLabel(tab2)).toBe("app.js");
    const tab3 = tabModel("", "file", "");
    expect(tabLabel(tab3)).toBe("");
  });

  test("the chat kind is registered, pinned and not closable", () => {
    expect(KINDS.chat.icon).toBe("message-square");
    expect(KINDS.chat.pinned).toBe(true);
    expect(KINDS.chat.closable).toBe(false);
    const chat = chatTab();
    expect(chat).toEqual({ id: "chat", kind: "chat", title: "Chat", icon: "message-square" });
    expect(tabLabel(chat)).toBe("Chat");
  });

  test("the closed kind is pinned, not closable, carries the check icon and a live count", () => {
    expect(KINDS.closed.icon).toBe("check");
    expect(KINDS.closed.pinned).toBe(true);
    expect(KINDS.closed.closable).toBe(false);
    expect(CLOSED_ID).toBe("closed");
    expect(closedTab()).toEqual({ id: "closed", kind: "closed", title: "Closed 0", icon: "check" });
    expect(tabLabel(closedTab())).toBe("Closed 0");
    expect(tabLabel(closedTab(7))).toBe("Closed 7");
    expect(tabLabel(tabModel("closed", "closed", ""))).toBe("Closed");
  });

  test("an unknown kind has no icon and falls back to the short id", () => {
    const tab = tabModel(ID, "unknown_kind", "Custom");
    expect(tab.icon).toBeNull();
    expect(tabLabel(tab)).toBe("9b41c6e2");
    expect(tabLabel(tabModel(ID, "card", ""))).toBe("9b41c6e2");
    expect(tabLabel(undefined)).toBe("");
  });

  test("tabModel defaults a missing title to empty", () => {
    expect(tabModel(ID, "unknown").title).toBe("");
  });
});

describe("openTab", () => {
  test("appends and focuses a new tab", () => {
    const a = cardTab(ID);
    const b = cardTab(OTHER);
    const first = openTab([], a);
    expect(first).toEqual({ tabs: [a], active: ID });
    const second = openTab(first.tabs, b);
    expect(second.tabs).toEqual([a, b]);
    expect(second.active).toBe(OTHER);
    expect(first.tabs).toEqual([a]);
  });

  test("an existing id focuses without re-adding", () => {
    const a = cardTab(ID);
    const b = cardTab(OTHER);
    const r = openTab([a, b], a);
    expect(r.active).toBe(ID);
    expect(r.tabs).toEqual([a, b]);
    expect(openTab(undefined, a)).toEqual({ tabs: [a], active: ID });
  });
});

describe("closeTab", () => {
  const a = cardTab(ID);
  const b = cardTab(OTHER);
  const c = cardTab("c-00000000");

  test("closing a non-closable tab is a no-op", () => {
    const chat = chatTab();
    expect(closeTab([chat, a], "chat", "chat")).toEqual({ tabs: [chat, a], active: "chat" });
    const closed = closedTab(2);
    expect(closeTab([chat, closed, a], "closed", "closed")).toEqual({ tabs: [chat, closed, a], active: "closed" });
  });

  test("closing the pinned Files tab is a no-op", () => {
    const files = filesTab();
    const list = [chatTab(), closedTab(), files, a];
    expect(closeTab(list, "files", "files")).toEqual({ tabs: list, active: "files" });
    expect(closeTab(list, "files", ID)).toEqual({ tabs: list, active: ID });
  });

  test("closing the active tab picks the right neighbour, then the left", () => {
    expect(closeTab([a, b, c], OTHER, OTHER)).toEqual({ tabs: [a, c], active: "c-00000000" });
    expect(closeTab([a, b, c], "c-00000000", "c-00000000")).toEqual({ tabs: [a, b], active: OTHER });
    expect(closeTab([a, b], ID, ID)).toEqual({ tabs: [b], active: OTHER });
    expect(closeTab([a], ID, ID)).toEqual({ tabs: [], active: null });
  });

  test("closing a background tab keeps the active one and an unknown id is a no-op", () => {
    expect(closeTab([a, b], OTHER, ID)).toEqual({ tabs: [a], active: ID });
    const list = [a, b];
    const same = closeTab(list, "nope", ID);
    expect(same.tabs).toBe(list);
    expect(same.active).toBe(ID);
    expect(closeTab(undefined, ID, null)).toEqual({ tabs: [], active: null });
  });

  test("closing the active tab prefers the most recent open tab over the positional neighbour", () => {
    const list = [chatTab(), closedTab(), filesTab(), a];
    expect(closeTab(list, ID, ID, [ID, "chat"]).active).toBe("chat");
    expect(closeTab(list, ID, ID, null).active).toBe("files");
  });

  test("the MRU fallback skips the closed tab and ids no longer open", () => {
    const list = [chatTab(), closedTab(), filesTab(), reportTab(), a, b];
    const r = closeTab(list, OTHER, OTHER, [OTHER, "gone", ID, "chat"]);
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed", "files", "report", ID]);
    expect(r.active).toBe(ID);
  });

  test("closing a background tab ignores the MRU list", () => {
    const list = [chatTab(), filesTab(), a, b];
    expect(closeTab(list, OTHER, ID, [OTHER, "chat"]).active).toBe(ID);
  });

  test("a non-closable tab is still a no-op with an MRU list", () => {
    const chat = chatTab();
    const list = [chat, a];
    expect(closeTab(list, "chat", "chat", ["chat", ID])).toEqual({ tabs: list, active: "chat" });
  });
});

describe("touchMru", () => {
  test("touchMru moves an id to the front, drops duplicates and caps the history", () => {
    expect(MRU_LIMIT).toBe(20);
    expect(touchMru(["chat", ID, OTHER], OTHER)).toEqual([OTHER, "chat", ID]);
    expect(touchMru([ID, "chat", ID], ID)).toEqual([ID, "chat"]);
    expect(touchMru(["a", "b", "c"], "d", 2)).toEqual(["d", "a"]);
  });

  test("touchMru tolerates a missing list and ignores a falsy id", () => {
    expect(touchMru(undefined, "chat")).toEqual(["chat"]);
    expect(touchMru(null, "chat")).toEqual(["chat"]);
    expect(touchMru(["chat"], null)).toEqual(["chat"]);
    expect(touchMru(["chat", ""], "")).toEqual(["chat"]);
    expect(touchMru(["chat"], undefined)).toEqual(["chat"]);
  });
});

describe("focusTab", () => {
  test("resolves a present id and nothing when absent", () => {
    const tabs = [cardTab(ID), cardTab(OTHER)];
    expect(focusTab(tabs, OTHER)).toBe(OTHER);
    expect(focusTab(tabs, "nope")).toBeNull();
    expect(focusTab(undefined, ID)).toBeNull();
  });
});

describe("reorderTabs", () => {
  const tabs = [cardTab("a"), cardTab("b"), cardTab("c")];

  test("moves a tab immutably and clamps out-of-range indexes", () => {
    const moved = reorderTabs(tabs, 0, 2);
    expect(tabsToIds(moved)).toEqual(["b", "c", "a"]);
    expect(tabsToIds(tabs)).toEqual(["a", "b", "c"]);
    expect(tabsToIds(reorderTabs(tabs, -5, 99))).toEqual(["b", "c", "a"]);
    expect(tabsToIds(reorderTabs(tabs, 99, -5))).toEqual(["c", "a", "b"]);
  });

  test("a same-position or junk move leaves the order alone", () => {
    expect(tabsToIds(reorderTabs(tabs, 1, 1))).toEqual(["a", "b", "c"]);
    expect(tabsToIds(reorderTabs(tabs, "x", "y"))).toEqual(["a", "b", "c"]);
    expect(reorderTabs([], 0, 1)).toEqual([]);
    expect(reorderTabs(undefined, 0, 1)).toEqual([]);
  });
});

describe("panelTabs", () => {
  const resolve = (id: string) =>
    id === ID ? { kind: "card", title: "Rework the drawer" } : id === "src/a.go" ? { kind: "file" } : id === "odd" ? { kind: "nope" } : null;

  test("the pinned prefix is Chat, Closed and Files with nothing saved or a stale saved list", () => {
    expect(panelTabs(undefined)).toEqual([chatTab(), closedTab(), filesTab(), reportTab()]);
    expect(panelTabs([])).toEqual([chatTab(), closedTab(), filesTab(), reportTab()]);
    expect(panelTabs(["chat"])).toEqual([chatTab(), closedTab(), filesTab(), reportTab()]);
  });

  test("a saved files id neither duplicates nor moves Files out of the pinned prefix", () => {
    const tabs = panelTabs([ID, "files", "src/a.go"], resolve);
    expect(tabsToIds(tabs)).toEqual(["chat", "closed", "files", "report", ID, "src/a.go"]);
    expect(tabs.filter((t) => t.id === "files")).toHaveLength(1);
  });

  test("Chat, Closed and Files lead, then file and card tabs in saved order; dead, unknown and repeat ids drop", () => {
    const tabs = panelTabs(["chat", ID, "dead", "files", "src/a.go", "odd", ID], resolve);
    expect(tabsToIds(tabs)).toEqual(["chat", "closed", "files", "report", ID, "src/a.go"]);
    expect(tabs.map((t) => t.kind)).toEqual(["chat", "closed", "files", "report", "card", "file"]);
    expect(tabs[4]).toEqual(cardTab(ID, "Rework the drawer"));
    expect(tabLabel(tabs[5])).toBe("a.go");
  });

  test("with only saved card/file tabs the strip is the pinned prefix plus them", () => {
    expect(panelTabs([ID])).toEqual([chatTab(), closedTab(), filesTab(), reportTab()]);
  });

  test("a live count reaches the pinned Closed tab and a persisted closed id neither duplicates nor overrides it", () => {
    expect(panelTabs([], undefined, { closed: 3 })).toEqual([chatTab(), closedTab(3), filesTab(), reportTab()]);
    const tabs = panelTabs(["closed", ID], resolve, { closed: 3 });
    expect(tabsToIds(tabs)).toEqual(["chat", "closed", "files", "report", ID]);
    expect(tabs.filter((t) => t.kind === "closed")).toHaveLength(1);
    expect(tabLabel(tabs[1])).toBe("Closed 3");
  });
});

describe("restoreTabs", () => {
  const resolve = (id: string) => (id === ID ? { kind: "card", title: "Rework the drawer" } : id === OTHER ? { kind: "card", title: "Seats" } : null);

  test("rebuilds live tabs behind Chat, Closed and Files and keeps the saved active tab", () => {
    const r = restoreTabs([ID, "dead", OTHER, ID], OTHER, resolve);
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed", "files", "report", ID, OTHER]);
    expect(r.active).toBe(OTHER);
  });

  test("a missing, dead or null active tab falls back to Chat", () => {
    expect(restoreTabs([ID, OTHER], "dead", resolve).active).toBe("chat");
    expect(restoreTabs(["chat"], null, resolve)).toEqual({ tabs: [chatTab(), closedTab(), filesTab(), reportTab()], active: "chat" });
    expect(restoreTabs(undefined)).toEqual({ tabs: [chatTab(), closedTab(), filesTab(), reportTab()], active: "chat" });
  });

  test("an active files tab restores beside the pinned prefix even when saved ids omitted it", () => {
    const r = restoreTabs(["chat"], "files", resolve);
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed", "files", "report"]);
    expect(r.active).toBe("files");
  });

  test("a saved closed tab restores active with the live count", () => {
    const r = restoreTabs(["closed"], "closed", undefined, { closed: 2 });
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed", "files", "report"]);
    expect(tabLabel(r.tabs[1])).toBe("Closed 2");
    expect(r.active).toBe("closed");
  });

  test("an untitled resolved card falls back to the short id label", () => {
    const r = restoreTabs([ID], null, () => ({ kind: "card" }));
    expect(tabLabel(r.tabs[4])).toBe("9b41c6e2");
  });
});

describe("tabKind", () => {
  test("names an open tab's kind and is null for anything else", () => {
    const tabs = [chatTab(), tabModel("files", "files"), cardTab(ID)];
    expect(tabKind(tabs, "chat")).toBe("chat");
    expect(tabKind(tabs, "files")).toBe("files");
    expect(tabKind(tabs, ID)).toBe("card");
    expect(tabKind(tabs, "dead")).toBeNull();
    expect(tabKind(undefined, "chat")).toBeNull();
  });
});

describe("tabStripHTML", () => {
  test("renders icon, label, close button, active class and data-id", () => {
    const chat = chatTab();
    const html = tabStripHTML([chat, cardTab(ID, "Rework"), cardTab(OTHER, "Seats")], OTHER, { chat: "replied" });
    expect(html).toContain(`class="tab-item pinned cue-replied" data-id="chat"`);
    expect(html).not.toContain(`data-close="chat"`);
    expect(html).toContain(`class="tab-item" data-id="${ID}"`);
    expect(html).toContain(`class="tab-item active" data-id="${OTHER}"`);
    expect(html).toContain("lucide-sticky-note");
    expect(html).toContain(`<span class="tab-label">Rework</span>`);
    expect(html).toContain(`aria-selected="false"`);
    expect(html).toContain(`aria-selected="true"`);
    expect(html).toContain(`data-close="${ID}"`);
    expect(html).toContain(`draggable="true"`);
    expect(html).toContain("×");
    expect(tabStripHTML([], null)).toBe("");
    expect(tabStripHTML(undefined)).toBe("");
  });

  test("the strip renders Files pinned with no close button and not draggable", () => {
    const html = tabStripHTML([chatTab(), closedTab(), filesTab()], null);
    expect(html).toContain(`class="tab-item pinned" data-id="files"`);
    expect(html).toContain(`lucide-files`);
    expect(html).not.toContain(`data-close="files"`);
    expect(html).toContain(`data-id="files" title="Files" role="tab" draggable="false"`);
  });

  test("the Report tab is pinned, active, carries chart-column and has no close button", () => {
    const html = tabStripHTML([reportTab()], "report");
    expect(html).toContain(`class="tab-item active pinned" data-id="report"`);
    expect(html).toContain(`lucide-chart-column`);
    expect(html).toContain(`<span class="tab-label">Report</span>`);
    expect(html).toContain(`draggable="false"`);
    expect(html).not.toContain(`data-close="report"`);
  });

  test("the closed tab is pinned with no close button", () => {
    const html = tabStripHTML([chatTab(), closedTab(4)], "closed");
    expect(html).toContain(`class="tab-item active pinned" data-id="closed"`);
    expect(html).toContain(`lucide-check`);
    expect(html).toContain(`<span class="tab-label">Closed 4</span>`);
    expect(html).toContain(`draggable="false"`);
    expect(html).not.toContain(`data-close="closed"`);
  });

  test("escapes hostile titles and drops the icon for an unknown kind", () => {
    const hostile = tabModel(ID, "card", `<img src=x onerror=alert(1)>`);
    const html = tabStripHTML([hostile], ID);
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).toContain("aria-label=\"Close &lt;img src=x onerror=alert(1)&gt;\"");

    const unknown = tabModel(OTHER, "unknown", "Custom");
    const plain = tabStripHTML([unknown], null);
    expect(plain).not.toContain("lucide-");
    expect(plain).toContain("386573dd");
  });
});

describe("tabsToIds", () => {
  test("maps tabs to their ids and tolerates no list", () => {
    expect(tabsToIds([cardTab(ID), cardTab(OTHER)])).toEqual([ID, OTHER]);
    expect(tabsToIds(undefined)).toEqual([]);
  });
});
