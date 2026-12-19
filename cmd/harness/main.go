package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// Test seam for covering main without ending the process.
var osExit = os.Exit

var commandUsage = map[string]string{
	"health":  "Usage: harness health [--addr host:port]",
	"project": "Usage: harness project add <github-url> [--addr host:port]",
	"status":  "Usage: harness status [--json] [--addr host:port]",
}

func main() {
	osExit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv, http.DefaultClient))
}

func run(
	args []string,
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
	case "help", "-h", "--help":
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
	var pos []string
	jsonOut := false
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--json" && cmd == "status":
			jsonOut = true
		case rest[i] == "--addr":
			if i+1 >= len(rest) {
				fmt.Fprintln(stderr, "--addr requires a value")
				return 2
			}
			addr = rest[i+1]
			i++
		case rest[i] == "-h" || rest[i] == "--help":
			fmt.Fprintln(stdout, commandUsage[cmd])
			return 0
		case strings.HasPrefix(rest[i], "-"):
			fmt.Fprintf(stderr, "unknown argument: %s\n", rest[i])
			return 2
		default:
			pos = append(pos, rest[i])
		}
	}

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
		if len(pos) != 0 {
			fmt.Fprintln(stderr, commandUsage[cmd])
			return 2
		}
		err = cmdStatus(stdout, client, addr, jsonOut)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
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

Environment:
  HARNESS_ADDR   default server address (default %s)
`, runtime.DefaultListen)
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

func cmdStatus(stdout io.Writer, client *http.Client, addr string, jsonOut bool) error {
	resp, err := newClient(client, addr).GetBoardsWithResponse(context.Background())
	if err != nil {
		return fmt.Errorf("GET /boards: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /boards", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return fmt.Errorf("decode boards: not JSON\n%s", resp.Body)
	}
	if jsonOut {
		return printJSON(stdout, resp.JSON200)
	}
	_, err = io.WriteString(stdout, renderStatus(*resp.JSON200))
	return err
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
			if b.State == api.BoardStateInvalid {
				fmt.Fprintf(tw, "  %s (priority %d) invalid:\n", b.Id, b.Priority)
				for _, e := range b.Errors {
					fmt.Fprintf(tw, "    - %s\n", e)
				}
				continue
			}
			fmt.Fprintf(tw, "  %s (priority %d)\n", b.Id, b.Priority)
			for _, c := range b.Columns {
				wip := "unlimited"
				if c.Wip != nil {
					wip = fmt.Sprint(*c.Wip)
				}
				fmt.Fprintf(tw, "    %s\twip %s\tready %d\tdoing %d\tdone %d\tpublished %d\n",
					c.Id, wip, len(c.Ready), len(c.Doing), len(c.Done), len(c.Published))
			}
			fmt.Fprintf(tw, "    closed %d\tstranded %d\n", len(b.Closed), len(b.Stranded))
		}
	}
	tw.Flush()
	return buf.String()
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
