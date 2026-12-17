package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

var osExit = os.Exit

func main() {
	osExit(run(os.Args[1:], os.Stderr, net.Listen, http.Serve))
}

type listenFunc func(network, address string) (net.Listener, error)
type serveFunc func(net.Listener, http.Handler) error

func run(args []string, stderr io.Writer, listen listenFunc, serve serveFunc) int {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listenAddr := fs.String("listen", runtime.DefaultListen, "HTTP listen address")
	agents := fs.Int("agents", runtime.DefaultAgentSlots, "agent slot pool size (N)")
	logRoot := fs.String("log-root", runtime.DefaultLogRoot(), "base directory for run logs (empty to omit)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *agents < 0 {
		fmt.Fprintln(stderr, "--agents must be >= 0")
		return 2
	}

	snap := runtime.New(*listenAddr, *agents, *logRoot)
	srv := httpserver.New(snap)

	ln, err := listen("tcp", *listenAddr)
	if err != nil {
		fmt.Fprintf(stderr, "listen %s: %v\n", *listenAddr, err)
		return 1
	}
	snap.SetListen(ln.Addr().String())

	log.SetOutput(stderr)
	log.Printf("ai-harness server listening on http://%s", ln.Addr().String())
	if err := serve(ln, srv.Handler()); err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return 0
}
