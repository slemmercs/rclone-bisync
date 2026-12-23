package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/slemmercs/rclone-bisync/internal/app"
	"github.com/slemmercs/rclone-bisync/internal/audit"
	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/engine/runner"
	"github.com/slemmercs/rclone-bisync/internal/mcp"
	"github.com/slemmercs/rclone-bisync/internal/server"
)

//go:embed dashboard/frontend/dist dashboard/frontend/favicon.svg dashboard/frontend/cloud-sync-dark.svg dashboard/frontend/cloud-sync-light.svg
var frontendFS embed.FS

// Version is injected at link/build time via -ldflags="-X main.Version=vX.Y.Z"
var Version = "dev"

func main() {
	// Enforce restrictive POSIX umask 0077 so runtime files, sqlite ledgers, and logs are user-accessible only
	syscall.Umask(0077)

	envFile := flag.String("env-file", "", "Path to custom bisync.env configuration file")

	// Subcommands:
	// rclone-bisync dashboard [--host] [--port]
	// rclone-bisync sync [--resync] [--force] [--dry-run] [--origin] [--no-notify]
	// rclone-bisync canary [--remote] [--path]

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version", "-v":
			fmt.Printf("Bisync Hub version %s\n", Version)
			return

		case "dashboard":
			dashCmd := flag.NewFlagSet("dashboard", flag.ExitOnError)
			host := dashCmd.String("host", "127.0.0.1", "Dashboard host address")
			port := dashCmd.Int("port", 8080, "Dashboard port")
			mcpEnabled := dashCmd.Bool("mcp", true, "Enable embedded MCP server")
			mcpHost := dashCmd.String("mcp-host", "127.0.0.1", "Embedded MCP host address")
			mcpPort := dashCmd.Int("mcp-port", 8081, "Embedded MCP port")
			dashEnv := dashCmd.String("env-file", "", "Path to custom bisync.env")
			debug := dashCmd.Bool("debug", false, "Enable verbose debug logging")
			dashCmd.BoolVar(debug, "d", false, "Enable verbose debug logging (shorthand)")
			_ = dashCmd.Parse(os.Args[2:])

			runDashboard(*host, *port, *dashEnv, *debug, *mcpEnabled, *mcpHost, *mcpPort)
			return

		case "sync":
			syncCmd := flag.NewFlagSet("sync", flag.ExitOnError)
			resync := syncCmd.Bool("resync", false, "Rebuild synchronization cache tracking from baseline")
			confirmResync := syncCmd.Bool("confirm-resync", false, "Confirm live --resync operation, bypassing pre-sync baseline preview barrier")
			force := syncCmd.Bool("force", false, "Authorize safety overrides including mass deletions")
			dryRun := syncCmd.Bool("dry-run", false, "Simulate synchronization without applying filesystem changes")
			noNotify := syncCmd.Bool("no-notify", false, "Suppress desktop notifications")
			origin := syncCmd.String("origin", "cli", "Origin caller context (cli, timer, dashboard)")
			syncEnv := syncCmd.String("env-file", "", "Path to custom bisync.env")
			debug := syncCmd.Bool("debug", false, "Enable verbose debug logging")
			syncCmd.BoolVar(debug, "d", false, "Enable verbose debug logging (shorthand)")
			_ = syncCmd.Parse(os.Args[2:])

			runSync(*resync, *force, *dryRun, *noNotify, *origin, *syncEnv, *debug, *confirmResync)
			return

		case "canary":
			canaryCmd := flag.NewFlagSet("canary", flag.ExitOnError)
			remote := canaryCmd.String("remote", "local", "Remote storage identifier (local or remote name)")
			path := canaryCmd.String("path", "", "Subfolder path to provision RCLONE_TEST canary")
			canaryEnv := canaryCmd.String("env-file", "", "Path to custom bisync.env")
			_ = canaryCmd.Parse(os.Args[2:])

			runCanary(*remote, *path, *canaryEnv)
			return

		case "mcp":
			mcpCmd := flag.NewFlagSet("mcp", flag.ExitOnError)
			transport := mcpCmd.String("transport", "stdio", "Transport protocol: 'stdio' or 'sse'")
			host := mcpCmd.String("host", "127.0.0.1", "Host address for SSE transport")
			port := mcpCmd.Int("port", 8081, "Port for SSE transport")
			readOnly := mcpCmd.Bool("read-only", false, "Run in read-only inspection mode (disallow mutations)")
			requireConfirmation := mcpCmd.Bool("require-confirmation", true, "Require TTL tickets for high-blast-radius operations")
			mcpEnv := mcpCmd.String("env-file", "", "Path to custom bisync.env")
			debug := mcpCmd.Bool("debug", false, "Enable verbose debug logging")
			mcpCmd.BoolVar(debug, "d", false, "Enable verbose debug logging (shorthand)")
			_ = mcpCmd.Parse(os.Args[2:])

			runMCP(*transport, *host, *port, *readOnly, *requireConfirmation, *mcpEnv, *debug)
			return

		case "audit":
			auditCmd := flag.NewFlagSet("audit", flag.ExitOnError)
			auditEnv := auditCmd.String("env-file", "", "Path to custom bisync.env")
			force := auditCmd.Bool("force", false, "Force re-seeding even if audit DB is already initialized")
			var flagArgs []string
			var subArgs []string
			for i := 2; i < len(os.Args); i++ {
				arg := os.Args[i]
				if (arg == "--env-file" || arg == "-env-file") && i+1 < len(os.Args) {
					flagArgs = append(flagArgs, arg, os.Args[i+1])
					i++
				} else if strings.HasPrefix(arg, "--env-file=") || strings.HasPrefix(arg, "-env-file=") {
					flagArgs = append(flagArgs, arg)
				} else if arg == "--force" || arg == "-force" || arg == "-f" {
					flagArgs = append(flagArgs, arg)
				} else {
					subArgs = append(subArgs, arg)
				}
			}
			_ = auditCmd.Parse(flagArgs)
			action := "verify"
			if len(subArgs) > 0 {
				action = subArgs[0]
			}
			runAudit(action, *auditEnv, *force)
			return
		case "migrate-env", "--migrate-env":
			migCmd := flag.NewFlagSet("migrate-env", flag.ExitOnError)
			dryRun := migCmd.Bool("dry-run", false, "Report missing keys without modifying disk")
			envPath := migCmd.String("env-file", "bisync.env", "Path to deployed bisync.env")
			templatePath := migCmd.String("template", "config/bisync.env.example", "Path to canonical template file")
			_ = migCmd.Parse(os.Args[2:])

			runMigrateEnv(*envPath, *templatePath, *dryRun)
			return

		case "backup":
			bkpCmd := flag.NewFlagSet("backup", flag.ExitOnError)
			outPath := bkpCmd.String("output", "bisync-backup.bhub", "Output encrypted backup file path")
			passFile := bkpCmd.String("passphrase-file", "", "Path to file containing backup passphrase (>=12 chars)")
			bkpEnv := bkpCmd.String("env-file", "", "Path to custom bisync.env")
			_ = bkpCmd.Parse(os.Args[2:])

			runBackup(*outPath, *passFile, *bkpEnv)
			return

		case "restore":
			rstCmd := flag.NewFlagSet("restore", flag.ExitOnError)
			inPath := rstCmd.String("input", "", "Path to encrypted backup file (.bhub)")
			passFile := rstCmd.String("passphrase-file", "", "Path to file containing backup passphrase")
			rstEnv := rstCmd.String("env-file", "", "Path to custom bisync.env")
			_ = rstCmd.Parse(os.Args[2:])
			if *inPath == "" {
				log.Fatalf("restore requires --input <path>")
			}
			runRestore(*inPath, *passFile, *rstEnv)
			return

		}
	}

	// Default fallback to dashboard if no subcommand specified or flags given directly
	host := flag.String("host", "127.0.0.1", "Dashboard host address")
	port := flag.Int("port", 8080, "Dashboard port")
	mcpEnabled := flag.Bool("mcp", true, "Enable embedded MCP server")
	mcpHost := flag.String("mcp-host", "127.0.0.1", "Embedded MCP host address")
	mcpPort := flag.Int("mcp-port", 8081, "Embedded MCP port")
	debug := flag.Bool("debug", false, "Enable verbose debug logging")
	flag.BoolVar(debug, "d", false, "Enable verbose debug logging (shorthand)")
	flag.Parse()
	runDashboard(*host, *port, *envFile, *debug, *mcpEnabled, *mcpHost, *mcpPort)
}

