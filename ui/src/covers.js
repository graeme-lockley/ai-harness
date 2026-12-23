// Pure extraction for the doing-card cover and live log ribbon. No DOM and no markup:
// `html.js` escapes these strings into the cover shell and `main.js` wires fetch/stream.

function section(body, name) {
  const lines = String(body ?? "").split(/\r?\n/);
  const head = new RegExp(`^##\\s+${name}\\s*$`, "i");
  const start = lines.findIndex((l) => head.test(l));
  if (start < 0) return null;
  const out = [];
  for (let i = start + 1; i < lines.length; i++) {
    if (/^#{1,6}\s/.test(lines[i])) break;
    out.push(lines[i]);
  }
  return out;
}

// taskGraph extracts the fenced mermaid source inside the `## Task graph` section, verbatim.
// A mermaid block under another heading is not a cover; a missing or unclosed fence is null.
export function taskGraph(body) {
  const lines = section(body, "Task graph");
  if (!lines) return null;
  for (let i = 0; i < lines.length; i++) {
    if (!/^\s*```\s*mermaid\s*$/i.test(lines[i])) continue;
    const src = [];
    for (let j = i + 1; j < lines.length; j++) {
      if (/^\s*```\s*$/.test(lines[j])) return src.join("\n");
      src.push(lines[j]);
    }
    return null;
  }
  return null;
}

// taskProgress counts `- [x]`/`- [X]` done and `- [ ]` open checkboxes under `## Tasks`.
// A missing section or a section with no checklist items has no progress.
export function taskProgress(body) {
  const lines = section(body, "Tasks");
  if (!lines) return null;
  let done = 0;
  let total = 0;
  for (const line of lines) {
    const m = line.match(/^\s*-\s+\[([ xX])\]/);
    if (!m) continue;
    total++;
    if (m[1].toLowerCase() === "x") done++;
  }
  return total ? { done, total } : null;
}

// lastLogLine is the last non-empty line of a log, clipped to max characters with `…`.
export function lastLogLine(content, { max = 80 } = {}) {
  const lines = String(content ?? "").split(/\r?\n/);
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i].trim();
    if (!line) continue;
    return line.length > max ? `${line.slice(0, max)}…` : line;
  }
  return null;
}

// appendTail keeps the last max characters of prev + chunk, bounding the ribbon buffer.
export function appendTail(prev, chunk, { max = 8192 } = {}) {
  const s = String(prev ?? "") + String(chunk ?? "");
  return s.length > max ? s.slice(s.length - max) : s;
}
