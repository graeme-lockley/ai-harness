// One inline notice that fades itself out. The element and timer functions are arguments, so
// the fade is proved with an injected timer instead of a four-second sleep.
const timers = new WeakMap();

export function showNotice(el, message, { ms = 4000, timer = setTimeout, clear = clearTimeout } = {}) {
  const prev = timers.get(el);
  if (prev !== undefined) clear(prev);
  el.textContent = message;
  el.hidden = false;
  el.className = "notice err";
  const handle = timer(() => {
    el.hidden = true;
    timers.delete(el);
  }, ms);
  timers.set(el, handle);
  return handle;
}
