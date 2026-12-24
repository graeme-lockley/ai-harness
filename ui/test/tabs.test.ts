import { describe, expect, test } from "bun:test";
import {
  CLOSED_ID,
  KINDS,
  chatTab,
  closeTab,
  closedTab,
  focusTab,
  openTab,
  panelTabs,
  reorderTabs,
  restoreTabs,
  tabKind,
  tabLabel,
  tabModel,
  tabStripHTML,
  tabsToIds,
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

  test("Chat and Closed lead, then Files, file and card tabs in saved order; dead, unknown and repeat ids drop", () => {
    const tabs = panelTabs(["chat", ID, "dead", "files", "src/a.go", "odd", ID], resolve);
    expect(tabsToIds(tabs)).toEqual(["chat", "closed", ID, "files", "src/a.go"]);
    expect(tabs.map((t) => t.kind)).toEqual(["chat", "closed", "card", "files", "file"]);
    expect(tabs[2]).toEqual(cardTab(ID, "Rework the drawer"));
    expect(tabLabel(tabs[4])).toBe("a.go");
  });

  test("with nothing saved the strip is Chat and Closed alone", () => {
    expect(panelTabs(undefined)).toEqual([chatTab(), closedTab()]);
    expect(panelTabs([ID])).toEqual([chatTab(), closedTab()]);
  });

  test("a live count reaches the pinned Closed tab and a persisted closed id neither duplicates nor overrides it", () => {
    expect(panelTabs([], undefined, { closed: 3 })).toEqual([chatTab(), closedTab(3)]);
    const tabs = panelTabs(["closed", ID], resolve, { closed: 3 });
    expect(tabsToIds(tabs)).toEqual(["chat", "closed", ID]);
    expect(tabs.filter((t) => t.kind === "closed")).toHaveLength(1);
    expect(tabLabel(tabs[1])).toBe("Closed 3");
  });
});

describe("restoreTabs", () => {
  const resolve = (id: string) => (id === ID ? { kind: "card", title: "Rework the drawer" } : id === OTHER ? { kind: "card", title: "Seats" } : null);

  test("rebuilds live tabs behind Chat and Closed and keeps the saved active tab", () => {
    const r = restoreTabs([ID, "dead", OTHER, ID], OTHER, resolve);
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed", ID, OTHER]);
    expect(r.active).toBe(OTHER);
  });

  test("a missing, dead or null active tab falls back to Chat", () => {
    expect(restoreTabs([ID, OTHER], "dead", resolve).active).toBe("chat");
    expect(restoreTabs(["chat"], null, resolve)).toEqual({ tabs: [chatTab(), closedTab()], active: "chat" });
    expect(restoreTabs(undefined)).toEqual({ tabs: [chatTab(), closedTab()], active: "chat" });
  });

  test("a saved closed tab restores active with the live count", () => {
    const r = restoreTabs(["closed"], "closed", undefined, { closed: 2 });
    expect(tabsToIds(r.tabs)).toEqual(["chat", "closed"]);
    expect(tabLabel(r.tabs[1])).toBe("Closed 2");
    expect(r.active).toBe("closed");
  });

  test("an untitled resolved card falls back to the short id label", () => {
    const r = restoreTabs([ID], null, () => ({ kind: "card" }));
    expect(tabLabel(r.tabs[2])).toBe("9b41c6e2");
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
