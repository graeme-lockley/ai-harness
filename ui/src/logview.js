// Pure, DOM-free model for the Log tab's Summary / Timeline view: persistence, toggle markup
// and body dispatch. `main.js` only wires clicks, storage and DOM repaints.
import { runState } from "./runs";
import { replyTurnHTML, transcriptHTML } from "./transcript";

export const LOG_VIEW_KEY = "harness:log-view";

// normalizeLogView keeps only the two known view words; missing, invalid or non-string values
// resolve to the Timeline default.
export function normalizeLogView(value) {
  return value === "summary" ? "summary" : "timeline";
}

export function loadLogView(storage = localStorage) {
  if (!storage) return "timeline";
  try {
    return normalizeLogView(storage.getItem(LOG_VIEW_KEY));
  } catch {
    return "timeline";
  }
}

export function saveLogView(view, storage = localStorage) {
  if (!storage) return;
  try {
    storage.setItem(LOG_VIEW_KEY, normalizeLogView(view));
  } catch {
    /* ignore disabled or full storage: the view still works for this page */
  }
}

// logViewToggleHTML returns the segmented control only for transcript logs; terminal text,
// an empty format and Raw never show it.
export function logViewToggleHTML(view, format) {
  if (format !== "transcript") return "";
  const active = normalizeLogView(view);
  const button = (name, label) => {
    const on = active === name;
    return `<button class="log-view-btn${on ? " active" : ""}" type="button" data-log-view="${name}" aria-pressed="${on ? "true" : "false"}">${label}</button>`;
  };
  return button("summary", "Summary") + button("timeline", "Timeline");
}

// logViewBodyHTML dispatches Summary to the shared answer-only turn builder and Timeline to the
// existing transcript rows. Summary never emits Chat's user bubble or answer actions.
export function logViewBodyHTML(view, entries, run, opts = {}) {
  const options = opts || {};
  if (normalizeLogView(view) === "summary") {
    return replyTurnHTML(entries, run, {
      ...options,
      live: runState(run) === "live",
      openLiveWork: true,
      actions: false,
    });
  }
  return transcriptHTML(entries, options);
}
