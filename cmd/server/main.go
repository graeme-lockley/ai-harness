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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	agentpool "github.com/graeme-lockley/ai-harness/internal/agents"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/coordinator"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/onboarding"
	"github.com/graeme-lockley/ai-harness/internal/overview"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/report"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
	"github.com/graeme-lockley/ai-harness/internal/session"
	"github.com/graeme-lockley/ai-harness/internal/sessionfiles"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
	"github.com/graeme-lockley/ai-harness/internal/skills"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
	"github.com/graeme-lockley/ai-harness/internal/systemrestart"
)

var osExit = os.Exit

// git is what the server needs from git: the executor's workspace operations plus the pull the
// registry does on definition clones and the history read the report service does. It does not
// embed gitclient.Git, which would declare Clone a second time.
type git interface {
	execute.Git
	Pull(ctx context.Context, dir string) (from, to string, err error)
	RemoteMain(ctx context.Context, remote string) (bool, error)
	CommitsTouching(ctx context.Context, dir string, from, to time.Time, paths ...string) ([]gitclient.PathCommit, error)
}

// deps are the host seams run needs; tests replace them.
type deps struct {
	listen        func(network, address string) (net.Listener, error)
	getenv        func(string) string
	resolveHome   func(flag string, getenv func(string) string) (string, error)
	openStore     func(ctx context.Context, path string) (*store.Store, error)
	openLog       func(path string) (*os.File, error)
	newGit        func(log *slog.Logger) git
	remoteFor     func(githubrepo.Repo) string
	probePi       func() api.HealthPi
	shutdown      func(hs *http.Server, ctx context.Context) error
	executable    func() (string, error)
	environ       func() []string
	newRestart    func(systemrestart.Config, *slog.Logger) httpserver.SystemRestart
	newOnboarding func(onboarding.Config) httpserver.Onboarder
	runUpdater    func(string) int
	syncSkills    func(context.Context, string, *slog.Logger) error
}

func defaultDeps() deps {
	return deps{
		listen:      net.Listen,
		getenv:      os.Getenv,
		resolveHome: syshome.Resolve,
		openStore:   store.Open,
		openLog:     logging.OpenFile,
		newGit:      func(log *slog.Logger) git { return execute.ExecGit{Exec: gitclient.Exec{Log: log}} },
		probePi:     runtime.ProbePi,
		shutdown:    (*http.Server).Shutdown,
		executable:  os.Executable,
		environ:     os.Environ,
		newRestart: func(cfg systemrestart.Config, log *slog.Logger) httpserver.SystemRestart {
			return systemrestart.NewService(cfg, log)
		},
		newOnboarding: func(cfg onboarding.Config) httpserver.Onboarder { return onboarding.New(cfg) },
		runUpdater:    updaterMode,
		syncSkills:    skills.Reconcile,
	}
}

// runUpdaterSpec is the updater body seam so tests never run the real updater.
var runUpdaterSpec = func(spec systemrestart.Spec) int {
	return systemrestart.Run(spec, systemrestart.DefaultUpdaterDeps())
}

func updaterMode(specPath string) int {
	spec, err := systemrestart.LoadSpec(specPath)
	if err != nil {
		return 1
	}
	return runUpdaterSpec(spec)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := runMain(ctx, os.Args[1:], os.Stderr, defaultDeps())
	stop()
	osExit(code)
}

// runMain dispatches the hidden detached updater mode before ordinary flag parsing.
func runMain(ctx context.Context, args []string, stderr io.Writer, d deps) int {
	if len(args) > 0 && args[0] == "__restart-updater" {
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: harness-server __restart-updater <spec-path>")
			return 2
		}
		return d.runUpdater(args[1])
	}
	return run(ctx, args, stderr, d)
}

