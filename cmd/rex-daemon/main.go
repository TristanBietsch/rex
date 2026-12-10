// Package main is the rex-daemon entry point.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/catalog/settings/luacfg"
	"github.com/tristanbietsch/rex/internal/daemon/boot"
	"github.com/tristanbietsch/rex/internal/daemon/handoff"
	"github.com/tristanbietsch/rex/internal/daemon/ownenv"
	"github.com/tristanbietsch/rex/internal/daemon/server"
	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/daemon/termtext"
	"github.com/tristanbietsch/rex/internal/features/notify"
	"github.com/tristanbietsch/rex/internal/features/overview"
	"github.com/tristanbietsch/rex/internal/features/snapshot"
	"github.com/tristanbietsch/rex/internal/features/summarizer"
	"github.com/tristanbietsch/rex/internal/features/usage"
	"github.com/tristanbietsch/rex/internal/runtime/paths"
	"github.com/tristanbietsch/rex/internal/runtime/rexlog"
	"github.com/tristanbietsch/rex/internal/version"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
	"github.com/tristanbietsch/rex/internal/workspace"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == usage.TapSubcommand {
		os.Exit(runTap(os.Args[2:]))
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "rex-daemon:", err)
		os.Exit(1)
	}
}

// runTap is `rex-daemon statusline-tap --session <id> [--socket path] [--user-settings path]`, the
// status-line command rex gives Claude Code. Its stdout is Claude's status
// line, so it never prints a message of its own; a flag it cannot parse only
// means no usage is sent. It does not start logging or touch any state.
func runTap(args []string) int {
	fs := flag.NewFlagSet(usage.TapSubcommand, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	session := fs.String("session", "", "rex session id")
	socket := fs.String("socket", "", "daemon socket (default: the standard one)")
	userSettings := fs.String("user-settings", "", "absolute path of the user-level Claude settings file")
	if err := fs.Parse(args); err != nil {
		*session = "" // run the user's command, send nothing
	}
	// Claude stops a status line with a signal; it must stop the user's
	// command with it, not leave it running.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return usage.RunTap(ctx, usage.TapOptions{
		Session: *session, Socket: *socket, UserSettings: *userSettings,
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
	})
}

// summaryRefusedResend is how often the daemon repeats the refused-endpoint
// SummarizerHealth (a variable so a test can shorten it). Only the event is
// repeated; the reason is logged once at startup.
var summaryRefusedResend = 30 * time.Second

