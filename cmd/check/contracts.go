package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// checkContracts verifies that committed TypeScript contracts match the Go AST models (ADR-019).
func checkContracts(repoRoot string, verbose bool) error {
	targetTS := filepath.Join(repoRoot, "dashboard/frontend/src/types/models.gen.ts")

	// #nosec G304 - quality gate reading committed TypeScript models in repo
	committedBytes, err := os.ReadFile(targetTS)
	if err != nil {
		return fmt.Errorf("reading committed contracts %s: %w", targetTS, err)
	}

	// Generate fresh contracts to a temporary file via cmd/gendocs
	tmpDir, err := os.MkdirTemp("", "contracts-check-*")
	if err != nil {
		return fmt.Errorf("creating temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tmpTS := filepath.Join(tmpDir, "models.gen.ts")

	// #nosec G204 - check tool executing cmd/gendocs with controlled arguments
	cmd := exec.Command("go", "run", "./cmd/gendocs", "--ts-out", tmpTS)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("running cmd/gendocs failed: %w\nOutput:\n%s", err, strings.TrimSpace(string(out)))
	}

	// #nosec G304 - quality gate reading generated temporary TypeScript models
	generatedBytes, err := os.ReadFile(tmpTS)
	if err != nil {
		return fmt.Errorf("reading generated contracts: %w", err)
	}

	// Normalize CRLF to LF to prevent cross-platform false positives
	normCommitted := bytes.ReplaceAll(committedBytes, []byte("\r\n"), []byte("\n"))
	normGenerated := bytes.ReplaceAll(generatedBytes, []byte("\r\n"), []byte("\n"))

	if !bytes.Equal(normCommitted, normGenerated) {
		return fmt.Errorf("TypeScript contracts in %s are out of date with Go AST models.\nRun 'make generate-ts' or 'go run ./cmd/gendocs --ts-out dashboard/frontend/src/types/models.gen.ts' to regenerate", targetTS)
	}

	if verbose {
		fmt.Printf("    TypeScript contracts in sync (%d bytes verified)\n", len(normCommitted))
	}
	return nil
}
