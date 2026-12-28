package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// Test seam for covering main without ending the process.
var osExit = os.Exit

var commandUsage = map[string]string{
	"agents": `Usage: harness agents [--json] [--addr host:port]
       harness agents set <N> [--addr host:port]
(set resizes the agent slot pool now and saves it to server.yaml; lowering it stops nothing that
is running, and new starts wait until fewer than N slots are held)`,
	"logs": `Usage: harness logs <slot|card> [-f] [--card] [--addr host:port]
       harness logs --run <id> [-f] [--addr host:port]
(a bare number is an agent slot, anything else a card id or prefix; --card reads a number as a
card. Prints the current or latest run's log; --run reads that run by id. -f follows the run
from its start until it ends)`,
	"runs": `Usage: harness runs <card> [--addr host:port]
(list every run of the card, newest first)`,
	"answer":  "Usage: harness answer <card> --pass|--fail --note <text> [--fact k=v]... [--addr host:port]",
	"reorder": "Usage: harness reorder <card> --top|--up|--down [--addr host:port]",
	"move":    "Usage: harness move <card> --column <id> [--addr host:port]",
	"restart": `Usage: harness restart <card> [--to-action] [--fact k=v]... [--addr host:port]
(clears failed and attempts; a card failed in done retries only the publish, unless --to-action
sends it back to its column's ready and discards its workspace; --fact merges facts)`,
	"card": `Usage: harness card new --board <id> --template <id> [--project owner/repo] [--from <file|->] [--submit]
       harness card submit <card>
       harness card delete <card>
       harness card edit <card> [--from <file|->]
       harness card show <card> [--json]
       harness card check [--file <card.md>]
(the forms that call the server accept --addr host:port; <card> is an id or unique prefix.
check runs inside a command step without the server: it reads $HARNESS_REQUIREMENTS and the
card at $HARNESS_CARD or --file, prints ok or what the column's card gates find unmet, and
exits 0 when all are met, else 1)`,
	"health": "Usage: harness health [--addr host:port]",
	"board": `Usage: harness board freeze <board> [--project owner/repo] [--addr host:port]
       harness board freeze --all [--addr host:port]
       harness board resume <board> [--project owner/repo] [--addr host:port]
       harness board resume --all [--addr host:port]
(records a board's server-owned freeze state; --all targets every currently served board and cannot
be combined with a board or --project, and --project disambiguates a board served by more than one
project; does not stop runs)`,
	"branch": `Usage: harness branch check [--branch <name>] [--dir <path>]
       harness branch rebase [--branch <name>] [--dir <path>]
(check exits 0 when the branch rebases cleanly onto origin/main, 1 with the conflicted paths on
stdout, 2 when it cannot check; rebase rebases onto origin/main and pushes the branch with a
lease; --branch defaults to facts.branch from $HARNESS_FACTS, else the current branch, and main
is refused)`,
	"project": "Usage: harness project add <github-url> [--addr host:port]",
	"session": `Usage: harness session --project owner/repo --board <id> [-f] [--addr host:port]
       harness session send --project owner/repo --board <id> [--steer|--follow-up] -- <text>
       harness session abort|new|compact --project owner/repo --board <id>
       harness session reset --project owner/repo --board <id> [--branch <name>]
       harness session model <name> --project owner/repo --board <id>
       harness session cat|ls|diff [--project owner/repo] --board <id> [path] [--addr host:port]
(status prints the session; -f follows the session stream and prints transcript text until
Ctrl-C. send joins the text after -- with spaces. cat needs a path; ls lists a directory and
diff shows changes against HEAD; an omitted path is the session root or the whole tree. Without
--project cat/ls/diff resolve the single served project. --project defaults to HARNESS_PROJECT;
--board falls back to $HARNESS_BOARD, then the project's only served board; an ambiguous or empty
board set is a usage error)`,
	"status": `Usage: harness status [--project owner/repo] [--board <id>] [--json | --watch] [--addr host:port]
(--watch needs --project and --board: it redraws the board on every change, reconnecting when the
stream closes, until Ctrl-C)`,
}

// commandFlags lists the flags each command or card subcommand accepts besides --addr, marking
// those that take a value.
var commandFlags = map[string]map[string]bool{
	"agents":        {"--json": false},
	"logs":          {"-f": false, "--follow": false, "--card": false, "--run": true},
	"runs":          {},
	"status":        {"--json": false, "--project": true, "--board": true, "--watch": false},
	"card new":      {"--board": true, "--template": true, "--project": true, "--from": true, "--submit": false},
	"card delete":   {},
	"card edit":     {"--from": true},
	"card show":     {"--json": false},
	"card check":    {"--file": true},
	"board freeze":  {"--project": true, "--all": false},
	"board resume":  {"--project": true, "--all": false},
	"branch check":  {"--branch": true, "--dir": true},
	"branch rebase": {"--branch": true, "--dir": true},
	"answer":        {"--pass": false, "--fail": false, "--note": true, "--fact": true},
	"reorder":       {"--top": false, "--up": false, "--down": false},
	"move":          {"--column": true},
	"restart":       {"--to-action": false, "--fact": true},
	"session":       {"--project": true, "--board": true, "-f": false, "--follow": false, "--steer": false, "--follow-up": false, "--branch": true},
}

func main() {
	osExit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, http.DefaultClient))
}