func runDashboard(host string, port int, envFile string, debug bool, mcpEnabled bool, mcpHost string, mcpPort int) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	if debug {
		cfg.DebugMode = true
	}

	appContainer, err := app.NewContainer(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize application container: %v", err)
	}
	if err := appContainer.Start(context.Background()); err != nil {
		slog.Warn("failed to start background services", "error", err)
	}
	defer func() {
		if err := appContainer.Close(); err != nil {
			slog.Error("error during container shutdown", "error", err)
		}
	}()

	srv := server.NewServerWithContainer(appContainer, frontendFS)
	srv.Version = Version

	addr := fmt.Sprintf("%s:%d", host, port)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	stopCtx, stopCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopCancel()

	// Launch embedded MCP SSE server if enabled
	if mcpEnabled && cfg.MCPEnabled {
		effectiveMCPHost := mcpHost
		if effectiveMCPHost == "" {
			effectiveMCPHost = cfg.MCPHost
		}
		if effectiveMCPHost == "" {
			effectiveMCPHost = "127.0.0.1"
		}

		effectiveMCPPort := mcpPort
		if effectiveMCPPort == 0 {
			effectiveMCPPort = cfg.MCPPort
		}
		if effectiveMCPPort == 0 {
			effectiveMCPPort = 8081
		}

		mcpSrv, err := mcp.NewServer(appContainer, mcp.ServerConfig{
			Version:             Version,
			ReadOnly:            cfg.MCPReadOnly,
			RequireConfirmation: true,
			Transport:           "sse",
			Host:                effectiveMCPHost,
			Port:                effectiveMCPPort,
		})
		if err != nil {
			slog.Error("failed to initialize embedded MCP server", "error", err)
		} else {
			go func() {
				slog.Info("Bisync Hub embedded MCP server (SSE) running", "host", effectiveMCPHost, "port", effectiveMCPPort, "read_only", cfg.MCPReadOnly)
				if err := mcpSrv.ServeSSE(stopCtx, effectiveMCPHost, effectiveMCPPort); err != nil {
					slog.Error("embedded MCP server error", "error", err)
				}
			}()
		}
	}

	go func() {
		slog.Info("Bisync Hub dashboard running", "addr", fmt.Sprintf("http://%s", addr), "debug", cfg.DebugMode)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server failure: %v", err)
		}
	}()

	<-stopCtx.Done()
	slog.Info("Shutting down dashboard server gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server shutdown error", "error", err)
	}
	slog.Info("Dashboard server stopped.")
}

