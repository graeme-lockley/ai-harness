import { afterEach, describe, expect, test } from "bun:test";
import { DISCARD, dirty, guard, setAsk } from "../src/edits";

describe("dirty", () => {
  test("only an editing editor whose text differs from the saved card is dirty", () => {
    expect(dirty({ editing: false, text: "a", saved: "a" })).toBe(false);
    expect(dirty({ editing: true, text: "a", saved: "a" })).toBe(false);
    expect(dirty({ editing: true, text: "b", saved: "a" })).toBe(true);
    expect(dirty({ editing: true, text: "x", saved: undefined })).toBe(true);
  });
});

describe("guard", () => {
  const originalConfirm = globalThis.confirm;

  afterEach(() => {
    globalThis.confirm = originalConfirm;
    setAsk(null);
  });

  test("clean state leaves without asking", async () => {
    let asked = false;
    const ask = () => {
      asked = true;
      return false;
    };
    expect(await guard({ editing: false, text: "a", saved: "a" }, { ask })).toBe(true);
    expect(asked).toBe(false);
  });

  test("text equal to the saved card is not dirty", async () => {
    let asked = false;
    const ask = () => {
      asked = true;
      return false;
    };
    expect(await guard({ editing: true, text: "same", saved: "same" }, { ask })).toBe(true);
    expect(asked).toBe(false);
  });

  test("a dirty editor asks and a decline keeps the text", async () => {
    let message;
    const ask = async (m: string) => {
      message = m;
      return false;
    };
    expect(await guard({ editing: true, text: "changed", saved: "saved" }, { ask })).toBe(false);
    expect(message).toBe(DISCARD);
  });

  test("a dirty editor asks and an accept proceeds", async () => {
    let message;
    const ask = (m: string) => {
      message = m;
      return true;
    };
    expect(await guard({ editing: true, text: "changed", saved: "saved" }, { ask })).toBe(true);
    expect(message).toBe(DISCARD);
  });

  test("a card with no saved text is dirty once typed", async () => {
    let asked = false;
    const ask = () => {
      asked = true;
      return true;
    };
    expect(await guard({ editing: true, text: "x", saved: undefined }, { ask })).toBe(true);
    expect(asked).toBe(true);
  });

  test("setAsk swaps the default ask and clears back to the fallback", async () => {
    let message;
    setAsk(async (m: string) => {
      message = m;
      return true;
    });
    expect(await guard({ editing: true, text: "changed", saved: "saved" })).toBe(true);
    expect(message).toBe(DISCARD);
    setAsk(() => false);
    expect(await guard({ editing: true, text: "changed", saved: "saved" })).toBe(false);
  });

  test("guard falls back to window.confirm", async () => {
    const messages: string[] = [];
    globalThis.confirm = ((m?: string) => {
      messages.push(String(m));
      return false;
    }) as typeof globalThis.confirm;
    setAsk(null);
    expect(await guard({ editing: true, text: "changed", saved: "saved" })).toBe(false);
    expect(messages).toEqual([DISCARD]);
  });
});
