package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/portability"
)

// readBackupPassphrase reads a passphrase safely from --passphrase-file, BISYNC_BACKUP_PASSPHRASE, or stdin.
// Never accepts a plaintext --passphrase CLI flag to prevent shell history and process-list leaks.
func readBackupPassphrase(passphraseFile string) (string, error) {
	if passphraseFile != "" {
		raw, err := os.ReadFile(filepath.Clean(passphraseFile)) // #nosec G304 -- explicit operator-supplied CLI passphrase file
		if err != nil {
			return "", fmt.Errorf("read passphrase file: %w", err)
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	if envPass := os.Getenv("BISYNC_BACKUP_PASSPHRASE"); envPass != "" {
		return envPass, nil
	}
	if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", fmt.Errorf("read passphrase from stdin: %w", err)
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	return "", fmt.Errorf("passphrase required via --passphrase-file, BISYNC_BACKUP_PASSPHRASE env var, or stdin")
}

func runBackup(outputPath, passphraseFile, envFile string) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	pass, err := readBackupPassphrase(passphraseFile)
	if err != nil {
		log.Fatalf("Backup failed: %v", err)
	}
	archive, manifest, err := portability.Export(portability.BackupOptions{
		BaseDir: cfg.BaseDir,
		Files: map[string]string{
			"profiles.json":  cfg.ProfilesFile,
			"bisync.env":     cfg.EnvFilePath,
			"rc-secrets.env": cfg.SecretsFile,
			"audit.db":       cfg.AuditDBPath,
		},
	}, pass)
	if err != nil {
		log.Fatalf("Backup export failed: %v", err)
	}
	if err := os.WriteFile(outputPath, archive, 0600); err != nil {
		log.Fatalf("Failed to write backup file %s: %v", outputPath, err)
	}
	fmt.Printf("Encrypted backup written to %s (%d files, %d bytes, mode 0600)\n", outputPath, len(manifest.Files), len(archive))
}

func runRestore(inputPath, passphraseFile, envFile string) {
	cfg, err := config.LoadConfig(envFile)
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	pass, err := readBackupPassphrase(passphraseFile)
	if err != nil {
		log.Fatalf("Restore failed: %v", err)
	}
	archive, err := os.ReadFile(filepath.Clean(inputPath)) // #nosec G304 -- explicit operator-supplied CLI backup archive path
	if err != nil {
		log.Fatalf("Failed to read backup file %s: %v", inputPath, err)
	}
	res, err := portability.Restore(archive, pass, portability.BackupOptions{
		BaseDir: cfg.BaseDir,
		Files: map[string]string{
			"profiles.json":  cfg.ProfilesFile,
			"bisync.env":     cfg.EnvFilePath,
			"rc-secrets.env": cfg.SecretsFile,
			"audit.db":       cfg.AuditDBPath,
		},
	})
	if err != nil {
		log.Fatalf("Restore failed: %v", err)
	}
	fmt.Printf("Restored %d files: %v\n", len(res.RestoredFiles), res.RestoredFiles)
	if res.SnapshotDir != "" {
		fmt.Printf("Pre-restore safety snapshot saved at %s (mode 0600)\n", res.SnapshotDir)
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