func runSync(resync, force, dryRun, noNotify bool, origin, envFile string, debug bool, confirmResync bool) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	if debug {
		cfg.DebugMode = true
	}

	wasDowngraded := false
	if resync && !dryRun && !confirmResync {
		fmt.Println("⚠️  SAFETY BARRIER: Live --resync requires confirmation.")
		fmt.Println("Running automated baseline preview (dry-run)...")
		dryRun = true
		wasDowngraded = true
	}

	syncRunner := runner.NewSyncRunner(cfg)
	defer syncRunner.Close()
	success := syncRunner.Run(context.Background(), resync, force, dryRun, origin, "", noNotify)
	if !success {
		_ = syncRunner.Close()
		os.Exit(1)
	}

	if wasDowngraded {
		fmt.Println("\n✅ Baseline preview completed without modifying remote or local files.")
		fmt.Println("To execute the live resync run, provide the confirmation flag:")
		fmt.Println("  bisync-hub sync --resync --confirm-resync")
		_ = syncRunner.Close()
		os.Exit(2)
	}
}

func runCanary(remote, path, envFile string) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	appContainer, err := app.NewContainer(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize application container: %v", err)
	}
	defer func() {
		_ = appContainer.Close()
	}()

	res, err := appContainer.CanaryService.CreateCanary(context.Background(), remote, path)
	if err != nil {
		log.Fatalf("Failed to provision canary: %v", err)
	}
	if res.Status == "error" {
		log.Fatalf("Error provisioning canary: %v", res.Error)
	}
	fmt.Printf("Successfully provisioned RCLONE_TEST canary on [%s] %s\n", remote, path)
}

