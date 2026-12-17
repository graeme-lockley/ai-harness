package main

import (
	"encoding/json"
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

	switch args[0] {
	case "health":
		base := runtime.DefaultListen
		if v := getenv("HARNESS_ADDR"); v != "" {
			base = v
		}
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--addr":
				if i+1 >= len(rest) {
					fmt.Fprintln(stderr, "--addr requires a value")
					return 2
				}
				base = rest[i+1]
				i++
			case "-h", "--help":
				fmt.Fprintln(stdout, "Usage: harness health [--addr host:port]")
				return 0
			default:
				fmt.Fprintf(stderr, "unknown argument: %s\n", rest[i])
				return 2
			}
		}
		if err := cmdHealth(stdout, client, base); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "help", "-h", "--help":
		usage(stderr)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `Usage: harness <command>

Commands:
  health [--addr host:port]   GET /health and print JSON

Environment:
  HARNESS_ADDR   default server address (default %s)
`, runtime.DefaultListen)
}

func cmdHealth(stdout io.Writer, client *http.Client, addr string) error {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	} else if client.Timeout == 0 {
		c := *client
		c.Timeout = 5 * time.Second
		client = &c
	}
	url := healthURL(addr)
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s\n%s", url, resp.Status, string(body))
	}

	var h api.Health
	if err := json.Unmarshal(body, &h); err != nil {
		return fmt.Errorf("decode health: %w\n%s", err, string(body))
	}

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(h)
}

func healthURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/") + "/health"
	}
	return "http://" + addr + "/health"
}
