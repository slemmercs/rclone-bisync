package main

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedFrontendFS(t *testing.T) {
	// Verify embedded files exist in frontendFS
	data, err := fs.ReadFile(frontendFS, "dashboard/frontend/dist/index.html")
	if err != nil {
		t.Fatalf("expected dashboard/frontend/dist/index.html in embedded FS, got: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("embedded dist/index.html is empty")
	}

	dataFavicon, err := fs.ReadFile(frontendFS, "dashboard/frontend/favicon.svg")
	if err != nil {
		t.Fatalf("expected dashboard/frontend/favicon.svg in embedded FS, got: %v", err)
	}
	if len(dataFavicon) == 0 {
		t.Fatal("embedded favicon.svg is empty")
	}

	dataDark, err := fs.ReadFile(frontendFS, "dashboard/frontend/cloud-sync-dark.svg")
	if err != nil {
		t.Fatalf("expected dashboard/frontend/cloud-sync-dark.svg in embedded FS, got: %v", err)
	}
	if len(dataDark) == 0 {
		t.Fatal("embedded cloud-sync-dark.svg is empty")
	}

	subFS, err := fs.Sub(frontendFS, "dashboard/frontend/dist")
	if err != nil {
		t.Fatalf("failed sub fs: %v", err)
	}
	distIndex, err := fs.ReadFile(subFS, "index.html")
	if err != nil {
		t.Fatalf("failed to read index.html from dist subFS: %v", err)
	}
	if !strings.Contains(string(distIndex), `<div id="app"></div>`) {
		t.Fatal("expected '<div id=\"app\"></div>' in embedded dist/index.html")
	}
}

func TestTemplateHTMLBalancedTags(t *testing.T) {
	err := fs.WalkDir(frontendFS, "dashboard/frontend/dist", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		contentBytes, err := fs.ReadFile(frontendFS, path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", path, err)
		}
		content := string(contentBytes)

		openDivs := strings.Count(content, "<div")
		closeDivs := strings.Count(content, "</div>")
		if openDivs != closeDivs {
			t.Errorf("unbalanced <div> tags in %s: %d open vs %d close", path, openDivs, closeDivs)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir failed: %v", err)
	}
}

func TestSubcommandFlagParsing(t *testing.T) {
	// 1. Dashboard subcommand flagset
	dashCmd := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	host := dashCmd.String("host", "127.0.0.1", "")
	port := dashCmd.Int("port", 8080, "")
	envFile := dashCmd.String("env-file", "", "")

	err := dashCmd.Parse([]string{"--host", "0.0.0.0", "--port", "9090", "--env-file", "/tmp/bisync.env"})
	if err != nil {
		t.Fatalf("failed to parse dashboard flags: %v", err)
	}
	if *host != "0.0.0.0" || *port != 9090 || *envFile != "/tmp/bisync.env" {
		t.Fatalf("unexpected dashboard parsed flags: host=%s, port=%d, env=%s", *host, *port, *envFile)
	}

	// 2. Sync subcommand flagset
	syncCmd := flag.NewFlagSet("sync", flag.ContinueOnError)
	resync := syncCmd.Bool("resync", false, "")
	force := syncCmd.Bool("force", false, "")
	dryRun := syncCmd.Bool("dry-run", false, "")
	noNotify := syncCmd.Bool("no-notify", false, "")
	origin := syncCmd.String("origin", "cli", "")
	syncEnv := syncCmd.String("env-file", "", "")

	err = syncCmd.Parse([]string{"--resync", "--force", "--dry-run", "--no-notify", "--origin", "timer", "--env-file", "/tmp/test.env"})
	if err != nil {
		t.Fatalf("failed to parse sync flags: %v", err)
	}
	if !*resync || !*force || !*dryRun || !*noNotify || *origin != "timer" || *syncEnv != "/tmp/test.env" {
		t.Fatalf("unexpected sync parsed flags: resync=%v force=%v dryRun=%v noNotify=%v origin=%s env=%s",
			*resync, *force, *dryRun, *noNotify, *origin, *syncEnv)
	}

	// 3. Canary subcommand flagset
	canaryCmd := flag.NewFlagSet("canary", flag.ContinueOnError)
	remote := canaryCmd.String("remote", "local", "")
	path := canaryCmd.String("path", "", "")
	canaryEnv := canaryCmd.String("env-file", "", "")

	err = canaryCmd.Parse([]string{"--remote", "gdrive", "--path", "sub/folder", "--env-file", "/tmp/c.env"})
	if err != nil {
		t.Fatalf("failed to parse canary flags: %v", err)
	}
	if *remote != "gdrive" || *path != "sub/folder" || *canaryEnv != "/tmp/c.env" {
		t.Fatalf("unexpected canary flags: remote=%s path=%s env=%s", *remote, *path, *canaryEnv)
	}
}

func TestRunCanaryLocalExecution(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "main-canary-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	envContent := "LOCAL_PATH=" + tmpDir + "\nRC_PASS=testpass123\n"
	envPath := filepath.Join(tmpDir, "bisync.env")
	_ = os.WriteFile(envPath, []byte(envContent), 0644)

	// Invoke runCanary with local target
	runCanary("local", "", envPath)

	// Verify RCLONE_TEST created
	canaryFile := filepath.Join(tmpDir, "RCLONE_TEST")
	if _, err := os.Stat(canaryFile); os.IsNotExist(err) {
		t.Fatalf("expected canary file to be created at %s", canaryFile)
	}
}

func TestVersionDefault(t *testing.T) {
	if Version == "" {
		t.Fatal("expected Version to have a default value")
	}
}

func TestResolveMCPAddr_Precedence(t *testing.T) {
	tests := []struct {
		name     string
		flagHost string
		flagPort int
		cfgHost  string
		cfgPort  int
		wantHost string
		wantPort int
	}{
		{
			name:     "defaults when both unset",
			wantHost: "127.0.0.1",
			wantPort: 8081,
		},
		{
			name:     "config applies when flags omitted",
			cfgHost:  "0.0.0.0",
			cfgPort:  9091,
			wantHost: "0.0.0.0",
			wantPort: 9091,
		},
		{
			name:     "flags override config",
			flagHost: "10.0.0.5",
			flagPort: 8888,
			cfgHost:  "0.0.0.0",
			cfgPort:  9091,
			wantHost: "10.0.0.5",
			wantPort: 8888,
		},
		{
			name:     "mixed host flag and config port",
			flagHost: "10.0.0.5",
			cfgHost:  "0.0.0.0",
			cfgPort:  9091,
			wantHost: "10.0.0.5",
			wantPort: 9091,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotHost, gotPort := resolveMCPAddr(tc.flagHost, tc.flagPort, tc.cfgHost, tc.cfgPort)
			if gotHost != tc.wantHost || gotPort != tc.wantPort {
				t.Fatalf("resolveMCPAddr(%q, %d, %q, %d) = (%q, %d), want (%q, %d)",
					tc.flagHost, tc.flagPort, tc.cfgHost, tc.cfgPort, gotHost, gotPort, tc.wantHost, tc.wantPort)
			}
		})
	}
}
