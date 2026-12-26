import { describe, expect, test } from "bun:test";
import { confirmHTML, confirmSpec } from "../src/confirm";
import { DISCARD } from "../src/edits";

describe("confirmSpec", () => {
  test("labels delete, restart and discard and marks the destructive ones", () => {
    const del = confirmSpec("delete", { title: "A draft" });
    expect(del).toEqual({
      title: "Delete draft",
      message: "Delete “A draft”? This cannot be undone.",
      confirmLabel: "Delete",
      danger: true,
    });
    const restart = confirmSpec("restart", { title: "Stuck card" });
    expect(restart).toEqual({
      title: "Restart card",
      message: "Restart “Stuck card” in its column?",
      confirmLabel: "Restart",
      danger: false,
    });
    const discard = confirmSpec("discard");
    expect(discard).toEqual({
      title: "Discard unsaved edits",
      message: DISCARD,
      confirmLabel: "Discard",
      danger: true,
    });
  });

  test("labels restart-harness and marks it dangerous", () => {
    const restart = confirmSpec("restart-harness");
    expect(restart).toEqual({
      title: "Restart and rebuild harness",
      message:
        "Stop the harness, pull, rebuild and start it again? Running cards and the project session will be interrupted.",
      confirmLabel: "Restart and rebuild",
      danger: true,
    });
    const html = confirmHTML(restart);
    expect(html).toContain(`class="danger"`);
    expect(html).toContain(">Restart and rebuild</button>");
  });

  test("a missing card falls back to a neutral title and an unknown action throws", () => {
    expect(confirmSpec("delete").message).toContain("this card");
    expect(() => confirmSpec("nope")).toThrow(/unknown confirmation/);
  });
});

describe("confirmHTML", () => {
  test("escapes a hostile title and renders the confirm label", () => {
    const spec = confirmSpec("delete", { title: `<img src=x onerror="alert(1)">` });
    const html = confirmHTML(spec);
    expect(html).toContain("&lt;img src=x onerror=&quot;alert(1)&quot;&gt;");
    expect(html).not.toContain("<img");
    expect(html).toContain(">Delete</button>");
    expect(html).toContain(`id="confirm-ok"`);
    expect(html).toContain(`class="danger"`);
  });

  test("a safe action has no danger class", () => {
    const html = confirmHTML(confirmSpec("restart", { title: "Card" }));
    expect(html).toContain(">Restart</button>");
    expect(html).not.toContain(`class="danger"`);
  });
});
