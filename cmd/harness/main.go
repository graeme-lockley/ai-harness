package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// Test seam for covering main without ending the process.
var osExit = os.Exit

var commandUsage = map[string]string{
	"health":  "Usage: harness health [--addr host:port]",
	"project": "Usage: harness project add <github-url> [--addr host:port]",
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
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch {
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

Environment:
  HARNESS_ADDR   default server address (default %s)
`, runtime.DefaultListen)
}

func cmdHealth(stdout io.Writer, client *http.Client, addr string) error {
	url := baseURL(addr) + "/health"
	status, body, err := send(client, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusServiceUnavailable {
		return fmt.Errorf("GET %s: %d\n%s", url, status, body)
	}
	var h api.Health
	if err := json.Unmarshal(body, &h); err != nil {
		return fmt.Errorf("decode health: %w\n%s", err, body)
	}
	if err := printJSON(stdout, h); err != nil {
		return err
	}
	if status == http.StatusServiceUnavailable {
		return errors.New("server reports the store is unavailable")
	}
	return nil
}

func cmdProjectAdd(stdout io.Writer, client *http.Client, addr, githubURL string) error {
	url := baseURL(addr) + "/projects"
	req, _ := json.Marshal(api.ProjectAddRequest{URL: githubURL})
	status, body, err := send(client, http.MethodPost, url, req)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		var e api.Error
		if json.Unmarshal(body, &e) == nil && e.Error.Code != "" {
			return fmt.Errorf("%s: %s", e.Error.Code, e.Error.Message)
		}
		return fmt.Errorf("POST %s: %d\n%s", url, status, body)
	}
	var p api.Project
	if err := json.Unmarshal(body, &p); err != nil {
		return fmt.Errorf("decode project: %w\n%s", err, body)
	}
	return printJSON(stdout, p)
}

func send(client *http.Client, method, url string, body []byte) (int, []byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	} else if client.Timeout == 0 {
		c := *client
		c.Timeout = 5 * time.Second
		client = &c
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("read body: %w", err)
	}
	return resp.StatusCode, b, nil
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