func run(args []string) error {
	// config.lua goes on top of config.yaml for every settings load in this
	// process (the hub, the boot checks), while lua_config is on.
	luacfg.Install()
	// First, before any log, pid or socket file is opened: a daemon whose
	// environment is not filtered yet replaces itself (same pid) with one
	// that holds only the allowlisted variables. A no-op after that, on a
	// hot restart, and with child_env: inherit. The settings and registry
	// reads it does open nothing it keeps.
	if err := boot.ReexecFiltered(syscall.Exec); err != nil {
		return err
	}
	fs := flag.NewFlagSet("rex-daemon", flag.ContinueOnError)
	// Path defaults come from package paths. Without a home directory they
	// are empty, and requireDefaults fails unless the flag was given.
	layout, homeErr := paths.Resolve()
	defaultSocket, socketErr := paths.Socket()
	socketPath := fs.String("socket", defaultSocket, "UDS path")
	stateDir := fs.String("state-dir", layout.DataDir, "state directory")
	toolsPath := fs.String("tools", layout.ToolsFile, "path to tools.yaml override (optional)")
	skillsDir := fs.String("skills-dir", layout.SkillsDir, "skill library directory (rex new -skill)")
	loopsDir := fs.String("loops-dir", layout.LoopsDir, "loop workflow files directory (rex loop)")
	printVersion := fs.Bool("version", false, "print version and exit")
	maxConcurrent := fs.Int("max-concurrent-sessions", 16, "cap on live PTY sessions")
	handoffPath := fs.String("handoff", "", "take over from the previous image of this process (hot restart; internal)")
	handoffCheck := fs.String("handoff-check", "", "check that this build can take over a handoff file, then exit (internal)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *printVersion {
		fmt.Println(version.Version)
		return nil
	}
	if *handoffCheck != "" {
		return runHandoffCheck(*handoffCheck)
	}
	// Hash this binary now, before the file can be replaced, so the build
	// this daemon reports is the code it runs (rex upgrade -if-stale).
	build := handoff.BuildID()
	startedAt := time.Now().UTC()
	if err := requireDefaults(fs, map[string]error{
		"socket": socketErr, "state-dir": homeErr, "tools": homeErr,
	}); err != nil {
		return err
	}

	rexlog.Init("daemon")
	defer rexlog.Close()
	slog.Info("daemon: starting", "version", version.Version, "build", build, "socket", *socketPath, "state_dir", *stateDir, "max_concurrent", *maxConcurrent)

	// Owner-only: sessions hold prompts, cwds and full agent output.
	if err := os.MkdirAll(*stateDir, 0o700); err != nil {
		return fmt.Errorf("state dir: %w", err)
	}
	// One daemon per state dir, held for the process lifetime: taken before
	// any state is read, released last (defers run in reverse).
	// A hot restart hands the lock, the listener and the live PTYs over
	// in this same process; otherwise take the lock as usual.
	var hot *takeover
	var lock *state.Lock
	var err error
	if *handoffPath != "" {
		if hot, err = takeOver(*handoffPath, *stateDir, *socketPath); err != nil {
			slog.Error("daemon: hot restart takeover failed", "err", err)
			return fmt.Errorf("hot restart: %w", err)
		}
		lock = hot.lock
	} else if lock, err = state.AcquireLock(*stateDir); err != nil {
		return lockError(err, *socketPath)
	}
	defer func() {
		if err := lock.Release(); err != nil {
			slog.Warn("daemon: release state lock", "err", err)
		}
	}()
	// Older daemons wrote 0755 dirs and 0644 files; fix them before loading.
	if err := state.TightenPerms(*stateDir); err != nil {
		slog.Warn("daemon: could not make state dir owner-only", "state_dir", *stateDir, "err", err)
	}
	// Only a dir we create is made 0700: an existing socket dir (such as
	// $XDG_RUNTIME_DIR) is not ours to chmod. The socket itself is 0600.
	if err := os.MkdirAll(filepath.Dir(*socketPath), 0o700); err != nil {
		return fmt.Errorf("socket dir: %w", err)
	}

	store := state.NewStore()
	// Under the state lock and before any writer (a hot restart replaced
	// the old daemon in this process): no live WriteMeta owns a temp file.
	state.RemoveStaleMetaTemps(*stateDir)
	prior, err := state.LoadAllKeep(*stateDir, hot.liveIDs())
	if err != nil {
		slog.Error("daemon: load prior sessions failed", "state_dir", *stateDir, "err", err)
		return fmt.Errorf("load prior sessions: %w", err)
	}
	slog.Info("daemon: prior sessions restored", "count", len(prior))
	for _, s := range prior {
		_ = store.Add(s)
	}
	// Older daemons allowed duplicate slugs. Keep the sessions (selectors
	// report them as ambiguous) but say so; renaming one resolves it.
	for slug, shorts := range store.DuplicateSlugs() {
		slog.Warn("daemon: duplicate slug in restored sessions (select by short id or rename)",
			"slug", slug, "short_ids", shorts)
	}
	// Older daemons allowed duplicate display names too. Loading keeps them
	// as they are; only new collisions are refused.
	for key, shorts := range store.DuplicateNames() {
		slog.Warn("daemon: duplicate name in restored sessions (rename or clear one)",
			"name_key", key, "short_ids", shorts)
	}

	// Load settings — same config.yaml the TUI writes to. Missing file is fine;
	// the registry defaults apply.
	settingsStore, settingsPath, err := settings.LoadDefault()
	if err != nil {
		slog.Warn("daemon: settings load failed (using defaults)", "path", settingsPath, "err", err)
	}
	// The one settings hub: spawn-time reads call hub.Current, features
	// subscribe, and one poller (below) feeds it.
	hub := boot.NewSettingsHub(settingsPath, settingsStore)
	// The registry follows two settings (extra_agents, model_autodetect), so it
	// loads once the hub holds the settings.
	reg, err := boot.LoadRegistry(*toolsPath, hub.Current())
	if err != nil && hot != nil {
		// After a hot restart, exiting would close every handed-over PTY:
		// serve with the built-in registry instead (rex reload retries).
		slog.Error("daemon: registry load failed after a hot restart; using the built-in tools until tools.yaml loads", "tools", *toolsPath, "err", err)
		fmt.Fprintf(os.Stderr, "rex-daemon: %v (using the built-in tools)\n", err)
		reg, err = boot.LoadRegistry("", hub.Current())
	}
	if err != nil {
		slog.Error("daemon: registry load failed", "tools", *toolsPath, "err", err)
		return fmt.Errorf("registry: %w", err)
	}
	boot.LogRegistryWarnings(*toolsPath, reg)
	slog.Info("daemon: registry loaded", "tools", *toolsPath, "count", len(reg.Tools))
	summaryEnabled, _ := settingsStore.Get("summary_enabled").(bool)
	summaryModel, _ := settingsStore.Get("summary_model").(string)
	if summaryModel == "" {
		summaryModel = summarizer.Defaults().Model
	}
	slog.Info("daemon: summarizer config", "enabled", summaryEnabled, "model", summaryModel)
	retireTTL := server.DefaultRetireTTL
	if d := boot.RetireTTL(settingsStore); d > 0 {
		retireTTL = d
	}
	slog.Info("daemon: retire config", "default_ttl", retireTTL)

	var summaryCh chan<- string
	var summaryWorker *summarizer.Worker
	var summaryURL, summaryRefused string
	if summaryEnabled {
		allowRemote, _ := settingsStore.Get("summary_allow_remote").(bool)
		var err error
		summaryURL, err = boot.OllamaEndpoint(os.Getenv("OLLAMA_HOST"), allowRemote)
		if err != nil {
			// The error never echoes the raw OLLAMA_HOST (it can hold credentials).
			summaryRefused = err.Error()
			slog.Warn("daemon: summarizer off: OLLAMA_HOST refused", "reason", summaryRefused)
			summaryEnabled = false
		}
	}
	if summaryEnabled {
		cfg := summarizer.Defaults()
		cfg.Model = summaryModel
		cfg.Detail = summarizer.ParseDetail(settingsStore.String("summary_detail"))
		cfg.Schedule = settings.FeatureOn(hub.Current(), "summary_schedule")
		cfg.BaseURL = summaryURL
		summaryWorker = summarizer.New(cfg, store, func(id string, max int) []byte {
			// The supervisor's emulated screen is the readable view of TUIs;
			// fall back to the cleaned transcript for line-oriented tools.
			if scr := store.Screen(id); scr != "" {
				return []byte(scr)
			}
			b, _ := state.TranscriptTail(*stateDir, id, 4*max)
			return []byte(termtext.Tail(b, max))
		})
		// Direct: the worker's channel IS the channel the supervisor sends into.
		// The worker's buffer is 64; the supervisor sends non-blocking with a
		// `default:` skip, so a slow worker simply drops a tick (next tick retries).
		// A pump goroutine in between would only add buffering, not real back-pressure.
		summaryCh = summaryWorker.Channel()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// After the first signal (or a Shutdown intent), restore the default
	// handlers: a second SIGINT/SIGTERM then kills a daemon whose graceful
	// shutdown is stuck instead of being swallowed.
	context.AfterFunc(ctx, stop)

	// Turn snapshots: inert (no goroutine, no file, no subprocess) while the
	// turn_snapshots setting is off. The store lives under the state dir.
	snapStore := snapshot.NewStore(filepath.Join(*stateDir, "snapshots"))
	snaps := boot.NewSnapshots(ctx, snapStore, store)
	defer snaps.Close()
	snaps.SetEnabled(settings.FeatureOn(settingsStore, "turn_snapshots"))
	// Retention touches the store (ledgers, refs, gc), so with the feature off
	// it does not run at all.
	if settings.FeatureOn(settingsStore, "turn_snapshots") {
		go retainSnapshots(ctx, snapStore, store)
	}

	var srv *server.Server
	// cat is set once srv exists; the reload callbacks read it only after Serve
	// has started.
	var cat *boot.Catalog
	// luaHost is set once srv exists, like cat.
	var luaHost *boot.LuaHost
	// Usage tracking: inert while the usage setting is off. Its callbacks
	// read srv only once Serve has started, after that assignment.
	usageHub := boot.NewUsage(ctx, *stateDir, store, func(u protocol.Usage) { srv.SetUsage(u) })
	defer usageHub.Close()
	hub.Subscribe([]string{"turn_snapshots"}, snaps.Applier())
	hub.Subscribe([]string{"usage"}, usageHub.Applier())
	// Audit trail: inert (no file, no workspace lookup, no prompt kept) while
	// audit_trail is off. Without a home directory workspace discovery is off
	// and records go to the global file.
	home, _ := paths.Home()
	auditTrail := boot.NewAudit(boot.AuditConfig{
		StateDir: *stateDir,
		Home:     home,
		Persist:  boot.PersistMeta(*stateDir),
	}, store)
	defer auditTrail.Close()
	auditTrail.Configure(settingsStore)
	hub.Subscribe(boot.AuditSettingIDs, auditTrail.Applier())
	// Desktop notifications: inert (no command runs) while notify_desktop is
	// off.
	desktop := boot.NewNotify(store, notify.Detect())
	defer desktop.Close()
	desktop.Configure(settingsStore)
	hub.Subscribe(boot.NotifySettingIDs, desktop.Applier())
	// Workspace tagging and the per-workspace session index: inert while the
	// workspaces setting is off (no discovery, no registry or index write).
	// The registry lives in the state dir, so a test daemon never touches
	// the real one.
	wsReg, err := workspace.OpenRegistry(filepath.Join(*stateDir, paths.WorkspacesFileName))
	if err != nil {
		slog.Warn("daemon: workspace registry unavailable", "err", err)
		wsReg = nil
	}
	wsTags := boot.NewWorkspaces(boot.WorkspacesConfig{Home: home, Registry: wsReg}, store)
	defer wsTags.Close()
	wsTags.Configure(settingsStore)
	hub.Subscribe(boot.WorkspacesSettingIDs, wsTags.Applier())
	// Loop workflows: never enabled (no goroutine, subscription or file
	// read) while the loops setting is off. The flag is read from the hub's
	// current settings; a change enables or disables the runner.
	loops := boot.NewLoops(ctx, *stateDir, *loopsDir, store, func() bool { return settings.FeatureOn(hub.Current(), "loops") })
	defer loops.Close()
	hub.Subscribe([]string{"loops"}, loops.Applier())

	// ov is set below when the summarizer runs; the callbacks read it only
	// once Serve has started, after that assignment.
	var ov *boot.Overview
	srvCfg := server.Config{
		Socket:                *socketPath,
		StateDir:              *stateDir,
		Registry:              reg,
		Store:                 store,
		MaxConcurrentSessions: maxConcurrentFrom(fs, *maxConcurrent, settingsStore),
		Cloud:                 ownenv.InCloud(os.Getenv),
		SummaryRequest:        summaryCh,
		RetireDefaultTTL:      retireTTL,
		SkillsDir:             *skillsDir,
		Snapshots:             snapStore,
		OnUsageSample:         usageHub.Hub.Sample,
		UsageQuery:            usageHub.Hub.Query,
		Loops:                 loops,
		Audit:                 auditTrail,
		Workspaces:            wsTags,
		OnShutdown:            stop,
		OnBoardClient:         func() { ov.Notify(overview.StructuralChange) },
		OnReload:              func() protocol.ReloadReport { return boot.ReloadAll(ctx, cat, hub, luaHost) },
		Build:                 build,
		StartedAt:             startedAt,
		Adopt:                 hot.adoptions(store),
	}
	if hot != nil {
		srvCfg.Listener = hot.listener
	}
	if handoff.Supported {
		if exe, exeErr := os.Executable(); exeErr == nil {
			flagArgs := args
			srvCfg.Hot = &server.HotConfig{
				Exe:       exe,
				LockFD:    lock.FD(),
				Argv:      func(p string) []string { return handoffArgv(flagArgs, p) },
				Preflight: preflight,
				Exec:      handoff.Exec,
			}
		} else {
			slog.Warn("daemon: hot restart off: executable path unknown", "err", exeErr)
		}
	}
	hub.WireSpawnReads(&srvCfg, *socketPath)
	srv, err = server.New(srvCfg)
	if err != nil {
		return fmt.Errorf("server: %w", err)
	}

	// Model lists are detected in the background (inert while model_autodetect
	// is off); the registry above already holds whatever the cache had.
	cat = boot.NewCatalog(srv, *toolsPath)
	defer cat.Wait()
	cat.Refresh(ctx, hub.Current(), false)
	hub.Subscribe([]string{"extra_agents", "model_autodetect"}, cat.Applier(ctx, hub.Current()))
	hub.Subscribe([]string{"retire_after_hours"}, boot.RetireTTLApplier(srv))

	// Started only now: switching usage on publishes its state through srv.
	usageHub.SetEnabled(settings.FeatureOn(settingsStore, "usage"))
	loops.SetServer(srv)
	loops.SetEnabled(settings.FeatureOn(settingsStore, "loops"))

	// Lua scripting hook. Best-effort: failure to init never blocks daemon startup.
	luaHost = boot.StartLuaHost(srv, store, hub.Current())
	defer luaHost.Close()

	// Start summarizer worker + health probe (when enabled).
	if summaryWorker != nil {
		// The overview shares the summarizer's model; with overview_enabled
		// off it holds no goroutine and makes no call.
		ov = boot.NewOverview(ctx, overview.DefaultConfig(), store, srv, summaryWorker)
		defer ov.Close()
		ov.SetEnabled(boot.OverviewEnabled(settingsStore))
		summaryWorker.SetHealthCallback(func(available bool, reason string) {
			slog.Info("daemon: summarizer health flip", "available", available, "reason", reason)
			srv.BroadcastSummarizerHealth(available, reason)
			if available {
				ov.Notify(overview.StructuralChange) // retry what waited for the backend
			}
		})
		go func() {
			if err := summaryWorker.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("summarizer: worker exited", "err", err)
			}
		}()
		go boot.ProbeOllamaHealth(ctx, summaryWorker, summaryModel, summaryURL)
		hub.Subscribe([]string{"summary_detail"}, boot.SummaryDetailApplier(summaryWorker))
		hub.Subscribe([]string{"summary_schedule"}, boot.SummaryScheduleApplier(summaryWorker))
		hub.Subscribe([]string{"overview_enabled"}, ov.Applier())
	}
	if summaryRefused != "" {
		// No worker runs, so nothing else reports why. Health is not replayed
		// to late clients, so repeat it for as long as the daemon runs.
		go func() {
			t := time.NewTicker(summaryRefusedResend)
			defer t.Stop()
			for {
				srv.BroadcastSummarizerHealth(false, summaryRefused)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	// The one settings poller. With live_reload off it parks without polling;
	// SIGHUP, rex reload and :reload still reload by hand.
	go hub.Watch(ctx, 5*time.Second)
	go cat.WatchInstalled(ctx, boot.InstalledRescanEvery)

	// SIGHUP → reload tools.yaml, then config.yaml.
	go boot.ReloadOnHUP(ctx, func() protocol.ReloadReport { return boot.ReloadAll(ctx, cat, hub, luaHost) })

	fmt.Fprintf(os.Stderr, "rex-daemon %s listening on %s\n", version.Version, *socketPath)
	slog.Info("daemon: listening", "socket", *socketPath)
	err = srv.Serve(ctx)
	if err != nil {
		slog.Error("daemon: serve exited with error", "err", err)
	} else {
		slog.Info("daemon: serve exited cleanly")
	}
	return err
}

// retainSnapshots applies the snapshot retention rules once at start: refs of
// sessions removed more than 7 days ago go, a store over 2 GiB loses its
// oldest sessions, and a store is garbage collected at most once a day. It
// runs only while turn_snapshots is on at daemon start: with it off nothing
// under the store is touched, so old snapshots wait until it is on again.
func retainSnapshots(ctx context.Context, st *snapshot.Store, sessions *state.Store) {
	rep, err := st.Retain(ctx, snapshot.RetainOpts{Live: func(id string) bool {
		_, ok := sessions.Get(id)
		return ok
	}})
	if err != nil && ctx.Err() == nil {
		slog.Warn("daemon: snapshot retention failed", "err", err)
		return
	}
	if len(rep.Dropped) > 0 || rep.GCRuns > 0 {
		slog.Info("daemon: snapshot retention", "dropped_sessions", len(rep.Dropped), "gc_runs", rep.GCRuns)
	}
}

// maxConcurrentFrom is the session cap to start with: the
// -max-concurrent-sessions flag when it was given, else the
// max_concurrent_sessions setting (the TUI saves it to config.yaml, and
// clients start the daemon without flags), else the flag's default.
func maxConcurrentFrom(fs *flag.FlagSet, flagVal int, st *settings.Store) int {
	explicit := false
	fs.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "max-concurrent-sessions" })
	if explicit || st == nil {
		return flagVal
	}
	if n, ok := st.Get("max_concurrent_sessions").(int); ok && n > 0 {
		return n
	}
	return flagVal
}

// lockError explains a failed state-dir lock. When another daemon holds it,
// the message names that daemon's pid and the socket this one would have
// served, so the user knows which process to stop.
func lockError(err error, socket string) error {
	var held *state.LockedError
	if !errors.As(err, &held) {
		return fmt.Errorf("state lock: %w", err)
	}
	pid := "unknown pid"
	if held.PID > 0 {
		pid = fmt.Sprintf("pid %d", held.PID)
	}
	slog.Error("daemon: another daemon holds the state dir", "lock", held.Path, "holder", pid, "socket", socket)
	return fmt.Errorf("another rex-daemon is already running (%s, lock %s); not starting a second one on socket %s: %w",
		pid, held.Path, socket, err)
}

// requireDefaults fails when a path flag was left at its default and that
// default could not be resolved (resolveErrs maps flag names to the
// resolution error, nil when it resolved). A flag the user set, even to "",
// is taken as given.
func requireDefaults(fs *flag.FlagSet, resolveErrs map[string]error) error {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, name := range []string{"socket", "state-dir", "tools"} {
		if err := resolveErrs[name]; err != nil && !set[name] {
			return fmt.Errorf("no default for -%s (pass it explicitly): %w", name, err)
		}
	}
	return nil
}
