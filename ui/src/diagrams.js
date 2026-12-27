// Mermaid rendering for card diagrams. The loader is injected so tests can drive parse,
// render and failure paths without the 3.5 MB library; makeDiagrams memoises the promise so
// Mermaid is loaded at most once and only when the root actually contains a pre.mermaid.
export function makeDiagrams(load, { quiet = false } = {}) {
  let loading;
  const claimed = new WeakSet();
  const loadOnce = () => {
    if (!loading) loading = Promise.resolve().then(load);
    return loading;
  };

  return async function renderDiagrams(root) {
    // cardViewsHTML hides panes with the hidden attribute; a future CSS-class-only hider must
    // update this filter or diagrams inside it would render before their pane is shown.
    const pres = Array.from(root.querySelectorAll("pre.mermaid")).filter(
      (pre) => !pre.hasAttribute("data-processed") && !pre.closest("[hidden]") && !claimed.has(pre),
    );
    if (!pres.length) return;
    // Claim accepted nodes before the first await so overlapping renders parse each node once;
    // skipped nodes stay unclaimed and render when their pane is revealed later.
    for (const pre of pres) claimed.add(pre);

    const showError = (pre, heading, why) => {
      if (quiet) {
        pre.remove();
        return;
      }
      const box = document.createElement("div");
      box.className = "mermaid-error";
      const msg = document.createElement("strong");
      msg.textContent = heading;
      const detail = document.createElement("pre");
      detail.textContent = why;
      const code = document.createElement("pre");
      code.textContent = pre.textContent;
      box.append(msg, detail, code);
      pre.replaceWith(box);
    };

    let mermaid;
    try {
      mermaid = await loadOnce();
    } catch (e) {
      for (const pre of pres) showError(pre, "Diagram renderer unavailable", String(e?.message || e));
      return;
    }

    const ok = [];
    for (const pre of pres) {
      const src = pre.textContent;
      try {
        await mermaid.parse(src);
        ok.push(pre);
      } catch (e) {
        showError(pre, "Diagram does not parse", String(e?.message || e));
      }
    }
    if (ok.length) mermaid.run({ nodes: ok }).catch(() => {});
  };
}
