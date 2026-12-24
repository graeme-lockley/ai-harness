import { describe, expect, test } from "bun:test";
import { columnInfoHTML, infoRect } from "../src/columninfo";

const cardRef = (id: string) => ({ id, title: id, priority: "normal" });

describe("columnInfoHTML", () => {
  test("renders a full definition: head, action, gates, publish, rework and next", () => {
    const html = columnInfoHTML(
      {
        id: "build",
        publish: "land",
        wip: 2,
        full: true,
        ready: [cardRef("a"), cardRef("b")],
        doing: [],
        done: [],
        published: [],
        definition: {
          description: "Build the card on its branch.",
          action: {
            type: "agent",
            description: "Run the build agent.",
            prompt: "prompts/build.md",
            budget: "45m",
            timeout: "60m",
            escalation: [
              { attempts: 3, model: "fast", description: "fast first" },
              { attempts: 1, model: "reasoning", description: "reasoning when stuck" },
            ],
          },
          gates: [
            {
              id: "shape",
              type: "card",
              description: "Plan is complete.",
              require: { fields: ["title", "board"], sections: ["Scope"], checklists: ["Tasks"], closed: [], resolved: [] },
            },
            {
              id: "tests",
              type: "command",
              description: "The suite passes.",
              run: "go test ./...",
              timeout: "5m",
            },
            {
              id: "approve",
              type: "human",
              description: "A person signs off.",
              prompt: "Looks good?",
            },
            {
              id: "judge",
              type: "llm",
              description: "A model reads the diff.",
              model: "reasoning",
              prompt: "Review the diff.",
            },
          ],
          publish: {
            type: "land",
            description: "Fast-forward main.",
            run: "git merge --ff-only",
            timeout: "2m",
            prompt: "publish.md",
          },
          rework: { column: "build", limit: 1 },
          next: [
            { column: "review", when: "all gates pass" },
            { column: "land" },
          ],
        },
      },
      { entry: true },
    );

    expect(html).toContain(`<span class="ci-name">Build</span>`);
    expect(html).toContain(`aria-label="entry"`);
    expect(html).toContain("lucide-log-in");
    expect(html).toContain(`aria-label="land"`);
    expect(html).toContain("lucide-git-merge");
    expect(html).toContain(`<span class="ci-wip limit">2 / 2</span>`);
    expect(html).toContain(`<p class="ci-desc">Build the card on its branch.</p>`);

    expect(html).toContain(`class="ci-h ci-ic-agent"`);
    expect(html).toContain("lucide-sparkles");
    expect(html).toContain(">Agent</h3>");
    expect(html).toContain(`<p class="ci-lead">Run the build agent.</p>`);
    expect(html).toContain(`prompt <span class="ci-mono">prompts/build.md</span>`);
    expect(html).toContain(`budget <span class="ci-mono">45m</span>`);
    expect(html).toContain(`timeout <span class="ci-mono">60m</span>`);
    expect(html).toContain(`attempts <span class="ci-mono">4</span>`);
    expect(html).toContain(`<ol class="ci-ladder">`);
    expect(html).toContain(`attempts 1–3 → <span class="ci-model">fast</span>`);
    expect(html).toContain(`<p class="ci-rung-desc">fast first</p>`);
    expect(html).toContain(`attempts 4 → <span class="ci-model">reasoning</span>`);
    expect(html).toContain(`<p class="ci-rung-desc">reasoning when stuck</p>`);

    expect(html).toContain(`class="ci-gate ci-gate-card"`);
    expect(html).toContain(`fields: title, board`);
    expect(html).toContain(`sections: Scope`);
    expect(html).toContain(`checklists: Tasks`);
    expect(html).not.toContain(`closed:`);
    expect(html).toContain(`class="ci-gate ci-gate-command"`);
    expect(html).toContain(`<span class="ci-gate-time">timeout 5m</span>`);
    expect(html).toContain(`run <span class="ci-mono">go test ./...</span>`);
    expect(html).toContain(`class="ci-gate ci-gate-human"`);
    expect(html).toContain(`prompt <span class="ci-mono">Looks good?</span>`);
    expect(html).toContain(`class="ci-gate ci-gate-llm"`);
    expect(html).toContain(`model <span class="ci-mono">reasoning</span>`);
    expect(html).toContain(`prompt <span class="ci-mono">Review the diff.</span>`);

    expect(html).toContain(`Publish Land</h3>`);
    expect(html).toContain(`<p class="ci-lead">Fast-forward main.</p>`);
    expect(html).toContain(`run <span class="ci-mono">git merge --ff-only</span>`);
    expect(html).toContain(`timeout <span class="ci-mono">2m</span>`);
    expect(html).toContain(`prompt <span class="ci-mono">publish.md</span>`);
    expect(html).toContain(`Rework</h3>`);
    expect(html).toContain(`Build <span class="ci-mono">limit 1</span>`);
    expect(html).toContain(`<code class="ci-when">all gates pass</code>`);
    expect(html).toContain(`<li>Land</li>`);
    expect(html).not.toContain("undefined");
    expect(html).not.toContain("null");
  });

  test("command and human actions render only their own fields", () => {
    const command = columnInfoHTML({
      id: "pr",
      definition: {
        action: { type: "command", run: "gh pr open", timeout: "30s" },
        gates: [],
      },
    });
    expect(command).toContain(`class="ci-h ci-ic-command"`);
    expect(command).toContain("lucide-terminal");
    expect(command).toContain(`run <span class="ci-mono">gh pr open</span>`);
    expect(command).toContain(`timeout <span class="ci-mono">30s</span>`);
    expect(command).not.toContain(`class="ci-ladder"`);

    const human = columnInfoHTML({
      id: "release",
      definition: { action: { type: "human", prompt: "Release the card." }, gates: [] },
    });
    expect(human).toContain(`class="ci-h ci-ic-human"`);
    expect(human).toContain("lucide-hand");
    expect(human).toContain(`prompt <span class="ci-mono">Release the card.</span>`);
    expect(human).not.toContain(`run <span`);
    expect(human).not.toContain(`attempts <span`);
  });

  test("agent without a ladder shows the declared attempts or defaults to one", () => {
    const plain = columnInfoHTML({
      id: "build",
      definition: { action: { type: "agent", attempts: 0 }, gates: [] },
    });
    expect(plain).toContain(`attempts <span class="ci-mono">1</span>`);
    expect(plain).not.toContain(`class="ci-ladder"`);
    expect(plain).not.toContain(`budget <span`);
    expect(plain).not.toContain(`timeout <span`);
    expect(plain).not.toContain(`prompt <span`);

    const declared = columnInfoHTML({
      id: "build",
      definition: { action: { type: "agent", attempts: 3, description: "Three tries." }, gates: [] },
    });
    expect(declared).toContain(`attempts <span class="ci-mono">3</span>`);
    expect(declared).toContain(`<p class="ci-lead">Three tries.</p>`);
  });

  test("publish keep has no detail and no land mark", () => {
    const html = columnInfoHTML({
      id: "build",
      wip: 1,
      publish: "keep",
      ready: [cardRef("a")],
      definition: { publish: { type: "keep" }, gates: [] },
    });
    expect(html).toContain(`Publish Keep</h3>`);
    expect(html).not.toContain("lucide-git-merge");
    expect(html).not.toContain(`class="ci-lead"`);
    expect(html).not.toContain(`run <span`);
    expect(html).not.toContain(`prompt <span`);
  });

  test("omissions: a bare column renders the head and no gates, never undefined", () => {
    const html = columnInfoHTML({ id: "empty", gateSummary: () => "no gates" });
    expect(html).toContain(`<span class="ci-name">Empty</span>`);
    expect(html).toContain(`<span class="ci-wip">0 / ∞</span>`);
    expect(html).toContain(`<p class="ci-none">no gates</p>`);
    expect(html).not.toContain(`class="ci-desc"`);
    expect(html).not.toContain(`class="ci-action"`);
    expect(html).not.toContain(`class="ci-publish"`);
    expect(html).not.toContain(`class="ci-rework"`);
    expect(html).not.toContain(`class="ci-next"`);
    expect(html).not.toContain("undefined");
    expect(html).not.toContain("null");
  });

  test("omissions: missing descriptions and optional detail collapse cleanly", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        action: {
          type: "agent",
          escalation: [{ attempts: 1, model: "fast" }],
        },
        gates: [
          { id: "plain", type: "card", require: { fields: ["a"] } },
          { id: "bare", type: "card" },
          { id: "nodetail", type: "robot" },
          { id: "quiet-llm", type: "llm", model: "fast" },
        ],
        rework: { column: "build", limit: 2 },
        next: [{ column: "review" }],
      },
    });
    expect(html).not.toContain(`class="ci-desc"`);
    expect(html).not.toContain(`class="ci-lead"`);
    expect(html).not.toContain(`class="ci-rung-desc"`);
    expect(html).not.toContain(`class="ci-gate-desc"`);
    expect(html).not.toContain(`class="ci-when"`);
    expect(html).toContain(`fields: a`);
    expect(html).toContain(`attempts 1 → <span class="ci-model">fast</span>`);
    expect(html).toContain(`class="ci-gate ci-gate-robot"`);
    expect(html).toContain(`>Robot</span>`);
    expect(html).toContain(`<div class="ci-gate-head"><span class="ci-gate-id">nodetail</span>`);
    expect(html).toContain(`model <span class="ci-mono">fast</span>`);
    expect(html).toContain(`<li>Review</li>`);
    expect(html).not.toContain("undefined");
    expect(html).not.toContain("null");
  });

  test("unknown action type falls back to a display-name word with no icon", () => {
    const html = columnInfoHTML({
      id: "x",
      definition: { action: { type: "robot-arm", description: "Arm." }, gates: [] },
    });
    expect(html).toContain(`class="ci-h ci-ic-robot-arm"`);
    expect(html).toContain(">Robot Arm</h3>");
    expect(html).not.toContain("lucide-sparkles");
  });

  test("every value is HTML-escaped", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        description: `<script>col & "q"</script>`,
        action: {
          type: "command",
          description: `<script>act & "q"</script>`,
          prompt: `<script>prompt & "q"</script>`,
          run: `echo "<x>" &`,
          timeout: `<b>1m</b>`,
        },
        gates: [
          {
            id: `<i>g</i>`,
            type: "card",
            description: `<script>gate & "q"</script>`,
            require: { fields: [`<script>field & "q"</script>`] },
          },
          { id: "cmd", type: "command", run: `echo "<script>"`, timeout: `<u>2m</u>`, description: `<em>d</em>` },
        ],
        publish: {
          type: "land",
          description: `<script>pub</script>`,
          run: `<script>run</script>`,
          timeout: `<script>timeout</script>`,
          prompt: `<script>prompt</script>`,
        },
        rework: { column: `<script>col</script>`, limit: 1 },
        next: [{ column: `review`, when: `<script>when & "q"</script>` }],
      },
    });
    expect(html).not.toContain("<script>");
    expect(html).toContain("&lt;script&gt;col &amp; &quot;q&quot;&lt;/script&gt;");
    expect(html).toContain("&lt;script&gt;act &amp; &quot;q&quot;&lt;/script&gt;");
    expect(html).toContain("&lt;script&gt;prompt &amp; &quot;q&quot;&lt;/script&gt;");
    expect(html).toContain(`echo &quot;&lt;x&gt;&quot; &amp;`);
    expect(html).toContain("&lt;i&gt;g&lt;/i&gt;");
    expect(html).toContain("&lt;script&gt;field &amp; &quot;q&quot;&lt;/script&gt;");
    expect(html).toContain("&lt;script&gt;when &amp; &quot;q&quot;&lt;/script&gt;");
  });
});

