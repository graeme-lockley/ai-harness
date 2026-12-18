package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
)

var osExit = os.Exit

// deps are the host seams run needs; tests replace them.
type deps struct {
	listen      func(network, address string) (net.Listener, error)
	getenv      func(string) string
	resolveHome func(flag string, getenv func(string) string) (string, error)
	openStore   func(ctx context.Context, path string) (*store.Store, error)
	git         gitclient.Git
	remoteFor   func(githubrepo.Repo) string
}

func defaultDeps() deps {
	return deps{
		listen:      net.Listen,
		getenv:      os.Getenv,
		resolveHome: syshome.Resolve,
		openStore:   store.Open,
		git:         gitclient.Exec{},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stderr, defaultDeps())
	stop()
	osExit(code)
}

func run(ctx context.Context, args []string, stderr io.Writer, d deps) int {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listenAddr := fs.String("listen", runtime.DefaultListen, "HTTP listen address")
	agents := fs.Int("agents", runtime.DefaultAgentSlots, "agent slot pool size (N)")
	home := fs.String("home", "", "harness root ($SYSTEM_HOME); default $SYSTEM_HOME or ~/.ai-harness")
	repos := fs.String("repos", "", "comma-separated GitHub URLs to serve, in serving order")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *agents < 0 {
		fmt.Fprintln(stderr, "--agents must be >= 0")
		return 2
	}

	root, err := d.resolveHome(*home, d.getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	layout, err := syshome.Ensure(root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	snap := runtime.New(*listenAddr, *agents, layout.RunsDir())
	var registrar httpserver.ProjectRegistrar
	st, err := d.openStore(ctx, layout.StoreDB())
	if err != nil {
		fmt.Fprintf(stderr, "store unavailable: %v\n", err)
		snap.SetStore(layout.StoreDB(), err, nil)
	} else {
		defer st.Close()
		reg := project.New(st, d.git, layout.ReposDir(), d.remoteFor)
		if err := reg.Start(ctx, splitRepos(*repos)); err != nil {
			fmt.Fprintf(stderr, "--repos: %v\n", err)
			return 1
		}
		snap.SetStore(layout.StoreDB(), nil, reg)
		registrar = reg
	}

	ln, err := d.listen("tcp", *listenAddr)
	if err != nil {
		fmt.Fprintf(stderr, "listen %s: %v\n", *listenAddr, err)
		return 1
	}
	snap.SetListen(ln.Addr().String())

	hs := &http.Server{Handler: httpserver.New(snap, registrar).Handler()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- hs.Serve(ln) }()

	log.SetOutput(stderr)
	log.Printf("ai-harness server listening on http://%s (home %s)", ln.Addr().String(), layout.Root)

	select {
	case err := <-serveErr:
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdownCtx)
		return 0
	}
}

func splitRepos(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
