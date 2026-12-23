package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/config"
	"github.com/slemmercs/rclone-bisync/internal/portability"
)

// readBackupPassphrase reads a passphrase safely from --passphrase-file, BISYNC_BACKUP_PASSPHRASE, or stdin.
// Never accepts a plaintext --passphrase CLI flag to prevent shell history and process-list leaks.
func readBackupPassphrase(passphraseFile string) (string, error) {
	if passphraseFile != "" {
		raw, err := os.ReadFile(passphraseFile)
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
	archive, err := os.ReadFile(inputPath)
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