func run(ctx context.Context, args []string, stderr io.Writer, d deps) int {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listenAddr := fs.String("listen", runtime.DefaultListen, "HTTP listen address")
	agents := fs.Int("agents", runtime.DefaultAgentSlots, "agent slot pool size (N)")
	sessionIdle := fs.Duration("session-idle", session.DefaultIdle, "idle duration before a live project session ends")
	home := fs.String("home", "", "harness root ($SYSTEM_HOME); default $SYSTEM_HOME or ~/.ai-harness")
	repos := fs.String("repos", "", "comma-separated GitHub URLs to serve, in serving order")
	logLevel := fs.String("log-level", "info", "server log level: debug, info, warn or error")
	logFormat := fs.String("log-format", "text", "server log format: text or json")
	runnerPath := fs.String("runner", "", "Pi runner binary; default harness-runner beside this executable")
	uiOrigin := fs.String("ui-origin", "", "comma-separated browser origins allowed besides the default UI origins")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *agents < 0 {
		fmt.Fprintln(stderr, "--agents must be >= 0")
		return 2
	}
	if *sessionIdle <= 0 {
		fmt.Fprintln(stderr, "--session-idle must be > 0")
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

	if err := d.syncSkills(ctx, layout.SkillsDir(), log); err != nil {
		log.ErrorContext(ctx, "skills sync failed", "dir", layout.SkillsDir(), "err", err)
		return 1
	}

	cfgPath := filepath.Join(layout.Root, serverconfig.FileName)
	cfg, err := serverconfig.Load(cfgPath)
	if err != nil {
		log.ErrorContext(ctx, "server config invalid", "path", cfgPath, "err", err)
		return 1
	}
	log.InfoContext(ctx, "server config loaded", "path", cfgPath, "models", cfg.ModelNames())
	fromFlag := false
	fromSessionIdleFlag := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "agents":
			fromFlag = true
		case "session-idle":
			fromSessionIdleFlag = true
		}
	})
	if !fromFlag && cfg.Agents != nil {
		*agents = *cfg.Agents
	}
	if !fromSessionIdleFlag {
		*sessionIdle = cfg.SessionIdleDuration()
	}
	pool := agentpool.New(*agents, cfgPath, fromFlag, log)

	snap := runtime.New(*listenAddr, *agents, layout.RunsDir(), layout.ServerLog())
	snap.SetAgents(pool)
	snap.SetModels(cfg.ModelNames())
	pi := d.probePi()
	piPath := ""
	if pi.Available {
		piPath = pi.Detail
	}
	log.InfoContext(ctx, "pi probed", "found", pi.Available, "path", piPath)
	if *runnerPath == "" {
		*runnerPath = besideExecutable(d.executable, "harness-runner")
	}
	info, err := os.Stat(*runnerPath)
	log.InfoContext(ctx, "runner probed", "found", err == nil && info.Mode().IsRegular(), "path", *runnerPath)

	var registrar httpserver.ProjectRegistrar
	var inspector httpserver.ProjectInspector
	var boards httpserver.BoardLister
	var freezer httpserver.BoardFreezer
	var cardSvc httpserver.CardService
	var runLogs httpserver.RunLogs
	var reportSvc httpserver.Reporter
	var overviewSvc httpserver.Overview
	var sessionFiles *sessionfiles.Service
	var agentHub *runner.Hub
	var sessionSvc *session.Service
	var onboarder httpserver.Onboarder
	defer func() {
		if onboarder != nil {
			onboarder.Shutdown()
		}
	}()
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
		reg.SetModels(cfg.Defines)
		boardState := boardstate.New(st)
		reg.SetBoardLifecycle(boardState)
		if err := reg.Start(ctx, splitRepos(*repos)); err != nil {
			log.ErrorContext(ctx, "repos failed", "err", err)
			return 1
		}
		snap.SetStore(layout.StoreDB(), nil, reg)
		registrar = reg
		inspector = reg
		boards = reg
		freezer = boardState
		svc := cards.New(st, reg, log)
		svc.SetFreezeState(boardState)
		reportSvc = report.New(st, reg, reg, g, log)
		svc.SetWorkspaces(cards.Workspaces{Agents: *agents, Dir: layout.WorkspacesDir(), RunLogs: layout.RunsDir()})
		svc.SetServerConfig(cfg)
		if err := svc.Requeue(ctx); err != nil {
			log.ErrorContext(ctx, "requeue failed", "err", err)
			return 1
		}
		cardSvc, runLogs = svc, svc
		sessionProjects := newSessionProjects(reg, d.remoteFor)
		sessionManager := sessionws.New(sessionws.Exec{Exec: gitclient.Exec{Log: log}},
			sessionProjects, layout.WorkspacesDir(), log)
		sessionFiles = sessionfiles.New(newSessionWorkspaces(sessionManager, sessionProjects), log)
		executor := execute.New(g, layout.Root, log)
		agentHub = runner.New(*runnerPath, log)
		buildOnboarding := d.newOnboarding
		if buildOnboarding == nil {
			buildOnboarding = func(cfg onboarding.Config) httpserver.Onboarder { return onboarding.New(cfg) }
		}
		onboarder = buildOnboarding(onboarding.Config{
			Git:           gitclient.Exec{Log: log},
			Projects:      reg,
			Register:      reg,
			Transient:     agentHub,
			Models:        cfg,
			RemoteFor:     d.remoteFor,
			WorkspacesDir: layout.WorkspacesDir(),
			RunsDir:       layout.RunsDir(),
			Log:           log,
		})
		sessionSvc = session.New(session.Config{
			Projects:   reg,
			Workspaces: session.ManagerWorkspaces(sessionManager),
			Runner:     session.HubRunner(agentHub),
			Models:     cfg,
			Cards:      svc,
			RunsDir:    layout.RunsDir(),
			Idle:       *sessionIdle,
			Log:        log,
			CLIDir:     executableDir(d.executable),
		})
		reg.SetBoardLifecycle(boardLifecycle{state: boardState, sessions: sessionSvc})
		snap.SetSessions(sessionSvc)
		executor.SetAgents(agentHub)
		executor.SetMirror(reg)
		pool.SetSlots(svc, agentHub.Status)
		loop := coordinator.New(svc, reg, executor, log)
		loop.SetMirror(reg)
		loop.SetLandWait(svc)
		svc.SetLandConfig(executor)
		pool.SetHooks(svc.SetAgents, loop.WakeAll, hub.Changed)
		agentHub.SetOnStatus(hub.Changed)
		svc.SetNotifier(loop.Wake)
		svc.SetSlotNotifier(loop.WakeAll)
		boardState.SetNotifier(loop.Wake)
		overviewSvc = overview.New(st, reg, boardState, pool, loop, log)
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
			executor.Wait()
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
	srv.SetGuard(httpserver.NewGuard(ln.Addr().String(), splitOrigins(*uiOrigin)))
	srv.SetProjectInspector(inspector)
	srv.SetBoardFreezer(freezer)
	if onboarder != nil {
		srv.SetOnboarder(onboarder)
	}
	exe, _ := d.executable()
	srv.SetSystemRestart(d.newRestart(systemrestart.Config{
		Executable: exe,
		Args:       append([]string(nil), args...),
		ServerPID:  os.Getpid(),
		Listen:     ln.Addr().String(),
		LogPath:    layout.RestartLog(),
		LogsDir:    layout.LogsDir(),
		Env:        d.environ(),
	}, log))
	srv.SetHub(hub)
	srv.SetAgents(pool)
	if sessionSvc != nil {
		srv.SetSessions(sessionSvc)
	}
	if runLogs != nil {
		srv.SetLogs(runLogs)
	}
	srv.SetReport(reportSvc)
	srv.SetOverview(overviewSvc)
	if sessionFiles != nil {
		srv.SetSessionFiles(sessionFiles)
	}
	if agentHub != nil {
		agentHub.SetAddr(ln.Addr().String())
		srv.SetRunner(agentHub)
	}
	hs := &http.Server{Handler: srv.Handler()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- hs.Serve(ln) }()

	log.InfoContext(ctx, "server started", "listen", ln.Addr().String(), "home", layout.Root,
		"agents", *agents, "session_idle", sessionIdle.String(), "log_level", *logLevel)

	select {
	case err := <-serveErr:
		log.ErrorContext(ctx, "serve failed", "err", err)
		return 1
	case <-ctx.Done():
		log.Info("server stopping")
	case <-srv.RestartRequested():
		log.Info("server restarting")
	}
	if sessionSvc != nil {
		sessionSvc.EndAll()
	}
	if onboarder != nil {
		onboarder.Shutdown()
		onboarder = nil
	}
	hub.Close()
	if agentHub != nil {
		agentHub.Close()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := d.shutdown(hs, shutdownCtx); err != nil {
		log.Warn("shutdown failed", "err", err)
	}
	stopLoop()
	log.Info("server stopped")
	return 0
}

// besideExecutable is name in the directory of the running executable, or name alone when that
// is unknown.
func besideExecutable(executable func() (string, error), name string) string {
	exe, err := executable()
	if err != nil {
		return name
	}
	return filepath.Join(filepath.Dir(exe), name)
}

// executableDir is the directory of the running executable, where the build puts the harness
// CLI beside the server, or "" when that is unknown.
func executableDir(executable func() (string, error)) string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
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

func splitOrigins(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