func run(
	args []string,
	stdin io.Reader,
	stdout, stderr io.Writer,
	getenv func(string) string,
	client *http.Client,
) int {
	if len(args) < 1 {
		usage(stderr)
		return 2
	}
	cmd := args[0]
	switch cmd {
	case "help":
		switch {
		case len(args) == 1:
			usage(stderr)
			return 0
		case len(args) > 2:
			fmt.Fprintln(stderr, "usage: harness help [<command>]")
			return 2
		default:
			name := args[1]
			u, ok := commandUsage[name]
			if !ok {
				fmt.Fprintf(stderr, "unknown command: %s\n", name)
				usage(stderr)
				return 2
			}
			fmt.Fprintln(stdout, u)
			return 0
		}
	case "-h", "--help":
		usage(stderr)
		return 0
	}
	if _, ok := commandUsage[cmd]; !ok {
		fmt.Fprintf(stderr, "unknown command: %s\n", cmd)
		usage(stderr)
		return 2
	}

	addr := runtime.DefaultListen
	if v := getenv("HARNESS_ADDR"); v != "" {
		addr = v
	}
	rest := args[1:]
	key := cmd
	if (cmd == "card" || cmd == "branch" || cmd == "board") && len(rest) > 0 {
		key = cmd + " " + rest[0]
	}
	var pos, facts []string
	flags := map[string]string{}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			if cmd != "session" {
				fmt.Fprintf(stderr, "unknown argument: %s\n", a)
				return 2
			}
			flags["--"] = strings.Join(rest[i+1:], " ")
			break
		}
		takesValue, ok := commandFlags[key][a]
		if a == "--addr" {
			takesValue, ok = true, true
		}
		switch {
		case a == "-h" || a == "--help":
			fmt.Fprintln(stdout, commandUsage[cmd])
			return 0
		case !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		case !ok:
			fmt.Fprintf(stderr, "unknown argument: %s\n", a)
			return 2
		case !takesValue:
			flags[a] = "true"
		case i+1 >= len(rest):
			fmt.Fprintf(stderr, "%s requires a value\n", a)
			return 2
		case a == "--fact":
			facts = append(facts, rest[i+1])
			i++
		default:
			flags[a] = rest[i+1]
			i++
		}
	}
	if v, ok := flags["--addr"]; ok {
		addr = v
	}
	if _, ok := commandFlags[key]["--project"]; ok && flags["--project"] == "" && flags["--all"] == "" {
		if v := getenv("HARNESS_PROJECT"); v != "" {
			flags["--project"] = v
		}
	}
	flagBoard := flags["--board"]
	if _, ok := commandFlags[key]["--board"]; ok && flags["--board"] == "" {
		if v := getenv("HARNESS_BOARD"); v != "" {
			flags["--board"] = v
		}
	}
	jsonOut := flags["--json"] != ""

	var err error
	switch cmd {
	case "health":
		if len(pos) != 0 {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdHealth(stdout, client, addr)
	case "project":
		if len(pos) != 2 || pos[0] != "add" {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdProjectAdd(stdout, client, addr, pos[1])
	case "status":
		watch := flags["--watch"] != ""
		if len(pos) != 0 || watch && (jsonOut || flags["--project"] == "" || flags["--board"] == "") {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		params := api.GetBoardsParams{Project: flags["--project"], Board: flags["--board"]}
		if watch {
			ctx, stop := watchContext()
			defer stop()
			err = cmdWatch(ctx, stdout, stderr, client, addr, params)
		} else {
			err = cmdStatus(stdout, client, addr, params, jsonOut)
		}
	case "card":
		c := newClient(client, addr)
		switch {
		case key == "card new" && len(pos) == 1 && flags["--board"] != "" && flags["--template"] != "":
			err = cmdCardNew(stdout, stdin, c, flags)
		case key == "card submit" && len(pos) == 2:
			err = cmdCardSubmit(stdout, c, pos[1])
		case key == "card delete" && len(pos) == 2:
			err = cmdCardDelete(stdout, c, pos[1])
		case key == "card edit" && len(pos) == 2:
			err = cmdCardEdit(stdout, stdin, c, pos[1], flags["--from"])
		case key == "card show" && len(pos) == 2:
			err = cmdCardShow(stdout, c, pos[1], jsonOut)
		case key == "card check" && len(pos) == 1:
			return cmdCardCheck(stdout, stderr, getenv, flags["--file"])
		default:
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
	case "board":
		if key != "board freeze" && key != "board resume" {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		all := flags["--all"] != ""
		board := ""
		if all {
			_, hasProject := flags["--project"]
			if len(pos) != 1 || hasProject {
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
		} else {
			if len(pos) != 2 || strings.TrimSpace(pos[1]) == "" {
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
			board = pos[1]
		}
		err = cmdBoardFreeze(stdout, newClient(client, addr), key == "board resume", board, flags["--project"], all)
	case "branch":
		switch {
		case key == "branch check" && len(pos) == 1:
			return cmdBranch(stdout, stderr, getenv, gitclient.Exec{}, "check", flags)
		case key == "branch rebase" && len(pos) == 1:
			return cmdBranch(stdout, stderr, getenv, gitclient.Exec{}, "rebase", flags)
		default:
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
	case "answer":
		req, ok := answerRequest(flags, facts)
		if len(pos) != 1 || !ok {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdAnswer(stdout, newClient(client, addr), pos[0], req)
	case "reorder":
		var dirs []string
		for _, d := range []string{"top", "up", "down"} {
			if flags["--"+d] != "" {
				dirs = append(dirs, d)
			}
		}
		if len(pos) != 1 || len(dirs) != 1 {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdReorder(stdout, newClient(client, addr), pos[0], dirs[0])
	case "move":
		if len(pos) != 1 || strings.TrimSpace(flags["--column"]) == "" {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdMove(stdout, newClient(client, addr), pos[0], flags["--column"])
	case "restart":
		req, ok := restartRequest(flags, facts)
		if len(pos) != 1 || !ok {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdRestart(stdout, newClient(client, addr), pos[0], req)
	case "agents":
		switch {
		case len(pos) == 0:
			err = cmdAgents(stdout, newClient(client, addr), jsonOut)
		case len(pos) == 2 && pos[0] == "set" && !jsonOut:
			n, convErr := strconv.Atoi(pos[1])
			if convErr != nil {
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
			err = cmdAgentsSet(stdout, newClient(client, addr), n)
		default:
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
	case "runs":
		if len(pos) != 1 {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdRuns(stdout, newClient(client, addr), pos[0])
	case "session":
		c := newClient(client, addr)
		project := flags["--project"]
		fileSub := len(pos) > 0 && (pos[0] == "cat" || pos[0] == "ls" || pos[0] == "diff")
		form := ""
		if fileSub {
			if len(pos) > 2 || (pos[0] == "cat" && len(pos) != 2) {
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
			form = pos[0]
		} else {
			switch {
			case project == "":
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			case len(pos) == 0 && onlySessionFlags(flags, "-f", "--follow"):
				form = "status"
			case len(pos) == 1 && pos[0] == "send" && flags["--"] != "" &&
				flags["--steer"] != "" && flags["--follow-up"] != "":
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			case len(pos) == 1 && pos[0] == "send" && flags["--"] != "" &&
				onlySessionFlags(flags, "--steer", "--follow-up", "--"):
				form = "send"
			case len(pos) == 1 && pos[0] == "abort" && onlySessionFlags(flags):
				form = "abort"
			case len(pos) == 1 && pos[0] == "new" && onlySessionFlags(flags):
				form = "new"
			case len(pos) == 1 && pos[0] == "compact" && onlySessionFlags(flags):
				form = "compact"
			case len(pos) == 1 && pos[0] == "reset" && onlySessionFlags(flags, "--branch"):
				form = "reset"
			case len(pos) == 2 && pos[0] == "model" && strings.TrimSpace(pos[1]) != "" && onlySessionFlags(flags):
				form = "model"
			default:
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
		}
		if project == "" {
			var resolveErr error
			project, resolveErr = resolveSessionProject(c)
			if resolveErr != nil {
				err = resolveErr
				break
			}
		}
		board, resolveErr := resolveSessionBoard(context.Background(), c, project, flagBoard, getenv)
		if resolveErr != nil {
			err = resolveErr
			break
		}
		switch form {
		case "cat", "ls", "diff":
			path := ""
			if len(pos) == 2 {
				path = pos[1]
			}
			err = cmdSession(stdout, stderr, c, project, board, form, path)
		case "status":
			if flags["-f"] != "" || flags["--follow"] != "" {
				ctx, stop := watchContext()
				defer stop()
				err = cmdSessionFollow(ctx, stdout, addr, project, board)
			} else {
				err = cmdSessionStatus(stdout, c, project, board)
			}
		case "send":
			mode := ""
			if flags["--steer"] != "" {
				mode = "steer"
			}
			if flags["--follow-up"] != "" {
				mode = "follow_up"
			}
			err = cmdSessionSend(c, project, board, flags["--"], mode)
		case "abort":
			err = cmdSessionAbort(c, project, board)
		case "new":
			err = cmdSessionNew(c, project, board)
		case "compact":
			err = cmdSessionCompact(c, project, board)
		case "reset":
			err = cmdSessionReset(c, project, board, flags["--branch"])
		case "model":
			err = cmdSessionModel(stdout, c, project, board, pos[1])
		}
	case "logs":
		var target api.ReadRunLogParams
		switch {
		case flags["--run"] != "":
			if len(pos) != 0 || flags["--card"] != "" {
				fmt.Fprintln(stderr, commandUsage[cmd])
				return 2
			}
			target = runTarget(flags["--run"])
		case len(pos) == 1:
			target = logTarget(pos[0], flags["--card"] != "")
		default:
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		if flags["-f"] != "" || flags["--follow"] != "" {
			ctx, stop := watchContext()
			defer stop()
			err = cmdLogsFollow(ctx, stdout, stderr, addr, target)
		} else {
			err = cmdLogs(stdout, stderr, newClient(client, addr), target)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		var usageErr usageError
		if errors.As(err, &usageErr) {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `Usage: harness <command>

Commands:
  health [--addr host:port]                    GET /health and print JSON
  project add <github-url> [--addr host:port]  register a project
  status [--json] [--addr host:port]           boards and columns of every project
                                               (--project, --board filter; --watch follows one board)
  board freeze <board>|--all [--project p]      freeze one served board or every served board
  board resume <board>|--all [--project p]      resume one served board or every served board
  card new --board <id> --template <id>        create a draft card (--submit to send it to ready)
  card submit <card>                           move a draft to its board's entry column
  card delete <card>                           delete a card in any column and its events
  card edit <card> [--from <file|->]           replace a card's content (any column; refused while a command runs)
  card show <card> [--json]                    print a card file and its position
  card check [--file <card.md>]                in a command step, check the card against its column's card gates
  branch check [--branch <name>] [--dir <path>]  check the branch still rebases onto origin/main (0 clean, 1 conflicts, 2 cannot check)
  branch rebase [--branch <name>] [--dir <path>] rebase the branch onto origin/main and push it with a lease
  answer <card> --pass|--fail --note <text>    answer the human step a card waits on ([--fact k=v]...)
  reorder <card> --top|--up|--down             move a card within its sub-column
  move <card> --column <id>                    move a stranded card to the bottom of an open column's ready
  restart <card> [--to-action] [--fact k=v]...  clear failed: retry the publish in done, or --to-action back to ready (discards workspace)
  agents [--json]                              the agent slot pool and the card in each slot
  agents set <N>                               resize the agent slot pool live (saved to server.yaml)
  logs <slot|card> [-f] [--card]               print a run log (-f follows the run until it ends)
  logs --run <id> [-f]                         print or follow one run's log by id
  runs <card>                                  list a card's runs, newest first
  session --project <owner/repo> --board <id> [-f]  session status (-f follows the stream)
  session send --project ... --board <id> [--steer|--follow-up] -- <text>
                                               send a message to the board session
  session abort|new|compact --project ... --board <id>  stop the turn, discard the conversation, compact
  session reset --project ... --board <id> [--branch <name>]  fetch, discard the tree, checkout origin/<branch>
  session model <name> --project ... --board <id>  switch the session model
  session cat|ls|diff [--project p] --board <id> [path]  read the session workspace (cat needs a path)

Environment:
  HARNESS_ADDR          default server address (default %s)
  HARNESS_PROJECT       default --project (set by the harness in a project session)
  HARNESS_BOARD         default --board for session commands (set by the harness in a board session)
  HARNESS_REQUIREMENTS  the card requirements card check reads (set by the harness in a command step)
  HARNESS_CARD          the card file card check reads without --file (set by the harness)
  HARNESS_FACTS         the card's facts JSON, for facts.branch in branch check and branch rebase
`, runtime.DefaultListen)
}

// cmdBranch runs `branch check` or `branch rebase` in dir without the server: check exits 0
// when the branch rebases cleanly onto origin/main, 1 with the conflicted paths on stdout, 2
// when it cannot check; rebase rebases onto origin/main and pushes with a lease.
func cmdBranch(stdout, stderr io.Writer, getenv func(string) string, git gitclient.Exec, sub string, flags map[string]string) int {
	ctx := context.Background()
	dir := flags["--dir"]
	branch := flags["--branch"]
	if branch == "" {
		branch = factsBranch(getenv("HARNESS_FACTS"))
	}
	if branch == "" {
		current, err := git.CurrentBranch(ctx, dir)
		if err != nil {
			fmt.Fprintf(stderr, "no --branch or facts.branch, and the current branch cannot be read: %v\n", err)
			return 2
		}
		branch = current
	}
	if branch == "main" {
		fmt.Fprintln(stderr, "refusing to run branch "+sub+" on main: product work is on a card branch")
		return 2
	}
	if sub == "check" {
		files, err := git.Conflicts(ctx, dir, branch)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		if len(files) == 0 {
			return 0
		}
		fmt.Fprintf(stdout, "conflicts with origin/main in: %s\n", strings.Join(files, ", "))
		return 1
	}
	commit, err := git.Rebase(ctx, dir, branch)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "rebased %s onto origin/main at %s\n", branch, commit)
	return 0
}

// factsBranch reads facts.branch from the HARNESS_FACTS JSON, or "" when it is absent or
// unreadable.
func factsBranch(raw string) string {
	var facts struct {
		Branch string `json:"branch"`
	}
	if json.Unmarshal([]byte(raw), &facts) != nil {
		return ""
	}
	return facts.Branch
}

func cmdHealth(stdout io.Writer, client *http.Client, addr string) error {
	resp, err := newClient(client, addr).GetHealthWithResponse(context.Background())
	if err != nil {
		return fmt.Errorf("GET /health: %w", err)
	}
	var h *api.Health
	switch resp.StatusCode() {
	case http.StatusOK:
		h = resp.JSON200
	case http.StatusServiceUnavailable:
		h = resp.JSON503
	default:
		return fmt.Errorf("GET /health: %d\n%s", resp.StatusCode(), resp.Body)
	}
	if h == nil {
		return fmt.Errorf("decode health: not JSON\n%s", resp.Body)
	}
	if err := printJSON(stdout, h); err != nil {
		return err
	}
	if resp.StatusCode() == http.StatusServiceUnavailable {
		return errors.New("server reports the store is unavailable")
	}
	return nil
}

func cmdProjectAdd(stdout io.Writer, client *http.Client, addr, githubURL string) error {
	resp, err := newClient(client, addr).AddProjectWithResponse(context.Background(), api.ProjectAddRequest{Url: githubURL})
	if err != nil {
		return fmt.Errorf("POST /projects: %w", err)
	}
	var p *api.Project
	switch resp.StatusCode() {
	case http.StatusOK:
		p = resp.JSON200
	case http.StatusCreated:
		p = resp.JSON201
	default:
		return apiError("POST /projects", resp.StatusCode(), resp.Body)
	}
	if p == nil {
		return fmt.Errorf("decode project: not JSON\n%s", resp.Body)
	}
	return printJSON(stdout, p)
}

func cmdBoardFreeze(stdout io.Writer, c *api.ClientWithResponses, resume bool, board, project string, all bool) error {
	op := "POST /boards/freeze"
	if resume {
		op = "POST /boards/resume"
	}
	req := api.BoardFreezeRequest{}
	switch {
	case all:
	case project != "":
		req = api.BoardFreezeRequest{Project: project, Board: board}
	default:
		snap, _, err := getBoards(context.Background(), c, api.GetBoardsParams{})
		if err != nil {
			return err
		}
		var names []string
		for _, p := range snap.Projects {
			for _, b := range p.Boards {
				if b.Id == board {
					names = append(names, p.Name)
					break
				}
			}
		}
		switch len(names) {
		case 0:
			return fmt.Errorf("%s: unknown_board: board %q is not served", op, board)
		case 1:
			req = api.BoardFreezeRequest{Project: names[0], Board: board}
		default:
			return fmt.Errorf("%s: ambiguous_board: board %q is served by %s; pass --project owner/repo", op, board, strings.Join(names, ", "))
		}
	}
	var status int
	var body []byte
	var result *api.BoardFreezeResponse
	if resume {
		resp, err := c.ResumeBoardsWithResponse(context.Background(), req)
		if err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		status, body, result = resp.StatusCode(), resp.Body, resp.JSON200
	} else {
		resp, err := c.FreezeBoardsWithResponse(context.Background(), req)
		if err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		status, body, result = resp.StatusCode(), resp.Body, resp.JSON200
	}
	if status != http.StatusOK {
		return apiError(op, status, body)
	}
	if result == nil {
		return fmt.Errorf("decode boards: not JSON\n%s", body)
	}
	_, err := io.WriteString(stdout, renderBoardFreeze(resume, *result))
	return err
}

// renderBoardFreeze formats the server's confirmation for a freeze or resume call.
func renderBoardFreeze(resume bool, r api.BoardFreezeResponse) string {
	verb := "froze"
	if resume {
		verb = "resumed"
	}
	if len(r.Boards) == 0 {
		return "no served boards\n"
	}
	var buf strings.Builder
	for _, b := range r.Boards {
		unit := "agents"
		if b.InFlight == 1 {
			unit = "agent"
		}
		fmt.Fprintf(&buf, "%s %s/%s: %d %s in flight\n", verb, b.Project, b.Board, b.InFlight, unit)
	}
	return buf.String()
}

func cmdStatus(stdout io.Writer, client *http.Client, addr string, params api.GetBoardsParams, jsonOut bool) error {
	snap, _, err := getBoards(context.Background(), newClient(client, addr), params)
	if err != nil {
		return err
	}
	if jsonOut {
		return printJSON(stdout, snap)
	}
	_, err = io.WriteString(stdout, renderStatus(snap))
	return err
}

// getBoards reads a boards snapshot, returning the response status as well so a caller can tell
// an unknown project or board (404) from a server it cannot reach.
func getBoards(ctx context.Context, c *api.ClientWithResponses, params api.GetBoardsParams) (api.BoardsSnapshot, int, error) {
	resp, err := c.GetBoardsWithResponse(ctx, &params)
	if err != nil {
		return api.BoardsSnapshot{}, 0, fmt.Errorf("GET /boards: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return api.BoardsSnapshot{}, resp.StatusCode(), apiError("GET /boards", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return api.BoardsSnapshot{}, resp.StatusCode(), fmt.Errorf("decode boards: not JSON\n%s", resp.Body)
	}
	return *resp.JSON200, resp.StatusCode(), nil
}

// Test seams for watch: the context Ctrl-C cancels, and the wait before reconnecting.
var (
	watchContext = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	}
	sleep = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
)

// Reconnect backoff: the first wait, doubled after each failed round up to the last.
const (
	firstWait = time.Second
	lastWait  = 30 * time.Second
)

// cmdWatch draws one board and redraws it on every change until ctx ends. Each round takes a
// snapshot over HTTP and follows the board stream from its seq; when the stream closes it
// starts a fresh round after a backoff. Only an unknown project or board ends it with an error.
func cmdWatch(ctx context.Context, stdout, stderr io.Writer, client *http.Client, addr string, params api.GetBoardsParams) error {
	c := newClient(client, addr)
	wait := firstWait
	for {
		snap, code, err := getBoards(ctx, c, params)
		switch {
		case ctx.Err() != nil:
			return nil
		case code == http.StatusNotFound:
			return err
		case err == nil:
			draw(stdout, snap)
			var conn *websocket.Conn
			conn, err = dialBoard(ctx, addr, params, snap.Seq)
			if err == nil {
				wait = firstWait
				err = follow(ctx, stdout, conn, snap)
			}
			if ctx.Err() != nil {
				return nil
			}
		}
		fmt.Fprintf(stderr, "%v; reconnecting in %s\n", err, wait)
		if sleep(ctx, wait) != nil {
			return nil
		}
		wait = min(2*wait, lastWait)
	}
}

func dialBoard(ctx context.Context, addr string, params api.GetBoardsParams, since int64) (*websocket.Conn, error) {
	q := url.Values{"project": {params.Project}, "board": {params.Board}, "since": {fmt.Sprint(since)}}
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(baseURL(addr), "http")+"/ws/board?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("GET /ws/board: %w", err)
	}
	return conn, nil
}

// follow redraws snap's one board from each stream message until the stream closes.
func follow(ctx context.Context, stdout io.Writer, conn *websocket.Conn, snap api.BoardsSnapshot) error {
	defer conn.CloseNow()
	for {
		_, data, err := conn.Read(ctx)
		var closed websocket.CloseError
		if errors.As(err, &closed) {
			return fmt.Errorf("board stream closed: %s (%d)", closed.Reason, closed.Code)
		}
		if err != nil {
			return fmt.Errorf("board stream: %w", err)
		}
		var m boardstream.Message
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("decode board message: %w", err)
		}
		snap.Seq = m.Seq
		snap.Projects[0].Boards = []api.Board{m.Data.Board}
		draw(stdout, snap)
	}
}

// draw clears the terminal and renders snap from the top.
func draw(stdout io.Writer, snap api.BoardsSnapshot) {
	_, _ = io.WriteString(stdout, "\033[H\033[2J"+renderStatus(snap))
}

// renderStatus lays out every project's boards: one line per column with its WIP limit and
// sub-column counts, then the holding columns.
func renderStatus(snap api.BoardsSnapshot) string {
	if len(snap.Projects) == 0 {
		return "no projects registered\n"
	}
	var buf strings.Builder
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	for _, p := range snap.Projects {
		fmt.Fprintf(tw, "%s\n", p.Name)
		if len(p.Boards) == 0 {
			fmt.Fprintf(tw, "  no boards\n")
		}
		for _, b := range p.Boards {
			frozen := ""
			if b.Frozen {
				frozen = " (frozen)"
			}
			if b.State == api.BoardStateInvalid {
				fmt.Fprintf(tw, "  %s (priority %d)%s invalid:\n", b.Id, b.Priority, frozen)
				for _, e := range b.Errors {
					fmt.Fprintf(tw, "    - %s\n", e)
				}
				continue
			}
			fmt.Fprintf(tw, "  %s (priority %d)%s\n", b.Id, b.Priority, frozen)
			for _, c := range b.Columns {
				wip := "unlimited"
				if c.Wip != nil {
					wip = fmt.Sprint(*c.Wip)
				}
				id := c.Id
				if c.Full {
					id += " (full)"
				}
				fmt.Fprintf(tw, "    %s\twip %s\tready %d\tdoing %d\tdone %d\tpublished %d",
					id, wip, len(c.Ready), len(c.Doing), len(c.Done), len(c.Published))
				if n := failed(c); n > 0 {
					fmt.Fprintf(tw, "\tfailed %d", n)
				}
				fmt.Fprintln(tw)
			}
			fmt.Fprintf(tw, "    draft %d\tclosed %d\tstranded %d\n", len(b.Draft), len(b.Closed), len(b.Stranded))
			for _, r := range waiting(b) {
				fmt.Fprintf(tw, "    %s\twaits on %s\n", r.Id, strings.Join(r.WaitingOn, ", "))
			}
		}
	}
	tw.Flush()
	return buf.String()
}

// waiting lists the board's cards that have dependencies not yet closed, in board order.
func waiting(b api.Board) []api.CardRef {
	var out []api.CardRef
	add := func(refs []api.CardRef) {
		for _, r := range refs {
			if len(r.WaitingOn) > 0 {
				out = append(out, r)
			}
		}
	}
	for _, c := range b.Columns {
		add(c.Ready)
		add(c.Doing)
		add(c.Done)
		add(c.Published)
	}
	add(b.Draft)
	add(b.Closed)
	add(b.Stranded)
	return out
}

// failed counts a column's failed cards.
func failed(c api.Column) int {
	n := 0
	for _, refs := range [][]api.CardRef{c.Ready, c.Doing, c.Done, c.Published} {
		for _, r := range refs {
			if r.Failed {
				n++
			}
		}
	}
	return n
}

func cmdCardNew(stdout io.Writer, stdin io.Reader, c *api.ClientWithResponses, flags map[string]string) error {
	var content string
	if from := flags["--from"]; from != "" {
		var err error
		if content, err = readContent(stdin, from); err != nil {
			return err
		}
	}
	resp, err := c.NewCardWithResponse(context.Background(), api.CardNewRequest{
		Project: flags["--project"], Board: flags["--board"], Template: flags["--template"],
		Content: content, Submit: flags["--submit"] != "",
	})
	if err != nil {
		return fmt.Errorf("POST /cards: %w", err)
	}
	card, err := cardResult("POST /cards", resp.StatusCode(), http.StatusCreated, resp.Body, resp.JSON201)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdCardSubmit(stdout io.Writer, c *api.ClientWithResponses, ref string) error {
	resp, err := c.SubmitCardWithResponse(context.Background(), ref)
	if err != nil {
		return fmt.Errorf("POST /cards/%s/submit: %w", ref, err)
	}
	card, err := cardResult("POST /cards/"+ref+"/submit", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdCardDelete(stdout io.Writer, c *api.ClientWithResponses, ref string) error {
	resp, err := c.DeleteCardWithResponse(context.Background(), ref)
	if err != nil {
		return fmt.Errorf("DELETE /cards/%s: %w", ref, err)
	}
	if err := statusError("DELETE /cards/"+ref, resp.StatusCode(), http.StatusNoContent, resp.Body); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s deleted\n", ref)
	return err
}

func cmdCardEdit(stdout io.Writer, stdin io.Reader, c *api.ClientWithResponses, ref, from string) error {
	if from == "" {
		from = "-"
	}
	content, err := readContent(stdin, from)
	if err != nil {
		return err
	}
	resp, err := c.EditCardWithResponse(context.Background(), ref, api.CardContentRequest{Content: content})
	if err != nil {
		return fmt.Errorf("PUT /cards/%s/content: %w", ref, err)
	}
	card, err := cardResult("PUT /cards/"+ref+"/content", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdCardShow(stdout io.Writer, c *api.ClientWithResponses, ref string, jsonOut bool) error {
	resp, err := c.GetCardWithResponse(context.Background(), ref)
	if err != nil {
		return fmt.Errorf("GET /cards/%s: %w", ref, err)
	}
	card, err := cardResult("GET /cards/"+ref, resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	if jsonOut {
		return printJSON(stdout, card)
	}
	_, err = fmt.Fprintf(stdout, "%sposition: %s\n%s%s", card.File, position(*card), waitingOn(*card), lastRun(card.LastRun))
	return err
}

// lastRun describes a card's latest run, or nothing when it has none.
func lastRun(r *api.CardRun) string {
	if r == nil {
		return ""
	}
	outcome := r.Outcome
	if outcome == "" {
		outcome = "running"
	}
	s := fmt.Sprintf("last run: %s %s", r.Step, outcome)
	if r.Model != "" {
		s += " (model " + r.Model + ")"
	}
	if r.ExitCode != nil {
		s += fmt.Sprintf(" (exit %d)", *r.ExitCode)
	}
	s += "\n"
	if r.Log != "" {
		s += "run log: " + r.Log + "\n"
	}
	if r.Summary != "" {
		for _, line := range strings.Split(r.Summary, "\n") {
			s += "run summary: " + line + "\n"
		}
	}
	return s
}

// cmdCardCheck checks a card file against the requirements a command step was given, without
// the server: 0 when every card gate is met, 1 when something is unmet, 2 when it cannot check.
func cmdCardCheck(stdout, stderr io.Writer, getenv func(string) string, file string) int {
	reqPath := getenv("HARNESS_REQUIREMENTS")
	if reqPath == "" {
		fmt.Fprintln(stderr, "HARNESS_REQUIREMENTS is not set: card check runs in a command step of a column with card gates")
		return 2
	}
	if file == "" {
		file = getenv("HARNESS_CARD")
	}
	if file == "" {
		fmt.Fprintln(stderr, "no card file: pass --file or set HARNESS_CARD")
		return 2
	}
	var req requirements.Requirements
	data, err := os.ReadFile(reqPath)
	if err == nil {
		err = json.Unmarshal(data, &req)
	}
	if err != nil {
		fmt.Fprintf(stderr, "read requirements: %v\n", err)
		return 2
	}
	for _, g := range req.Gates {
		if len(g.Resolved) == 0 {
			continue
		}
		names := make([]string, 0, len(g.Resolved))
		for _, f := range g.Resolved {
			names = append(names, f.Name)
		}
		fmt.Fprintf(stderr, "note: gate %q requires resolved: %s, which the server checks against the board\n", g.ID, strings.Join(names, ", "))
	}
	content, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintf(stderr, "read card: %v\n", err)
		return 2
	}
	front, body, err := cardfile.Parse(content)
	if err != nil {
		fmt.Fprintf(stderr, "read card: %v\n", err)
		return 2
	}
	unmet := req.CheckAll(front.Fields(), body, front.Title())
	if len(unmet) == 0 {
		fmt.Fprintln(stdout, "ok")
		return 0
	}
	fmt.Fprintln(stdout, strings.Join(unmet, "\n"))
	return 1
}

// answerRequest builds the answer from its flags: exactly one of --pass and --fail, a note, and
// facts written k=v with a non-empty key.
func answerRequest(flags map[string]string, facts []string) (api.CardAnswerRequest, bool) {
	pass, fail := flags["--pass"] != "", flags["--fail"] != ""
	req := api.CardAnswerRequest{Outcome: api.CardAnswerRequestOutcomePass, Note: flags["--note"]}
	if fail {
		req.Outcome = api.CardAnswerRequestOutcomeFail
	}
	if pass == fail || strings.TrimSpace(req.Note) == "" {
		return req, false
	}
	var ok bool
	req.Facts, ok = factsMap(facts)
	return req, ok
}

// restartRequest builds the restart from its flags: --to-action sends a failed done card back to
// its column's ready; --fact k=v merges facts.
func restartRequest(flags map[string]string, facts []string) (api.CardRestartRequest, bool) {
	req := api.CardRestartRequest{}
	if flags["--to-action"] != "" {
		req.To = api.CardRestartRequestToAction
	}
	var ok bool
	req.Facts, ok = factsMap(facts)
	return req, ok
}

// factsMap parses --fact k=v pairs with a non-empty key; none is a nil map.
func factsMap(facts []string) (map[string]string, bool) {
	if len(facts) == 0 {
		return nil, true
	}
	out := make(map[string]string, len(facts))
	for _, f := range facts {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k == "" {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

func cmdAnswer(stdout io.Writer, c *api.ClientWithResponses, ref string, req api.CardAnswerRequest) error {
	resp, err := c.AnswerCardWithResponse(context.Background(), ref, req)
	if err != nil {
		return fmt.Errorf("POST /cards/%s/answer: %w", ref, err)
	}
	card, err := cardResult("POST /cards/"+ref+"/answer", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdReorder(stdout io.Writer, c *api.ClientWithResponses, ref, dir string) error {
	resp, err := c.ReorderCardWithResponse(context.Background(), ref, api.CardReorderRequest{To: api.CardReorderRequestTo(dir)})
	if err != nil {
		return fmt.Errorf("POST /cards/%s/reorder: %w", ref, err)
	}
	card, err := cardResult("POST /cards/"+ref+"/reorder", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdMove(stdout io.Writer, c *api.ClientWithResponses, ref, column string) error {
	resp, err := c.MoveCardWithResponse(context.Background(), ref, api.CardMoveRequest{Column: column})
	if err != nil {
		return fmt.Errorf("POST /cards/%s/move: %w", ref, err)
	}
	card, err := cardResult("POST /cards/"+ref+"/move", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

func cmdRestart(stdout io.Writer, c *api.ClientWithResponses, ref string, req api.CardRestartRequest) error {
	resp, err := c.RestartCardWithResponse(context.Background(), ref, req)
	if err != nil {
		return fmt.Errorf("POST /cards/%s/restart: %w", ref, err)
	}
	card, err := cardResult("POST /cards/"+ref+"/restart", resp.StatusCode(), http.StatusOK, resp.Body, resp.JSON200)
	if err != nil {
		return err
	}
	return printCardSummary(stdout, card)
}

// readContent reads card content from stdin when from is "-", otherwise from the named file.
func readContent(stdin io.Reader, from string) (string, error) {
	var data []byte
	var err error
	if from == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(from)
	}
	if err != nil {
		return "", fmt.Errorf("read card content: %w", err)
	}
	return string(data), nil
}

func cardResult(op string, status, want int, body []byte, card *api.Card) (*api.Card, error) {
	if err := statusError(op, status, want, body); err != nil {
		return nil, err
	}
	if card == nil {
		return nil, fmt.Errorf("decode card: not JSON\n%s", body)
	}
	return card, nil
}

// statusError reports a status other than want the way every card verb does: the API error
// when the body carries one, else the operation, status and raw body.
func statusError(op string, status, want int, body []byte) error {
	if status != want {
		return apiError(op, status, body)
	}
	return nil
}

func printCardSummary(w io.Writer, card *api.Card) error {
	var buf strings.Builder
	fmt.Fprintf(&buf, "%s\nposition: %s\n%s", card.Id, position(*card), waitingOn(*card))
	for _, n := range card.Notes {
		fmt.Fprintf(&buf, "note: %s\n", n)
	}
	_, err := io.WriteString(w, buf.String())
	return err
}

// waitingOn reports the dependencies a card is still waiting for, or "" when none.
func waitingOn(c api.Card) string {
	if len(c.WaitingOn) == 0 {
		return ""
	}
	return "waiting on " + strings.Join(c.WaitingOn, ", ") + "\n"
}

// position writes where a card is, and what it waits on: a restart, its run or an answer.
func position(c api.Card) string {
	p := c.Position.Column
	if c.Position.SubColumn != nil {
		p += "/" + string(*c.Position.SubColumn)
	}
	switch {
	case c.Failed:
		p += fmt.Sprintf(" (failed, attempt %d)", c.Attempts)
	case c.Running != "":
		p += " (running " + c.Running + ")"
	case c.Awaiting != "":
		p += " (awaiting " + c.Awaiting + ")"
	}
	return p
}

// apiError reports an error response, using its code and message when it is an api.Error.
func apiError(op string, status int, body []byte) error {
	var e api.Error
	if json.Unmarshal(body, &e) == nil && e.Error.Code != "" {
		return fmt.Errorf("%s: %s", e.Error.Code, e.Error.Message)
	}
	return fmt.Errorf("%s: %d\n%s", op, status, body)
}

// newClient builds the generated API client, giving client a 5s timeout when it has none.
func newClient(client *http.Client, addr string) *api.ClientWithResponses {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	} else if client.Timeout == 0 {
		c := *client
		c.Timeout = 5 * time.Second
		client = &c
	}
	c, _ := api.NewClientWithResponses(baseURL(addr), api.WithHTTPClient(client))
	return c
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func baseURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/")
	}
	return "http://" + addr
}

func cmdAgents(stdout io.Writer, c *api.ClientWithResponses, jsonOut bool) error {
	resp, err := c.GetAgentsWithResponse(context.Background())
	if err != nil {
		return fmt.Errorf("GET /agents: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /agents", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return fmt.Errorf("decode agents: not JSON\n%s", resp.Body)
	}
	if jsonOut {
		return printJSON(stdout, resp.JSON200)
	}
	_, err = io.WriteString(stdout, renderAgents(*resp.JSON200))
	return err
}

func cmdAgentsSet(stdout io.Writer, c *api.ClientWithResponses, n int) error {
	resp, err := c.SetAgentsWithResponse(context.Background(), api.AgentsSetRequest{Agents: n})
	if err != nil {
		return fmt.Errorf("PUT /agents: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("PUT /agents", resp.StatusCode(), resp.Body)
	}
	set := resp.JSON200
	if set == nil {
		return fmt.Errorf("decode agents: not JSON\n%s", resp.Body)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "agent slots: %d (was %d)\n", set.Agents.Slots, set.Previous)
	if set.Agents.Held > set.Agents.Slots {
		fmt.Fprintf(&b, "burning down: %d of %d slots held; nothing running is stopped, and no agent starts until a slot is free\n",
			set.Agents.Held, set.Agents.Slots)
	}
	if set.Note != "" {
		fmt.Fprintf(&b, "note: %s\n", set.Note)
	}
	b.WriteString(renderAgents(set.Agents))
	_, err = io.WriteString(stdout, b.String())
	return err
}

// renderAgents writes how many slots are held and a row for each.
func renderAgents(a api.HealthAgents) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d agent slots held\n", a.Held, a.Slots)
	if len(a.Running) == 0 {
		return b.String()
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SLOT\tCARD\tPROJECT\tPI\tLOG")
	for _, r := range a.Running {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", r.Slot, r.CardId, r.Project, r.PiStatus, r.LogUrl)
	}
	tw.Flush()
	return b.String()
}

// logTarget reads arg as an agent slot when it is a number and asCard is not set, else as a
// card ref.
func logTarget(arg string, asCard bool) api.ReadRunLogParams {
	if n, err := strconv.Atoi(arg); err == nil && n >= 0 && !asCard {
		return api.ReadRunLogParams{Slot: &n}
	}
	return api.ReadRunLogParams{Card: &arg}
}

// runTarget reads a run's log by its id.
func runTarget(id string) api.ReadRunLogParams {
	return api.ReadRunLogParams{Run: &id}
}

func cmdSession(stdout, stderr io.Writer, c *api.ClientWithResponses, project, board, sub, path string) error {
	if sub == "cat" {
		return cmdSessionCat(stdout, stderr, c, project, board, path)
	}
	if sub == "ls" {
		return cmdSessionLs(stdout, c, project, board, path)
	}
	return cmdSessionDiff(stdout, stderr, c, project, board, path)
}

// resolveSessionProject picks the only served project from GET /health, or reports why it
// cannot: no projects or several, in which case the caller must pass --project.
func resolveSessionProject(c *api.ClientWithResponses) (string, error) {
	resp, err := c.GetHealthWithResponse(context.Background())
	if err != nil {
		return "", fmt.Errorf("GET /health: %w", err)
	}
	h := resp.JSON200
	if h == nil {
		h = resp.JSON503
	}
	if h == nil {
		return "", apiError("GET /health", resp.StatusCode(), resp.Body)
	}
	names := make([]string, 0, len(h.Projects))
	for _, p := range h.Projects {
		names = append(names, p.Name)
	}
	switch len(names) {
	case 1:
		return names[0], nil
	case 0:
		return "", errors.New("no served projects: pass --project owner/repo")
	default:
		return "", fmt.Errorf("several served projects (%s): pass --project owner/repo", strings.Join(names, ", "))
	}
}

func cmdSessionCat(stdout, stderr io.Writer, c *api.ClientWithResponses, project, board, path string) error {
	resp, err := c.GetSessionFileWithResponse(context.Background(), &api.GetSessionFileParams{Project: project, Board: board, Path: path})
	if err != nil {
		return fmt.Errorf("GET /session/file: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /session/file", resp.StatusCode(), resp.Body)
	}
	f := resp.JSON200
	if f == nil {
		return fmt.Errorf("decode session file: not JSON\n%s", resp.Body)
	}
	if f.Truncated {
		fmt.Fprintf(stderr, "(the first %d of %d bytes)\n", len(f.Content), f.Size)
	}
	if f.Binary {
		return nil
	}
	_, err = io.WriteString(stdout, f.Content)
	return err
}

func cmdSessionLs(stdout io.Writer, c *api.ClientWithResponses, project, board, path string) error {
	params := api.GetSessionTreeParams{Project: project, Board: board}
	if path != "" {
		params.Path = &path
	}
	resp, err := c.GetSessionTreeWithResponse(context.Background(), &params)
	if err != nil {
		return fmt.Errorf("GET /session/tree: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /session/tree", resp.StatusCode(), resp.Body)
	}
	tree := resp.JSON200
	if tree == nil {
		return fmt.Errorf("decode session tree: not JSON\n%s", resp.Body)
	}
	_, err = io.WriteString(stdout, sessionTreeTable(tree.Entries))
	return err
}

// sessionTreeTable renders one directory level as KIND PATH SIZE GIT IGNORED, using - for an
// empty git code and yes/- for ignored.
func sessionTreeTable(entries []api.SessionTreeEntry) string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "KIND\tPATH\tSIZE\tGIT\tIGNORED")
	for _, e := range entries {
		git := e.Git
		if git == "" {
			git = "-"
		}
		ignored := "-"
		if e.Ignored {
			ignored = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", e.Kind, e.Path, e.Size, git, ignored)
	}
	tw.Flush()
	return b.String()
}

func cmdSessionDiff(stdout, stderr io.Writer, c *api.ClientWithResponses, project, board, path string) error {
	params := api.GetSessionDiffParams{Project: project, Board: board}
	if path != "" {
		params.Path = &path
	}
	resp, err := c.GetSessionDiffWithResponse(context.Background(), &params)
	if err != nil {
		return fmt.Errorf("GET /session/diff: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /session/diff", resp.StatusCode(), resp.Body)
	}
	d := resp.JSON200
	if d == nil {
		return fmt.Errorf("decode session diff: not JSON\n%s", resp.Body)
	}
	if d.Truncated {
		fmt.Fprintf(stderr, "(truncated at %d bytes)\n", len(d.Content))
	}
	_, err = io.WriteString(stdout, d.Content)
	return err
}

func cmdRuns(stdout io.Writer, c *api.ClientWithResponses, ref string) error {
	resp, err := c.GetCardRunsWithResponse(context.Background(), ref)
	if err != nil {
		return fmt.Errorf("GET /cards/%s/runs: %w", ref, err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /cards/"+ref+"/runs", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return fmt.Errorf("decode runs: not JSON\n%s", resp.Body)
	}
	_, err = io.WriteString(stdout, runsTable(resp.JSON200.Runs))
	return err
}

// runsTable renders a card's runs as a table; a nil exit code and no log are -.
func runsTable(runs []api.CardRunItem) string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tCOLUMN\tSTEP\tKIND\tATTEMPT\tSTARTED\tENDED\tOUTCOME\tEXIT\tMODEL\tLOG")
	for _, r := range runs {
		exit := "-"
		if r.ExitCode != nil {
			exit = strconv.Itoa(*r.ExitCode)
		}
		log := "-"
		if r.HasLog {
			log = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Id, r.Column, r.Step, r.Kind, r.Attempt, r.StartedAt, r.EndedAt, r.Outcome, exit, r.Model, log)
	}
	tw.Flush()
	return b.String()
}

func cmdLogs(stdout, stderr io.Writer, c *api.ClientWithResponses, target api.ReadRunLogParams) error {
	resp, err := c.ReadRunLogWithResponse(context.Background(), &target)
	if err != nil {
		return fmt.Errorf("GET /logs: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /logs", resp.StatusCode(), resp.Body)
	}
	l := resp.JSON200
	if l == nil {
		return fmt.Errorf("decode log: not JSON\n%s", resp.Body)
	}
	if l.Truncated {
		fmt.Fprintf(stderr, "(the last %d of %d bytes)\n", len(l.Content), l.Size)
	}
	_, err = io.WriteString(stdout, l.Content)
	return err
}

// cmdLogsFollow prints a run's log from its start as it grows, until the run ends or ctx does.
func cmdLogsFollow(ctx context.Context, stdout, stderr io.Writer, addr string, target api.ReadRunLogParams) error {
	q := url.Values{}
	switch {
	case target.Run != nil:
		q.Set("run", *target.Run)
	case target.Slot != nil:
		q.Set("slot", fmt.Sprint(*target.Slot))
	default:
		q.Set("card", *target.Card)
	}
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(baseURL(addr), "http")+"/ws/logs?"+q.Encode(), nil)
	if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(resp.Body)
		return apiError("GET /ws/logs", resp.StatusCode, body)
	}
	if err != nil {
		return fmt.Errorf("GET /ws/logs: %w", err)
	}
	defer conn.CloseNow()
	for {
		_, data, err := conn.Read(ctx)
		var closed websocket.CloseError
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.As(err, &closed):
			return fmt.Errorf("log stream closed: %s (%d)", closed.Reason, closed.Code)
		case err != nil:
			return fmt.Errorf("log stream: %w", err)
		}
		var m struct {
			Type string `json:"type"`
			Data struct {
				Run     string `json:"run"`
				Text    string `json:"text"`
				Outcome string `json:"outcome"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("decode log message: %w", err)
		}
		if m.Type == boardstream.TypeEnd {
			fmt.Fprintf(stderr, "run %s ended: %s\n", m.Data.Run, m.Data.Outcome)
			return nil
		}
		if _, err := io.WriteString(stdout, m.Data.Text); err != nil {
			return err
		}
	}
}
