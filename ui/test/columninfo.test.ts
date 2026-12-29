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
    expect(html).toContain(`<div class="ci-desc ci-prose"><p>Build the card on its branch.</p>`);

    expect(html).toContain(`class="ci-h ci-ic-agent"`);
    expect(html).toContain("lucide-sparkles");
    expect(html).toContain(">Agent</h3>");
    expect(html).toContain(`<div class="ci-lead ci-prose"><p>Run the build agent.</p>`);
    expect(html).toContain(`prompt <span class="ci-mono"><a class="ci-file-link" href="#file/prompts/build.md" title="prompts/build.md">prompts/build.md</a></span>`);
    expect(html).toContain(`budget <span class="ci-mono">45m</span>`);
    expect(html).toContain(`timeout <span class="ci-mono">60m</span>`);
    expect(html).toContain(`attempts <span class="ci-mono">4</span>`);
    expect(html).toContain(`<ol class="ci-ladder">`);
    expect(html).toContain(`attempts 1–3 → <span class="ci-model">fast</span>`);
    expect(html).toContain(`<div class="ci-rung-desc ci-prose"><p>fast first</p>`);
    expect(html).toContain(`attempts 4 → <span class="ci-model">reasoning</span>`);
    expect(html).toContain(`<div class="ci-rung-desc ci-prose"><p>reasoning when stuck</p>`);

    expect(html).toContain(`class="ci-gate ci-gate-card"`);
    expect(html).toContain(`fields: title, board`);
    expect(html).toContain(`sections: Scope`);
    expect(html).toContain(`checklists: Tasks`);
    expect(html).not.toContain(`closed:`);
    expect(html).toContain(`class="ci-gate ci-gate-command"`);
    expect(html).toContain(`<span class="ci-gate-time">timeout 5m</span>`);
    expect(html.split("timeout 5m</span>").length - 1).toBe(1);
    expect(html).not.toContain(`timeout <span class="ci-mono">5m</span>`);
    expect(html).toContain(`run <span class="ci-mono">go test ./...</span>`);
    expect(html).toContain(`class="ci-gate ci-gate-human"`);
    expect(html).toContain(`<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Looks good?</p>`);
    expect(html).toContain(`class="ci-gate ci-gate-llm"`);
    expect(html).toContain(`model <span class="ci-mono">reasoning</span>`);
    expect(html).toContain(`<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Review the diff.</p>`);

    expect(html).toContain(`Publish Land</h3>`);
    expect(html).toContain(`<div class="ci-lead ci-prose"><p>Fast-forward main.</p>`);
    expect(html).toContain(`run <span class="ci-mono">git merge --ff-only</span>`);
    expect(html).toContain(`timeout <span class="ci-mono">2m</span>`);
    expect(html).toContain(`prompt <span class="ci-mono"><a class="ci-file-link" href="#file/publish.md" title="publish.md">publish.md</a></span>`);
    expect(html).toContain(`Rework</h3>`);
    expect(html).toContain(`Build <span class="ci-mono">limit 1</span>`);
    expect(html).toContain(`<code class="ci-when">all gates pass</code>`);
    expect(html).toContain(`<li>Land</li>`);
    expect(html).not.toContain("undefined");
    expect(html).not.toContain("null");
  });

  test("shows a declared wait in the column definition", () => {
    const html = columnInfoHTML({
      id: "plan",
      definition: { wait: { published: ["depends_on", "relates_to"] }, gates: [] },
    });
    expect(html).toContain(`class="ci-sec ci-wait"`);
    expect(html).toContain(`>Wait</h3>`);
    expect(html).toContain(`published: <span class="ci-mono">depends_on, relates_to</span>`);
    const none = columnInfoHTML({ id: "review", definition: { gates: [] } });
    expect(none).not.toContain(`ci-wait`);
    expect(none).not.toContain("undefined");
    expect(none).not.toContain("null");
  });

  test("card gate require renders the header list", () => {
    const html = columnInfoHTML({
      id: "shape",
      definition: {
        gates: [
          {
            id: "shape",
            type: "card",
            require: { header: ["title"], fields: ["estimate"], sections: [], checklists: [], closed: [], resolved: [] },
          },
        ],
      },
    });
    expect(html).toContain(`header: title`);
    expect(html).toContain(`fields: estimate`);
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
    expect(human).toContain(`<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Release the card.</p>`);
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
    expect(declared).toContain(`<div class="ci-lead ci-prose"><p>Three tries.</p>`);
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

  test("renders inline code, bold and links in every prose field", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        description: "Plan with `depends_on`, **bold** and [link](https://example.test).",
        action: {
          type: "agent",
          description: "Build on `main`.",
          prompt: ".ai-harness/prompts/plan.md",
          escalation: [{ attempts: 1, model: "fast", description: "Run `go vet`." }],
        },
        gates: [
          { id: "shape", type: "card", description: "Keep `published` safe." },
        ],
        publish: { type: "keep", description: "Moves to `published`." },
      },
    });
    expect(html).toContain('<code>depends_on</code>');
    expect(html).toContain("<strong>bold</strong>");
    expect(html).toContain('<a href="https://example.test">link</a>');
    expect(html).toContain('<div class="ci-desc ci-prose">');
    expect(html).toContain('<div class="ci-lead ci-prose">');
    expect(html).toContain('<div class="ci-rung-desc ci-prose">');
    expect(html).toContain('<div class="ci-gate-desc ci-prose">');
    expect(html).toContain('<div class="ci-lead ci-prose"><p>Moves to <code>published</code>.</p>');
    expect(html).not.toContain("`");
  });

  test("a command gate shows its timeout once in the head mark", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        gates: [
          { id: "cov", type: "command", run: "go test ./...", timeout: "30s" },
          { id: "quiet", type: "command", run: "true" },
        ],
      },
    });
    expect(html).toContain(`<span class="ci-gate-time">timeout 30s</span>`);
    expect(html).not.toContain(`timeout <span class="ci-mono">30s</span>`);
    expect(html.split("timeout 30s").length - 1).toBe(1);
    expect(html).toContain(
      `<span class="ci-gate-id">quiet</span><span class="ci-gate-type">Command</span></div>`,
    );
    expect(html).not.toContain('<span class="ci-gate-time">timeout </span>');
  });

  test("wraps markdown blocks in div containers and renders paragraphs", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        description: "First para.\n\nSecond para.",
        action: {
          type: "agent",
          description: "Lead one.\n\nLead two.",
          prompt: ".ai-harness/prompts/plan.md",
          escalation: [{ attempts: 1, model: "fast", description: "Rung one.\n\nRung two." }],
        },
        gates: [{ id: "g", type: "card", description: "Gate one.\n\nGate two." }],
        publish: { type: "land", description: "Pub one.\n\nPub two." },
      },
    });
    expect(html).toContain('<div class="ci-desc ci-prose"><p>First para.</p>\n<p>Second para.</p>');
    expect(html).toContain('<div class="ci-lead ci-prose"><p>Lead one.</p>\n<p>Lead two.</p>');
    expect(html).toContain('<div class="ci-rung-desc ci-prose"><p>Rung one.</p>\n<p>Rung two.</p>');
    expect(html).toContain('<div class="ci-gate-desc ci-prose"><p>Gate one.</p>\n<p>Gate two.</p>');
    expect(html).toContain('<div class="ci-lead ci-prose"><p>Pub one.</p>\n<p>Pub two.</p>');
    expect(html).not.toContain('<p class="ci-desc"');
    expect(html).not.toContain('<p class="ci-lead"');
    expect(html).not.toContain('<p class="ci-rung-desc"');
    expect(html).not.toContain('<p class="ci-gate-desc"');
  });

  test("path prompts stay escaped monospace and prose prompts render as markdown", () => {
    const releasePrompt =
      "Read .ai-harness/prompts/release.md in the project (this column has no workspace). Pass only if you would execute the plan as-is. Keep `Card:` in mind. Fail with what is missing or vague.";
    const paths = columnInfoHTML({
      id: "build",
      definition: {
        action: { type: "agent", prompt: ".ai-harness/prompts/plan.md" },
        gates: [
          { id: "judge", type: "llm", model: "fast", prompt: "prompts/verify.md" },
          { id: "esc", type: "llm", model: "fast", prompt: "prompts/<x>.md" },
        ],
        publish: { type: "keep", prompt: "publish.md" },
      },
    });
    expect(paths).toContain(
      'prompt <span class="ci-mono"><a class="ci-file-link" href="#file/.ai-harness/prompts/plan.md" title=".ai-harness/prompts/plan.md">.ai-harness/prompts/plan.md</a></span>',
    );
    expect(paths).toContain(
      'prompt <span class="ci-mono"><a class="ci-file-link" href="#file/prompts/verify.md" title="prompts/verify.md">prompts/verify.md</a></span>',
    );
    expect(paths).toContain('prompt <span class="ci-mono">prompts/&lt;x&gt;.md</span>');
    expect(paths).toContain(
      'prompt <span class="ci-mono"><a class="ci-file-link" href="#file/publish.md" title="publish.md">publish.md</a></span>',
    );
    expect(paths).not.toContain('class="ci-prompt"');

    const prose = columnInfoHTML({
      id: "release",
      definition: {
        action: { type: "human", prompt: releasePrompt },
        gates: [
          { id: "h", type: "human", prompt: "Confirm `main`." },
          { id: "l", type: "llm", model: "fast", prompt: "Review `go vet` output." },
        ],
        publish: { type: "keep", prompt: "Confirm." },
      },
    });
    expect(prose).toContain(
      '<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Read <a href="#file/.ai-harness/prompts/release.md">.ai-harness/prompts/release.md</a> in the project',
    );
    expect(prose).toContain("Keep <code>Card:</code> in mind.");
    expect(prose).not.toContain("`Card:`");
    expect(prose).toContain("<p>Confirm <code>main</code>.</p>");
    expect(prose).toContain("<p>Review <code>go vet</code> output.</p>");
    expect(prose).toContain('<div class="ci-prose"><p>Confirm.</p>');
    expect(prose).toContain('<span class="ci-prompt-label">prompt</span>');

    const missing = columnInfoHTML({
      id: "build",
      definition: {
        action: { type: "agent" },
        gates: [
          { id: "h", type: "human" },
          { id: "l", type: "llm", model: "fast" },
        ],
        publish: { type: "keep" },
      },
    });
    expect(missing).not.toContain('class="ci-prompt"');
    expect(missing).not.toContain('class="ci-prompt-label"');
    expect(missing).not.toContain("prompt <span");
  });

  test("a single-path prompt renders as a mono link and prose prompts render as markdown", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        action: { type: "agent", prompt: ".ai-harness/prompts/plan.md" },
        gates: [
          { id: "judge", type: "llm", model: "fast", prompt: "prompts/verify.md" },
          { id: "h", type: "human", prompt: "Looks good?" },
          { id: "rel", type: "human", prompt: "Read .ai-harness/prompts/release.md in the project." },
        ],
        publish: { type: "keep", prompt: "Confirm." },
      },
    });
    expect(html).toContain(
      '<span class="ci-mono"><a class="ci-file-link" href="#file/.ai-harness/prompts/plan.md" title=".ai-harness/prompts/plan.md">.ai-harness/prompts/plan.md</a></span>',
    );
    expect(html).toContain(
      '<span class="ci-mono"><a class="ci-file-link" href="#file/prompts/verify.md" title="prompts/verify.md">prompts/verify.md</a></span>',
    );
    expect(html).toContain('<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Looks good?</p>');
    expect(html).toContain(
      '<div class="ci-prompt"><span class="ci-prompt-label">prompt</span><div class="ci-prose"><p>Read <a href="#file/.ai-harness/prompts/release.md">.ai-harness/prompts/release.md</a> in the project.</p>',
    );
    expect(html).toContain('<div class="ci-prose"><p>Confirm.</p>');
  });

  test("run fields link only the script path", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        action: { type: "command", run: "bash .ai-harness/gates/task-graph.sh --check" },
        gates: [
          { id: "cov", type: "command", run: "bash .ai-harness/gates/coverage.sh", timeout: "30s" },
        ],
        publish: { type: "land", run: "bash .ai-harness/gates/publish.sh" },
      },
    });
    const script = (path: string) =>
      `<a class="ci-file-link" href="#file/${path}" title="${path}">${path}</a>`;
    expect(html).toContain(
      `run <span class="ci-mono">bash ${script(".ai-harness/gates/task-graph.sh")} --check</span>`,
    );
    expect(html).toContain(`run <span class="ci-mono">bash ${script(".ai-harness/gates/coverage.sh")}</span>`);
    expect(html).toContain(`run <span class="ci-mono">bash ${script(".ai-harness/gates/publish.sh")}</span>`);
    const plain = columnInfoHTML({
      id: "build",
      definition: { gates: [{ id: "cmd", type: "command", run: 'echo "<x>" & go test ./...' }] },
    });
    expect(plain).toContain('run <span class="ci-mono">echo &quot;&lt;x&gt;&quot; &amp; go test ./...</span>');
  });

  test("prose descriptions link workspace paths inside the sanitised markdown", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        description: "See docs/ui-ux.md and internal/board/board.go.",
        action: { type: "agent", description: "Read .ai-harness/prompts/plan.md." },
        gates: [{ id: "g", type: "card", description: "Check docs/ui-ux.md before landing." }],
        publish: { type: "keep", description: "Update docs/ui-ux.md." },
      },
    });
    const docs = '<a href="#file/docs/ui-ux.md">docs/ui-ux.md</a>';
    expect(html).toContain(`<div class="ci-desc ci-prose"><p>See ${docs} and <a href="#file/internal/board/board.go">internal/board/board.go</a>.</p>`);
    expect(html).toContain(`<div class="ci-lead ci-prose"><p>Read <a href="#file/.ai-harness/prompts/plan.md">.ai-harness/prompts/plan.md</a>.</p>`);
    expect(html).toContain(`<div class="ci-gate-desc ci-prose"><p>Check ${docs} before landing.</p>`);
    expect(html).toContain(`<div class="ci-lead ci-prose"><p>Update ${docs}.</p>`);

    const hostile = columnInfoHTML({
      id: "build",
      definition: {
        description:
          'See docs/ui-ux.md.\n\n<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n[x](javascript:alert(1))',
      },
    });
    expect(hostile).not.toContain("<script");
    expect(hostile).not.toContain("onerror");
    expect(hostile).not.toContain("javascript:");
    expect(hostile).toContain('href="#file/docs/ui-ux.md"');
  });

  test("the popover footer links the board definition file when the board id is known", () => {
    const col = { id: "build", definition: {} };
    const plain = columnInfoHTML(col);
    expect(plain).not.toContain("ci-foot");
    expect(columnInfoHTML(col, {})).toBe(plain);
    expect(columnInfoHTML(col, { board: "" })).toBe(plain);
    expect(columnInfoHTML(col, { board: "../x" })).toBe(plain);
    expect(columnInfoHTML({ id: "build" }, { board: "../x" })).not.toContain("ci-foot");

    const foot = columnInfoHTML(col, { board: "build" });
    expect(foot).toContain('class="ci-foot"');
    expect(foot).toContain(
      '<a class="ci-file ci-file-link" href="#file/.ai-harness/boards/build.board.yaml" title=".ai-harness/boards/build.board.yaml">.ai-harness/boards/build.board.yaml</a>',
    );
    expect(foot.endsWith("</div>")).toBe(true);
    expect(foot.indexOf('class="ci-foot"')).toBeGreaterThan(foot.indexOf('class="ci-body"'));
  });

  test("prose fields neutralise scripts, event handlers and javascript links", () => {
    const hostile =
      '<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n[x](javascript:alert(1))\n\n<iframe srcdoc=x></iframe>';
    const html = columnInfoHTML({
      id: "build",
      definition: {
        description: hostile,
        action: {
          type: "agent",
          description: hostile,
          escalation: [{ attempts: 1, model: "fast", description: hostile }],
        },
        gates: [{ id: "g", type: "card", description: hostile }],
        publish: { type: "keep", description: hostile },
      },
    });
    expect(html).not.toContain("<script");
    expect(html).not.toContain("onerror");
    expect(html).not.toContain("javascript:");
    expect(html).not.toContain("<iframe");
  });

  test("structured values stay escaped plain text", () => {
    const html = columnInfoHTML({
      id: "build",
      definition: {
        action: {
          type: "command",
          run: `echo "<x>" &`,
          timeout: `<b>1m</b>`,
        },
        gates: [
          {
            id: `<i>g</i>`,
            type: "card",
            require: { fields: [`<script>field & "q"</script>`] },
          },
          { id: "cmd", type: "command", run: `echo "<script>"`, timeout: `<u>2m</u>` },
          { id: "judge", type: "llm", model: `<b>fast</b>` },
          { id: "hostile-prompt", type: "human", prompt: `<b>.ai-harness/x.md</b>` },
        ],
        publish: {
          type: "land",
          run: `<script>run</script>`,
          timeout: `<script>timeout</script>`,
        },
        rework: { column: `<script>col</script>`, limit: 1 },
        next: [{ column: `review`, when: `<script>when & "q"</script>` }],
      },
    });
    expect(html).not.toContain("<script>");
    expect(html).not.toContain("<i>");
    expect(html).not.toContain("<b>");
    expect(html).toContain("&lt;i&gt;g&lt;/i&gt;");
    expect(html).toContain(`echo &quot;&lt;x&gt;&quot; &amp;`);
    expect(html).toContain("&lt;b&gt;1m&lt;/b&gt;");
    expect(html).toContain(`<span class="ci-gate-time">timeout &lt;u&gt;2m&lt;/u&gt;</span>`);
    expect(html.split("&lt;u&gt;2m&lt;/u&gt;").length - 1).toBe(1);
    expect(html).not.toContain(`timeout <span class="ci-mono">&lt;u&gt;2m&lt;/u&gt;</span>`);
    expect(html).toContain("&lt;script&gt;field &amp; &quot;q&quot;&lt;/script&gt;");
    expect(html).toContain("&lt;b&gt;fast&lt;/b&gt;");
    expect(html).toContain('prompt <span class="ci-mono">&lt;b&gt;.ai-harness/x.md&lt;/b&gt;</span>');
    expect(html).not.toContain("file/.ai-harness/x.md");
    expect(html).toContain("&lt;script&gt;run&lt;/script&gt;");
    expect(html).toContain("&lt;script&gt;timeout&lt;/script&gt;");
    expect(html).toContain("&lt;script&gt;col&lt;/script&gt;");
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
