import { depMatch } from "./html.js";

// harnessTouch(entry) -> {verb, ref} | null
// For a tool entry, read args.command (or the first string arg) and recognize:
// harness card new|submit|edit
// harness answer <card>
// harness restart <card>
// harness move <card>
// The card ref is the first token after the subcommand/verb (null for card new).
// show, delete, check and reorder are not touches.
export function harnessTouch(entry) {
  if (!entry || entry.kind !== "tool") return null;

  let cmd = "";
  if (entry.args && typeof entry.args === "object") {
    if (typeof entry.args.command === "string") {
      cmd = entry.args.command;
    } else {
      for (const val of Object.values(entry.args)) {
        if (typeof val === "string") {
          cmd = val;
          break;
        }
      }
    }
  }

  cmd = cmd.trim();
  if (!cmd) return null;

  // Split into tokens handling basic whitespace
  const tokens = cmd.split(/\s+/);
  // Must start with harness or ./harness or .../harness or bin/harness
  const harnessIndex = tokens.findIndex((t) => /(^|\/)harness$/.test(t));
  if (harnessIndex === -1) return null;

  const sub = tokens.slice(harnessIndex + 1);
  if (!sub.length) return null;

  // 1. harness card new|submit|edit [<card>]
  if (sub[0] === "card") {
    const action = sub[1];
    if (action === "new") {
      return { verb: "card new", ref: null };
    }
    if (action === "submit" || action === "edit") {
      const ref = sub[2] || null;
      return { verb: `card ${action}`, ref };
    }
    return null;
  }

  // 2. harness answer <card>
  if (sub[0] === "answer") {
    const ref = sub[1] || null;
    return { verb: "answer", ref };
  }

  // 3. harness restart <card>
  if (sub[0] === "restart") {
    const ref = sub[1] || null;
    return { verb: "restart", ref };
  }

  // 4. harness move <card>
  if (sub[0] === "move") {
    const ref = sub[1] || null;
    return { verb: "move", ref };
  }

  return null;
}

// touchesWithin(touches, pushAt, {windowMs = 5000})
// Returns touches with `at` within windowMs of pushAt.
// pushAt and touch.at can be ISO strings or timestamps (ms).
export function touchesWithin(touches = [], pushAt = Date.now(), { windowMs = 5000 } = {}) {
  if (!Array.isArray(touches) || touches.length === 0) return [];
  const pushMs = typeof pushAt === "number" ? pushAt : Date.parse(String(pushAt));
  if (Number.isNaN(pushMs)) return [];

  return touches.filter((t) => {
    if (!t || !t.at) return false;
    const tMs = typeof t.at === "number" ? t.at : Date.parse(String(t.at));
    if (Number.isNaN(tMs)) return false;
    // Touch must have occurred before or around pushAt within windowMs
    const diff = Math.abs(pushMs - tMs);
    return diff <= windowMs;
  });
}

// resolveTouch(touch, index) -> resolved card id via depMatch
// For `card new`, ref is null, so caller resolves against snapshot id-set diff.
export function resolveTouch(touch, index = new Map()) {
  if (!touch || !touch.ref) return null;
  const [resolvedId] = depMatch(touch.ref, index);
  return resolvedId || null;
}

// pulseClass(reducedMotion) -> "pulse" / "pulse-outline"
export function pulseClass(reducedMotion = false) {
  return reducedMotion ? "pulse-outline" : "pulse";
}
