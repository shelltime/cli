package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/uptrace/uptrace-go/uptrace"
	"go.opentelemetry.io/otel/attribute"
)

var (
	version    = "dev"
	commit     = "none"
	date       = "unknown"
	uptraceDsn = ""
)

func main() {
	// Handle version flag first, before any service initialization
	showVersion := flag.Bool("v", false, "Show version information")
	showVersionLong := flag.Bool("version", false, "Show version information")
	flag.Parse()

	if *showVersion || *showVersionLong {
		printVersionInfo()
		return
	}

	l := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		AddSource: true,
		Level:     slog.LevelDebug,
	}))
	slog.SetDefault(l)

	ctx := context.Background()
	configDir := os.ExpandEnv(fmt.Sprintf("%s/%s", "$HOME", model.COMMAND_BASE_STORAGE_FOLDER))
	daemonConfigService := model.NewConfigService(configDir)
	cfg, err := daemonConfigService.ReadConfigFile(ctx)
	if err != nil {
		slog.Error("Failed to get daemon config", slog.Any("err", err))
		return
	}

	slog.DebugContext(ctx, "daemon.config", slog.Any("config", cfg))

	if err := model.ConfigureProxy(cfg.Proxy); err != nil {
		slog.Warn("invalid proxy config, falling back to environment proxy", slog.Any("err", err))
	} else if cfg.Proxy != nil && cfg.Proxy.URL != "" {
		slog.Info("proxy enabled", slog.String("url", model.RedactProxyURL(cfg.Proxy.URL)))
	}

	uptraceOptions := []uptrace.Option{
		uptrace.WithDSN(uptraceDsn),
		uptrace.WithServiceName("cli-daemon"),
		uptrace.WithServiceVersion(version),
	}

	hs, err := os.Hostname()
	if err == nil && hs != "" {
		uptraceOptions = append(uptraceOptions, uptrace.WithResourceAttributes(attribute.String("hostname", hs)))
	}

	if err != nil ||
		cfg.EnableMetrics == nil ||
		!*cfg.EnableMetrics ||
		uptraceDsn == "" {
		uptraceOptions = append(
			uptraceOptions,
			uptrace.WithMetricsDisabled(),
			uptrace.WithTracingDisabled(),
			uptrace.WithLoggingDisabled(),
		)
	}
	uptrace.ConfigureOpentelemetry(uptraceOptions...)
	defer uptrace.Shutdown(ctx)
	defer uptrace.ForceFlush(ctx)

	daemon.Init(daemonConfigService, version)
	model.InjectVar(version)

	// In AI cloud only mode (on by default in a Claude Code cloud environment) the socket drops
	// commands and heartbeats, so nothing that stores, syncs or resends them is started.
	aiCloudOnly := model.IsAICloudOnly(cfg, os.Getenv)
	if aiCloudOnly {
		slog.Info("AI cloud only mode: only AI coding agent telemetry is collected, no commands, heartbeats or host info",
			slog.Bool("fromConfig", cfg.AICloudOnly != nil))
	}

	// When the bolt storage engine is enabled, the daemon owns the bolt-backed
	// command store for its lifetime (bbolt holds an exclusive file lock).
	if !aiCloudOnly && cfg.Storage != nil && cfg.Storage.Engine == model.StorageEngineBolt {
		store, err := model.NewCommandStore(cfg)
		if err != nil {
			slog.Error("Failed to open bolt command store", slog.Any("err", err))
		} else {
			daemon.InitCommandStore(store)
			defer store.Close()
			slog.Info("Bolt command store initialized")
		}
	}

	pubsub := daemon.NewGoChannel(daemon.PubSubConfig{}, watermill.NewSlogLogger(slog.Default()))
	msg, err := pubsub.Subscribe(context.Background(), daemon.PubSubTopic)

	if err != nil {
		slog.Error("Failed to subscribe the message queue topic", slog.String("topic", daemon.PubSubTopic), slog.Any("err", err))
		return
	}

	// Start sync circuit breaker service
	if !aiCloudOnly {
		syncCircuitBreakerService := daemon.NewSyncCircuitBreakerService(pubsub)
		if err := syncCircuitBreakerService.Start(ctx); err != nil {
			slog.Error("Failed to start sync circuit breaker service", slog.Any("err", err))
		} else {
			slog.Info("Sync circuit breaker service started")
			defer syncCircuitBreakerService.Stop()
		}
	}

	// Start cleanup timer service if enabled (enabled by default)
	if cfg.LogCleanup != nil && cfg.LogCleanup.Enabled != nil && *cfg.LogCleanup.Enabled {
		cleanupTimerService := daemon.NewCleanupTimerService(cfg)
		if err := cleanupTimerService.Start(ctx); err != nil {
			slog.Error("Failed to start cleanup timer service", slog.Any("err", err))
		} else {
			slog.Info("Cleanup timer service started",
				slog.Int64("thresholdMB", cfg.LogCleanup.ThresholdMB))
			defer cleanupTimerService.Stop()
		}
	}

	// Upload commands that wait for flushCount once they have waited flushInterval
	if !aiCloudOnly {
		daemon.StartTrackFlushTimer(pubsub)
	}

	go daemon.SocketTopicProcessor(msg)

	// Start AICodeOtel services if enabled (OTEL gRPC + HTTP passthrough for Claude Code, Codex, Grok Build, etc.)
	var aiCodeOtelServer *daemon.AICodeOtelServer
	var aiCodeOtelHTTPServer *daemon.AICodeOtelHTTPServer
	if cfg.AICodeOtel != nil && cfg.AICodeOtel.Enabled != nil && *cfg.AICodeOtel.Enabled {
		aiCodeOtelProcessor := daemon.NewAICodeOtelProcessor(cfg)
		aiCodeOtelServer = daemon.NewAICodeOtelServer(cfg.AICodeOtel.GRPCPort, aiCodeOtelProcessor)
		if err := aiCodeOtelServer.Start(); err != nil {
			slog.Error("Failed to start AICodeOtel gRPC server", slog.Any("err", err))
		} else {
			slog.Info("AICodeOtel gRPC server started", slog.Int("port", cfg.AICodeOtel.GRPCPort))
			defer aiCodeOtelServer.Stop()
		}

		httpPort := cfg.AICodeOtel.HTTPPort
		if httpPort == 0 {
			httpPort = model.DefaultAICodeOtelHTTPPort
		}
		aiCodeOtelHTTPServer = daemon.NewAICodeOtelHTTPServer(httpPort, aiCodeOtelProcessor)
		if err := aiCodeOtelHTTPServer.Start(); err != nil {
			slog.Error("Failed to start AICodeOtel HTTP server", slog.Any("err", err))
		} else {
			slog.Info("AICodeOtel HTTP server started", slog.Int("port", httpPort))
			defer aiCodeOtelHTTPServer.Stop()
		}
	}

	// Start the heartbeat resync service; each pass checks that code tracking is on, so
	// turning it on later needs no restart. Editors also leave heartbeats there for it.
	if !aiCloudOnly {
		heartbeatResyncService := daemon.NewHeartbeatResyncService(cfg)
		heartbeatResyncService.SetConfigService(daemonConfigService)
		if err := heartbeatResyncService.Start(ctx); err != nil {
			slog.Error("Failed to start heartbeat resync service", slog.Any("err", err))
		} else {
			slog.Info("Heartbeat resync service started")
			defer heartbeatResyncService.Stop()
		}
	}

	// Resend the Cursor and Antigravity hook events saved while no daemon or server took them.
	// Those hooks are coding agent telemetry, so this runs in AI cloud only mode too.
	agentHookResyncService := daemon.NewAgentHookResyncService(cfg)
	agentHookResyncService.SetConfigService(daemonConfigService)
	if err := agentHookResyncService.Start(ctx); err != nil {
		slog.Error("Failed to start agent hook resync service", slog.Any("err", err))
	} else {
		defer agentHookResyncService.Stop()
	}

	codexInstalled, err := daemon.CodexInstallationStatus()
	if err != nil {
		if reason, ok := daemon.CodexSyncSkipReason(err); ok {
			slog.Info("Skipping Codex usage sync service startup", slog.String("reason", reason))
		} else {
			slog.Error("Failed to check Codex installation status", slog.Any("err", err))
		}
	} else if !codexInstalled {
		slog.Info("Skipping Codex usage sync service startup", slog.String("reason", "codex_not_configured"))
	} else {
		codexUsageSyncService := daemon.NewCodexUsageSyncService(cfg)
		if err := codexUsageSyncService.Start(ctx); err != nil {
			slog.Error("Failed to start Codex usage sync service", slog.Any("err", err))
		} else {
			slog.Info("Codex usage sync service started")
			defer codexUsageSyncService.Stop()
		}
	}

	if !aiCloudOnly && cfg.CursorUsageSyncEnabled() {
		cursorUsageSyncService := daemon.NewCursorUsageSyncService(cfg)
		if err := cursorUsageSyncService.Start(ctx); err != nil {
			slog.Error("Failed to start Cursor usage sync service", slog.Any("err", err))
		} else {
			defer cursorUsageSyncService.Stop()
		}
	}

	if !aiCloudOnly && cfg.AntigravityUsageSyncEnabled() {
		antigravityUsageSyncService := daemon.NewAntigravityUsageSyncService(cfg)
		if err := antigravityUsageSyncService.Start(ctx); err != nil {
			slog.Error("Failed to start Antigravity usage sync service", slog.Any("err", err))
		} else {
			defer antigravityUsageSyncService.Stop()
		}
	}

	// Create processor instance
	processor := daemon.NewSocketHandler(&cfg, pubsub)
	processor.SetConfigService(daemonConfigService)

	// Start processor
	if err := processor.Start(); err != nil {
		slog.Error("Failed to start processor", slog.Any("err", err))
	}

	// Sync Claude Code usage even when no `shelltime cc statusline` polls the daemon
	// (statusline mods, the desktop app, idle sessions).
	processor.StartAnthropicUsageSync()

	// Group the sessions recorded before repositories were named by repository, not folder.
	// A cloud VM is no machine of the user's, and its home doesn't outlive the session.
	if !aiCloudOnly {
		go daemon.RunProjectMigrationOnce(ctx, cfg)
	}

	// Handle shutdown gracefully
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	// Cleanup: finish what the socket already acknowledged before closing the channel
	daemon.StopTrackFlushTimer()
	processor.Shutdown(daemon.ShutdownDrainTimeout)
	pubsub.Close()
}

func printVersionInfo() {
	fmt.Printf("shelltime-daemon %s\n", version)
	fmt.Printf("  Commit:     %s\n", commit)
	fmt.Printf("  Build Date: %s\n", date)
	fmt.Printf("  Go Version: %s\n", runtime.Version())
	fmt.Printf("  OS/Arch:    %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Println()
	fmt.Println("Use 'shelltime daemon status' to check the running daemon status.")
}
