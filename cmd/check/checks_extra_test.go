package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckFmtAndScripts_Errors(t *testing.T) {
	dir := t.TempDir()
	goodGo := filepath.Join(dir, "good.go")
	if err := os.WriteFile(goodGo, []byte("package p\n\nfunc f() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	goodSh := filepath.Join(dir, "ok.sh")
	if err := os.WriteFile(goodSh, []byte("#!/usr/bin/env bash\necho ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFmtAndScripts(dir, true); err != nil {
		t.Fatalf("expected formatted go + valid shell to pass, got: %v", err)
	}

	// Unformatted Go file should fail.
	badGo := filepath.Join(dir, "bad.go")
	if err := os.WriteFile(badGo, []byte("package p\nfunc f(  ){   }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFmtAndScripts(dir, false); err == nil || !strings.Contains(err.Error(), "bad.go") {
		t.Fatalf("expected unformatted error mentioning bad.go, got: %v", err)
	}
	_ = os.Remove(badGo)

	// Invalid shell script should fail.
	badSh := filepath.Join(dir, "bad.sh")
	if err := os.WriteFile(badSh, []byte("#!/usr/bin/env bash\nif then\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFmtAndScripts(dir, false); err == nil || !strings.Contains(err.Error(), "bad.sh") {
		t.Fatalf("expected shell syntax error mentioning bad.sh, got: %v", err)
	}
}

func TestCheckLOC_VerboseAndSort(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.go")
	if err := os.WriteFile(small, []byte("package p\n\nfunc a() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLOC(dir, 10, true); err != nil {
		t.Fatalf("expected small.go under limit, got: %v", err)
	}

	big := filepath.Join(dir, "big.go")
	if err := os.WriteFile(big, []byte(strings.Repeat("\n", 15)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLOC(dir, 10, false); err == nil || !strings.Contains(err.Error(), "big.go") {
		t.Fatalf("expected oversized error for big.go, got: %v", err)
	}
}

func TestRunBuilds_InvalidTarget(t *testing.T) {
	err := runBuilds(Config{BuildTarget: "./nonexistent-pkg-xyz", Verbose: true})
	if err == nil || !strings.Contains(err.Error(), "native build failed") {
		t.Fatalf("expected native build failed error, got: %v", err)
	}
}

func TestCheckLicensesAndQueryModules_RepoRoot(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	mods, err := queryGoModules(root)
	if err != nil || len(mods) == 0 {
		t.Fatalf("expected non-empty Go modules list, got %d err=%v", len(mods), err)
	}
	if err := checkLicenses(root, true); err != nil {
		t.Fatalf("expected checkLicenses to pass on repo root, got: %v", err)
	}
	if err := runBuilds(Config{BuildTarget: "../mcpsmoke", Verbose: true}); err != nil {
		t.Fatalf("expected runBuilds to succeed for ../mcpsmoke, got: %v", err)
	}
}

func TestVerifyThirdPartyLicensesDoc_AndCopyleft(t *testing.T) {
	dir := t.TempDir()
	if err := verifyThirdPartyLicensesDoc(dir); err == nil {
		t.Fatal("expected error when THIRD_PARTY_LICENSES.md missing")
	}

	doc := "Lucide Vue PrimeVue Chart.js Tailwind CSS github.com/example/dep\n"
	if err := os.WriteFile(filepath.Join(dir, "THIRD_PARTY_LICENSES.md"), []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	goMod := "module test\n\nrequire (\n\tgithub.com/example/dep v1.0.0\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyThirdPartyLicensesDoc(dir); err != nil {
		t.Fatalf("expected valid THIRD_PARTY_LICENSES.md, got: %v", err)
	}

	// Missing direct dep should fail.
	goModMissing := "module test\n\nrequire (\n\tgithub.com/example/missing v1.0.0\n)\n"
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goModMissing), 0600)
	if err := verifyThirdPartyLicensesDoc(dir); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected missing dependency error, got: %v", err)
	}

	// Missing component should fail.
	_ = os.WriteFile(filepath.Join(dir, "THIRD_PARTY_LICENSES.md"), []byte("Lucide only"), 0600)
	if err := verifyThirdPartyLicensesDoc(dir); err == nil {
		t.Fatal("expected error when required component missing")
	}

	// findLicenseContent + isCopyleftViolation checks.
	licDir := t.TempDir()
	if txt, _ := findLicenseContent(licDir); txt != "" {
		t.Fatalf("expected empty license content, got %q", txt)
	}
	_ = os.WriteFile(filepath.Join(licDir, "license-custom.txt"), []byte("MIT License\nPermission is hereby granted, free of charge"), 0600)
	if txt, name := findLicenseContent(licDir); txt == "" || name != "license-custom.txt" {
		t.Fatalf("expected fallback license-custom.txt, got %q (%q)", name, txt)
	}
	if isCopyleftViolation("Mozilla Public License 2.0", "GPL") {
		t.Fatal("expected MPL-2.0 secondary license note not to trigger copyleft violation")
	}
	if !isCopyleftViolation("GNU General Public License Version 3", "GPL") {
		t.Fatal("expected pure GPL-3 text to trigger copyleft violation")
	}
}

func TestParseConfigWithEnv_AndRunStage(t *testing.T) {
	env := map[string]string{
		"VERBOSE":       "1",
		"LOC_THRESHOLD": "350",
		"MIN_COVERAGE":  "85.5",
		"RUN_RACE":      "true",
		"BUILD_TARGET":  "./cmd/check",
		"COVERAGE_FILE": "custom.cover",
	}
	getenv := func(k string) string { return env[k] }
	cfg, isHelp, err := parseConfigWithEnv([]string{"loc", "250"}, getenv)
	if err != nil || isHelp {
		t.Fatalf("unexpected parse error=%v help=%v", err, isHelp)
	}
	if !cfg.Verbose || cfg.LocThreshold != 250 || cfg.MinCoverage != 85.5 || !cfg.RunRace || cfg.BuildTarget != "./cmd/check" || cfg.CoverageFile != "custom.cover" {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}

	_, isHelp, err = parseConfigWithEnv([]string{"help"}, getenv)
	if err != nil || !isHelp {
		t.Fatalf("expected help=true, got err=%v help=%v", err, isHelp)
	}
	_, isHelp, err = parseConfigWithEnv([]string{"-h"}, getenv)
	if err != nil || !isHelp {
		t.Fatalf("expected -h help=true, got err=%v help=%v", err, isHelp)
	}
	if _, _, err := parseConfigWithEnv([]string{"--unknown-flag"}, getenv); err == nil {
		t.Fatal("expected error for unknown flag")
	}

	if res := runStage("pass-stage", true, func() error { return nil }); !res.Passed {
		t.Fatalf("expected pass-stage to pass, got %+v", res)
	}
	if res := runStage("fail-stage", true, func() error { return os.ErrNotExist }); res.Passed {
		t.Fatalf("expected fail-stage to fail, got %+v", res)
	}
	printHelp()
}
