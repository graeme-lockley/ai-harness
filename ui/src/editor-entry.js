// editor-entry.js is the coverage-exempt CodeMirror entry point bundled into public/editor.js.
// It bundles CodeMirror 6 with explicit language extensions and search.
import { basicSetup, EditorView } from "codemirror";
import { EditorState, Compartment } from "@codemirror/state";
import { openSearchPanel } from "@codemirror/search";
import { extensionForLanguage } from "./codemirror-languages.js";

const languageCompartment = new Compartment();
const readOnlyCompartment = new Compartment();

export function createEditor(parent, { content = "", language = "plaintext", readOnly = false, onUpdate = null }) {
  const updateListener = EditorView.updateListener.of((update) => {
    if (update.docChanged && typeof onUpdate === "function") {
      onUpdate(update.state.doc.toString());
    }
  });

  const state = EditorState.create({
    doc: content,
    extensions: [
      basicSetup,
      languageCompartment.of(extensionForLanguage(language)),
      readOnlyCompartment.of(EditorState.readOnly.of(Boolean(readOnly))),
      updateListener,
      EditorView.theme({
        "&": { height: "100%", fontSize: "13px" },
        ".cm-scroller": { overflow: "auto" },
      }),
    ],
  });

  const view = new EditorView({
    state,
    parent,
  });

  return {
    getValue: () => view.state.doc.toString(),
    setValue: (text) => {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: text },
      });
    },
    setReadOnly: (ro) => {
      view.dispatch({
        effects: readOnlyCompartment.reconfigure(EditorState.readOnly.of(Boolean(ro))),
      });
    },
    focus: () => view.focus(),
    destroy: () => view.destroy(),
    search: () => openSearchPanel(view),
  };
}

export default { createEditor };
