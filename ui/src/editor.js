import { extOf, languageFor } from "./filetab.js";

// editorSpec determines the language key and read-only flag for a session file.
export function editorSpec(file = {}, { readOnly = false } = {}) {
  const ext = extOf(file.path || "");
  const lang = languageFor(ext);
  const readOnlyFlag = Boolean(readOnly || file.binary || file.truncated);
  return {
    language: lang,
    readOnly: readOnlyFlag,
  };
}

// editorKind decides which CodeMirror mount a file tab mode needs:
// "edit" for the editable view, "readonly" for formatted source files,
// and null for rendered markdown or non-editor views.
export function editorKind(mode, path = "") {
  if (mode === "edit") return "edit";
  if (mode === "formatted" && languageFor(extOf(path)) !== "markdown") return "readonly";
  return null;
}

// makeEditor creates a memoised editor manager that loads the lazy chunk once.
export function makeEditor(loadEditor) {
  let loading = null;
  const loadOnce = () => {
    if (!loading) loading = Promise.resolve().then(loadEditor);
    return loading;
  };

  return {
    async open(el, { file = {}, onUpdate = null, readOnly = false } = {}) {
      const spec = editorSpec(file, { readOnly });
      let bundle;
      try {
        bundle = await loadOnce();
      } catch (err) {
        // Render fallback textarea on chunk failure
        const ta = document.createElement("textarea");
        ta.className = "filetab-fallback-editor";
        ta.value = file.content || "";
        if (spec.readOnly) ta.readOnly = true;
        if (typeof onUpdate === "function") {
          ta.addEventListener("input", () => onUpdate(ta.value));
        }
        el.replaceChildren(ta);
        return {
          getValue: () => ta.value,
          setValue: (val) => { ta.value = val; },
          setReadOnly: (ro) => { ta.readOnly = Boolean(ro); },
          focus: () => ta.focus(),
          destroy: () => ta.remove(),
          search: () => {},
        };
      }

      const create = bundle.createEditor || (bundle.default && bundle.default.createEditor);
      // The code-view markup is the pre-mount fallback, so clear it before the editor appends.
      el.replaceChildren();
      return create(el, {
        content: file.content || "",
        language: spec.language,
        readOnly: spec.readOnly,
        onUpdate,
      });
    },
  };
}
