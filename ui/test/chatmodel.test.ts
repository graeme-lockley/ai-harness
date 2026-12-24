import { describe, expect, test } from "bun:test";
import { chatModelOptionsHTML, chatModelState } from "../src/chatmodel";

describe("chatModelState", () => {
  test("chatModelState lists configured models in order and mirrors the current model", () => {
    expect(chatModelState(["fast", "reasoning"], "reasoning")).toEqual({
      hidden: false,
      value: "reasoning",
      options: [
        { value: "fast", label: "fast", disabled: false },
        { value: "reasoning", label: "reasoning", disabled: false },
      ],
    });
  });

  test("chatModelState keeps a current model the config does not list as an option", () => {
    expect(chatModelState(["fast"], "legacy")).toEqual({
      hidden: false,
      value: "legacy",
      options: [
        { value: "legacy", label: "legacy", disabled: false },
        { value: "fast", label: "fast", disabled: false },
      ],
    });
  });

  test("chatModelState offers a disabled default placeholder when the current model is empty", () => {
    expect(chatModelState(["fast", "reasoning"], "")).toEqual({
      hidden: false,
      value: "",
      options: [
        { value: "", label: "default", disabled: true },
        { value: "fast", label: "fast", disabled: false },
        { value: "reasoning", label: "reasoning", disabled: false },
      ],
    });
  });

  test("chatModelState hides the control when nothing is configured and no model is current", () => {
    expect(chatModelState([], "")).toEqual({ hidden: true, value: "", options: [] });
    expect(chatModelState(null, null)).toEqual({ hidden: true, value: "", options: [] });
  });

  test("chatModelState tolerates missing or malformed models and current", () => {
    expect(chatModelState(undefined, 42)).toEqual({ hidden: true, value: "", options: [] });
    expect(chatModelState(["fast", "", 7, null, "fast", "reasoning"], 7)).toEqual({
      hidden: false,
      value: "",
      options: [
        { value: "", label: "default", disabled: true },
        { value: "fast", label: "fast", disabled: false },
        { value: "reasoning", label: "reasoning", disabled: false },
      ],
    });
    expect(chatModelState("fast", "fast")).toEqual({
      hidden: false,
      value: "fast",
      options: [{ value: "fast", label: "fast", disabled: false }],
    });
  });
});

describe("chatModelOptionsHTML", () => {
  test("chatModelOptionsHTML escapes values and labels and marks disabled placeholders", () => {
    const html = chatModelOptionsHTML([
      { value: "", label: "default", disabled: true },
      { value: `a"b&<c>`, label: `x&y<z>"`, disabled: false },
    ]);
    expect(html).toBe(
      `<option value="" disabled>default</option><option value="a&quot;b&amp;&lt;c&gt;">x&amp;y&lt;z&gt;&quot;</option>`,
    );
  });
});