func runMCP(transport, host string, port int, readOnly, requireConfirmation bool, envFile string, debug bool) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	if debug {
		cfg.DebugMode = true
	}

	appContainer, err := app.NewContainer(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize application container: %v", err)
	}
	// Note: We deliberately do not invoke appContainer.Start(ctx) in standalone MCP mode
	// to ensure background profile schedulers run exclusively inside the dashboard service.
	defer func() {
		_ = appContainer.Close()
	}()

	effectiveReadOnly := readOnly || cfg.MCPReadOnly

	mcpSrv, err := mcp.NewServer(appContainer, mcp.ServerConfig{
		Version:             Version,
		ReadOnly:            effectiveReadOnly,
		RequireConfirmation: requireConfirmation,
		Transport:           transport,
		Host:                host,
		Port:                port,
	})
	if err != nil {
		log.Fatalf("Failed to initialize MCP server: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if transport == "sse" {
		slog.Info("Starting Bisync Hub MCP server (SSE)", "host", host, "port", port, "read_only", effectiveReadOnly)
		if err := mcpSrv.ServeSSE(ctx, host, port); err != nil {
			log.Fatalf("MCP SSE server error: %v", err)
		}
	} else {
		if err := mcpSrv.ServeStdio(ctx); err != nil {
			log.Fatalf("MCP stdio server error: %v", err)
		}
	}
}

func runAudit(action string, envFile string, force bool) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	if err := audit.RunCLIWithOutput(os.Stdout, action, cfg.AuditDBPath, cfg.LocalPath, force); err != nil {
		log.Fatalf("Audit command failed: %v", err)
	}
}

func runMigrateEnv(deployedPath, templatePath string, dryRun bool) {
	fmt.Printf("🔍 Scanning %s against template %s (dry-run: %t)...\n", deployedPath, templatePath, dryRun)
	res, err := config.MigrateEnvFile(deployedPath, templatePath, dryRun)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Migration failed: %v\n", err)
		os.Exit(1)
	}

	if res.AlreadyUpToDate {
		fmt.Println("✅ Environment file is already up to date with all canonical keys.")
		return
	}

	if res.DryRun {
		fmt.Printf("⚠️ Found %d missing canonical key(s):\n", res.AddedCount)
		for _, k := range res.MissingKeys {
			fmt.Printf("  + %s\n", k)
		}
		fmt.Println("💡 Run without --dry-run to apply updates non-destructively.")
		return
	}

	fmt.Printf("✅ Successfully migrated %s! Added %d missing key(s).\n", res.DeployedPath, res.AddedCount)
	if res.BackupPath != "" {
		fmt.Printf("📦 Timestamped backup saved: %s\n", res.BackupPath)
	}
	for _, k := range res.MissingKeys {
		fmt.Printf("  + %s\n", k)
	}
}
