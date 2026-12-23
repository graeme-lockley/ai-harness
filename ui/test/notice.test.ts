import { describe, expect, test } from "bun:test";
import { showNotice } from "../src/notice";

describe("showNotice", () => {
  test("a notice shows, then hides when its timer fires", () => {
    const el = document.createElement("span");
    el.hidden = true;
    let fire: (() => void) | undefined;
    const calls: number[] = [];
    const handle = showNotice(el, "pool failed", {
      ms: 1234,
      timer: (fn: () => void, ms: number) => {
        fire = fn;
        calls.push(ms);
        return "t1";
      },
      clear: () => {},
    });
    expect(el.textContent).toBe("pool failed");
    expect(el.hidden).toBe(false);
    expect(el.className).toBe("notice err");
    expect(calls).toEqual([1234]);
    expect(handle).toBe("t1");
    fire!();
    expect(el.hidden).toBe(true);
  });

  test("a second notice cancels the first timer", () => {
    const el = document.createElement("span");
    const cleared: unknown[] = [];
    let n = 0;
    const timer = () => `t${++n}`;
    const clear = (h: unknown) => cleared.push(h);
    showNotice(el, "first", { timer, clear });
    showNotice(el, "second", { timer, clear });
    expect(cleared).toEqual(["t1"]);
    expect(el.textContent).toBe("second");
    expect(el.hidden).toBe(false);
  });

  test("a notice uses the default timer and delay", async () => {
    const el = document.createElement("span");
    showNotice(el, "gone", { ms: 1 });
    expect(el.hidden).toBe(false);
    await new Promise((r) => setTimeout(r, 20));
    expect(el.hidden).toBe(true);
  });
});
