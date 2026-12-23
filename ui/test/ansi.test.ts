import { describe, expect, test } from "bun:test";
import { ansiHTML } from "../src/ansi";

const ESC = "\x1b";

describe("ansiHTML", () => {
  test("leaves plain text alone and escapes <, > and &", () => {
    const out = ansiHTML("a < b & c > d");
    expect(out.html).toBe("a &lt; b &amp; c &gt; d");
    expect(out.state.fg).toBe("");
    expect(ansiHTML(undefined).html).toBe("");
  });

  test("maps every basic and bright foreground colour to a token class", () => {
    const base = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"];
    for (let i = 0; i < 8; i++) {
      expect(ansiHTML(`${ESC}[${30 + i}m${base[i]}`).html).toContain(`class="ansi-fg-${base[i]}"`);
      expect(ansiHTML(`${ESC}[${90 + i}m${base[i]}`).html).toContain(`class="ansi-fg-bright-${base[i]}"`);
    }
  });

  test("maps every basic and bright background colour to a token class", () => {
    const base = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"];
    for (let i = 0; i < 8; i++) {
      expect(ansiHTML(`${ESC}[${40 + i}m${base[i]}`).html).toContain(`class="ansi-bg-${base[i]}"`);
      expect(ansiHTML(`${ESC}[${100 + i}m${base[i]}`).html).toContain(`class="ansi-bg-bright-${base[i]}"`);
    }
  });

  test("combines bold, italic, underline and colours", () => {
    const out = ansiHTML(`${ESC}[1;3;4;31;44mstyled${ESC}[0mplain`);
    expect(out.html).toContain(`class="ansi-fg-red ansi-bg-blue ansi-bold ansi-italic ansi-underline"`);
    expect(out.html).toContain("styled</span>plain");
    expect(out.state.bold).toBe(false);
    expect(out.state.fg).toBe("");
  });

  test("reset supports empty parameters and clears all open styles", () => {
    const out = ansiHTML(`${ESC}[1;31mred${ESC}[mplain`);
    expect(out.html).toBe(`<span class="ansi-fg-red ansi-bold">red</span>plain`);
    expect(out.state).toEqual({ fg: "", bg: "", bold: false, italic: false, underline: false, pending: "" });
  });

  test("unknown SGR codes are a no-op", () => {
    const out = ansiHTML(`${ESC}[31m${ESC}[99mred`);
    expect(out.html).toBe(`<span class="ansi-fg-red">red</span>`);
    expect(out.state.fg).toBe("red");
  });

  test("carries open styles across chunks", () => {
    const first = ansiHTML(`${ESC}[32mgreen `);
    expect(first.html).toBe(`<span class="ansi-fg-green">green </span>`);
    const second = ansiHTML("still green", first.state);
    expect(second.html).toBe(`<span class="ansi-fg-green">still green</span>`);
    expect(second.state.fg).toBe("green");
    const reset = ansiHTML(`${ESC}[0mplain`, second.state);
    expect(reset.html).toBe("plain");
  });

  test("buffers a dangling escape at a chunk boundary and resumes it", () => {
    const partial = ansiHTML(`${ESC}[31`);
    expect(partial.html).toBe("");
    expect(partial.state.pending).toBe(`${ESC}[31`);
    const rest = ansiHTML("mred", partial.state);
    expect(rest.html).toBe(`<span class="ansi-fg-red">red</span>`);
    expect(rest.state.pending).toBe("");

    const lone = ansiHTML("before\x1b");
    expect(lone.html).toBe("before");
    expect(lone.state.pending).toBe("\x1b");
    expect(ansiHTML("[1mbold", lone.state).html).toBe(`<span class="ansi-bold">bold</span>`);
  });

  test("emits unknown escape forms literally instead of swallowing them", () => {
    expect(ansiHTML(`a${ESC}Xb`).html).toBe(`a${ESC}Xb`);
    expect(ansiHTML(`a${ESC}[2Jb`).html).toBe(`a${ESC}[2Jb`);
  });

  test("handles empty parameter segments and non-object previous state", () => {
    expect(ansiHTML(`${ESC}[;31mred`, "nope").html).toContain("ansi-fg-red");
    expect(ansiHTML(`${ESC}[999mok`).html).toBe("ok");
  });
});
