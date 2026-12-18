package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// checkFrontendTests executes Vitest unit tests in dashboard/frontend.
// If required is false (e.g. stage "all"), it skips with an informational message if npm or node_modules is missing,
// preserving the zero-node invariant for pure Go developers.
// If required is true (e.g. stage "frontend" or "vitest"), it fails if npm or node_modules is missing.
func checkFrontendTests(repoRoot string, verbose bool, required bool) error {
	frontendDir := filepath.Join(repoRoot, "dashboard", "frontend")
	if _, err := os.Stat(frontendDir); err != nil {
		if required {
			return fmt.Errorf("frontend directory not found at %s", frontendDir)
		}
		if verbose {
			fmt.Println("    Frontend directory not found; skipping frontend unit tests")
		}
		return nil
	}

	npmPath, err := exec.LookPath("npm")
	if err != nil {
		if required {
			return fmt.Errorf("npm is not installed or not in PATH (required for frontend tests)")
		}
		if verbose {
			fmt.Println("    npm not detected; skipping frontend unit tests (zero-node Go invariant)")
		}
		return nil
	}

	nodeModulesDir := filepath.Join(frontendDir, "node_modules")
	if _, err := os.Stat(nodeModulesDir); os.IsNotExist(err) {
		if required {
			return fmt.Errorf("node_modules not found in %s; run 'npm install' in dashboard/frontend first", frontendDir)
		}
		if verbose {
			fmt.Println("    dashboard/frontend/node_modules not found; skipping frontend unit tests (zero-node Go invariant)")
		}
		return nil
	}

	// #nosec G204 - check tool executing npm test in repo's dashboard/frontend directory
	cmd := exec.Command(npmPath, "test")
	cmd.Dir = frontendDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("frontend unit tests failed: %w\nOutput:\n%s", err, strings.TrimSpace(string(out)))
	}
	if verbose && len(out) > 0 {
		fmt.Printf("    %s\n", strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "\n    "))
	}
	return nil
}
