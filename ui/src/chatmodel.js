// Pure state and option markup for the Chat header's model select.
import { esc } from "./html";

export function chatModelState(models, current) {
  const names = [];
  for (const name of Array.isArray(models) ? models : []) {
    if (typeof name === "string" && name && !names.includes(name)) names.push(name);
  }
  const cur = typeof current === "string" ? current : "";
  const options = names.map((name) => ({ value: name, label: name, disabled: false }));
  if (cur && !names.includes(cur)) {
    options.unshift({ value: cur, label: cur, disabled: false });
  }
  if (options.length === 0) {
    return { hidden: true, value: "", options: [] };
  }
  if (!cur) {
    options.unshift({ value: "", label: "default", disabled: true });
    return { hidden: false, value: "", options };
  }
  return { hidden: false, value: cur, options };
}

export function chatModelOptionsHTML(options) {
  return options
    .map((option) => {
      const disabled = option.disabled ? " disabled" : "";
      return `<option value="${esc(option.value)}"${disabled}>${esc(option.label)}</option>`;
    })
    .join("");
}
