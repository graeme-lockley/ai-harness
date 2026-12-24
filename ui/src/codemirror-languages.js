// codemirror-languages.js owns the language id -> CodeMirror extension mapping.
// It is imported only by editor-entry.js so the parser packages stay inside the lazy
// public/editor.js chunk and out of public/app.js.
import { StreamLanguage } from "@codemirror/language";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import { html } from "@codemirror/lang-html";
import { css } from "@codemirror/lang-css";
import { python } from "@codemirror/lang-python";
import { markdown } from "@codemirror/lang-markdown";
import { go } from "@codemirror/lang-go";
import { rust } from "@codemirror/lang-rust";
import { sql } from "@codemirror/lang-sql";
import { cpp } from "@codemirror/lang-cpp";
import { shell } from "@codemirror/legacy-modes/mode/shell";
import { yaml } from "@codemirror/legacy-modes/mode/yaml";
import { toml } from "@codemirror/legacy-modes/mode/toml";

// extensionForLanguage returns the CodeMirror extensions for a language id.
// Unsupported or plaintext ids return an empty array.
export function extensionForLanguage(lang) {
  switch (lang) {
    case "javascript":
      return [javascript()];
    case "typescript":
      return [javascript({ typescript: true })];
    case "json":
      return [json()];
    case "html":
      return [html()];
    case "css":
      return [css()];
    case "python":
      return [python()];
    case "markdown":
      return [markdown()];
    case "go":
      return [go()];
    case "rust":
      return [rust()];
    case "shell":
      return [StreamLanguage.define(shell)];
    case "yaml":
      return [StreamLanguage.define(yaml)];
    case "toml":
      return [StreamLanguage.define(toml)];
    case "sql":
      return [sql()];
    case "c":
      return [cpp()];
    default:
      return [];
  }
}
