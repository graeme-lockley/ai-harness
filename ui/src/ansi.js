// ANSI SGR to linen-and-pine token classes. `ansiHTML` is chunk-safe: it returns the open SGR
// state (including an incomplete escape sequence) so a stream can be rendered chunk by chunk.
import { esc } from "./html";

const BASE = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"];

function cloneState(prev) {
  const s = prev && typeof prev === "object" ? prev : {};
  return {
    fg: typeof s.fg === "string" ? s.fg : "",
    bg: typeof s.bg === "string" ? s.bg : "",
    bold: s.bold === true,
    italic: s.italic === true,
    underline: s.underline === true,
    pending: typeof s.pending === "string" ? s.pending : "",
  };
}

function applySGR(params, state) {
  const parts = params === "" ? ["0"] : params.split(";");
  for (const part of parts) {
    const code = part === "" ? 0 : Number(part);
    if (!Number.isInteger(code)) continue;
    if (code === 0) {
      state.fg = "";
      state.bg = "";
      state.bold = false;
      state.italic = false;
      state.underline = false;
    } else if (code === 1) {
      state.bold = true;
    } else if (code === 3) {
      state.italic = true;
    } else if (code === 4) {
      state.underline = true;
    } else if (code >= 30 && code <= 37) {
      state.fg = BASE[code - 30];
    } else if (code >= 90 && code <= 97) {
      state.fg = `bright-${BASE[code - 90]}`;
    } else if (code >= 40 && code <= 47) {
      state.bg = BASE[code - 40];
    } else if (code >= 100 && code <= 107) {
      state.bg = `bright-${BASE[code - 100]}`;
    }
    // Unknown SGR codes are a no-op.
  }
}

function styleClasses(state) {
  const out = [];
  if (state.fg) out.push(`ansi-fg-${state.fg}`);
  if (state.bg) out.push(`ansi-bg-${state.bg}`);
  if (state.bold) out.push("ansi-bold");
  if (state.italic) out.push("ansi-italic");
  if (state.underline) out.push("ansi-underline");
  return out;
}

export function ansiHTML(text, prevState) {
  const state = cloneState(prevState);
  const input = state.pending + String(text ?? "");
  state.pending = "";
  let html = "";
  let buf = "";

  const flush = () => {
    if (!buf) return;
    const classes = styleClasses(state);
    const safe = esc(buf);
    html += classes.length ? `<span class="${classes.join(" ")}">${safe}</span>` : safe;
    buf = "";
  };

  for (let i = 0; i < input.length; i++) {
    const ch = input[i];
    if (ch !== "\x1b") {
      buf += ch;
      continue;
    }
    if (i + 1 >= input.length) {
      state.pending = input.slice(i);
      break;
    }
    if (input[i + 1] !== "[") {
      buf += ch;
      continue;
    }
    let j = i + 2;
    while (j < input.length && /[0-9;]/.test(input[j])) j++;
    if (j >= input.length) {
      state.pending = input.slice(i);
      break;
    }
    if (input[j] !== "m") {
      buf += input.slice(i, j + 1);
      i = j;
      continue;
    }
    flush();
    applySGR(input.slice(i + 2, j), state);
    i = j;
  }
  flush();
  return { html, state: { ...state } };
}