const box = (left: number, right: number, top: number, bottom: number) => ({ left, right, top, bottom });

describe("infoRect", () => {
  test("defaults place below an anchor with room and use a 760px width", () => {
    expect(infoRect(box(100, 300, 100, 130), { width: 1000, height: 800 })).toEqual({
      left: 100,
      top: 136,
      width: 760,
      maxHeight: 648,
    });
  });

  test("flips inward at the right edge", () => {
    expect(infoRect(box(700, 900, 100, 130), { width: 1000, height: 800 })).toEqual({
      left: 140,
      top: 136,
      width: 760,
      maxHeight: 648,
    });
  });

  test("clamps to the left and right gutters", () => {
    expect(infoRect(box(0, 30, 100, 130), { width: 1000, height: 800 }).left).toBe(16);
    expect(infoRect(box(900, 1005, 100, 130), { width: 1000, height: 800 }).left).toBe(224);
  });

  test("shrinks to the viewport minus two gutters on a narrow view", () => {
    expect(infoRect(box(100, 200, 100, 130), { width: 600, height: 800 })).toEqual({
      left: 16,
      top: 136,
      width: 568,
      maxHeight: 648,
    });
    expect(infoRect(box(100, 200, 100, 130), { width: 300, height: 800 }).width).toBe(268);
  });

  test("flips above when the bottom is cramped", () => {
    expect(infoRect(box(100, 300, 300, 330), { width: 1000, height: 400 })).toEqual({
      left: 100,
      top: 16,
      width: 760,
      maxHeight: 278,
    });
  });

  test("honours the minHeight floor when neither side has room", () => {
    expect(infoRect(box(100, 300, 200, 230), { width: 1000, height: 300 })).toEqual({
      left: 100,
      top: 16,
      width: 760,
      maxHeight: 200,
    });
    expect(infoRect(box(100, 300, 120, 150), { width: 1000, height: 350 })).toEqual({
      left: 100,
      top: 156,
      width: 760,
      maxHeight: 200,
    });
  });

  test("honours custom width, gutter, gap and minHeight options", () => {
    expect(
      infoRect(box(100, 200, 100, 130), { width: 500, height: 400 }, { width: 300, gutter: 10, gap: 4, minHeight: 100 }),
    ).toEqual({
      left: 100,
      top: 134,
      width: 300,
      maxHeight: 256,
    });
  });
});
