package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/coordinator"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
)

var osExit = os.Exit

// git is what the server needs from git: definition clones for the registry and workspaces
// for the executor.
type git interface {
	gitclient.Git
	execute.Git
}

// deps are the host seams run needs; tests replace them.
type deps struct {
	listen      func(network, address string) (net.Listener, error)
	getenv      func(string) string
	resolveHome func(flag string, getenv func(string) string) (string, error)
	openStore   func(ctx context.Context, path string) (*store.Store, error)
	openLog     func(path string) (*os.File, error)
	newGit      func(log *slog.Logger) git
	remoteFor   func(githubrepo.Repo) string
	probePi     func() api.HealthPi
	shutdown    func(hs *http.Server, ctx context.Context) error
}

func defaultDeps() deps {
	return deps{
		listen:      net.Listen,
		getenv:      os.Getenv,
		resolveHome: syshome.Resolve,
		openStore:   store.Open,
		openLog:     logging.OpenFile,
		newGit:      func(log *slog.Logger) git { return gitclient.Exec{Log: log} },
		probePi:     runtime.ProbePi,
		shutdown:    (*http.Server).Shutdown,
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
	logLevel := fs.String("log-level", "info", "server log level: debug, info, warn or error")
	logFormat := fs.String("log-format", "text", "server log format: text or json")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *agents < 0 {
		fmt.Fprintln(stderr, "--agents must be >= 0")
		return 2
	}
	if _, err := logging.New(io.Discard, *logLevel, *logFormat); err != nil {
		fmt.Fprintln(stderr, err)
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
	logFile, err := d.openLog(layout.ServerLog())
	if err != nil {
		fmt.Fprintf(stderr, "open server log: %v\n", err)
		return 1
	}
	defer logFile.Close()
	log, _ := logging.New(io.MultiWriter(stderr, logFile), *logLevel, *logFormat)

	snap := runtime.New(*listenAddr, *agents, layout.RunsDir(), layout.ServerLog())
	pi := d.probePi()
	piPath := ""
	if pi.Available {
		piPath = pi.Detail
	}
	log.InfoContext(ctx, "pi probed", "found", pi.Available, "path", piPath)

	var registrar httpserver.ProjectRegistrar
	var boards httpserver.BoardLister
	var cardSvc httpserver.CardService
	stopLoop := func() {}
	hub := boardstream.New(log)
	st, err := d.openStore(ctx, layout.StoreDB())
	if err != nil {
		log.ErrorContext(ctx, "store will not open", "path", layout.StoreDB(), "err", err)
		snap.SetStore(layout.StoreDB(), err, nil)
	} else {
		defer st.Close()
		from, to := st.Migrated()
		log.InfoContext(ctx, "store opened", "path", st.Path(), "from_version", from, "to_version", to)
		g := d.newGit(log)
		reg := project.New(st, g, layout.ReposDir(), d.remoteFor, log)
		if err := reg.Start(ctx, splitRepos(*repos)); err != nil {
			log.ErrorContext(ctx, "repos failed", "err", err)
			return 1
		}
		snap.SetStore(layout.StoreDB(), nil, reg)
		registrar = reg
		boards = reg
		svc := cards.New(st, reg, log)
		svc.SetWorkspaces(cards.Workspaces{Agents: *agents, Dir: layout.WorkspacesDir(), RunLogs: layout.RunsDir()})
		if err := svc.Requeue(ctx); err != nil {
			log.ErrorContext(ctx, "requeue failed", "err", err)
			return 1
		}
		cardSvc = svc
		runner := execute.New(g, layout.Root, log)
		loop := coordinator.New(svc, reg, runner, log)
		svc.SetNotifier(loop.Wake)
		st.SetCommitted(func(int64) { hub.Changed() })
		reg.SetNotifier(func(projectID string) {
			loop.Wake(projectID)
			hub.Changed()
		})
		loopCtx, cancelLoop := context.WithCancel(ctx)
		loopDone := make(chan struct{})
		go func() {
			loop.Run(loopCtx)
			close(loopDone)
		}()
		stopLoop = func() {
			cancelLoop()
			<-loopDone
			runner.Wait()
		}
		defer stopLoop()
	}

	ln, err := d.listen("tcp", *listenAddr)
	if err != nil {
		log.ErrorContext(ctx, "listen failed", "listen", *listenAddr, "err", err)
		return 1
	}
	snap.SetListen(ln.Addr().String())

	srv := httpserver.New(snap, registrar, boards, cardSvc, log)
	srv.SetHub(hub)
	hs := &http.Server{Handler: srv.Handler()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- hs.Serve(ln) }()

	log.InfoContext(ctx, "server started", "listen", ln.Addr().String(), "home", layout.Root,
		"agents", *agents, "log_level", *logLevel)

	select {
	case err := <-serveErr:
		log.ErrorContext(ctx, "serve failed", "err", err)
		return 1
	case <-ctx.Done():
		log.Info("server stopping")
		hub.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := d.shutdown(hs, shutdownCtx); err != nil {
			log.Warn("shutdown failed", "err", err)
		}
		stopLoop()
		log.Info("server stopped")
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
