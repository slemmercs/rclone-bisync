package config

import "testing"

func TestConfig_Clone(t *testing.T) {
	var nilCfg *Config
	if nilCfg.Clone() != nil {
		t.Fatal("expected nil Clone for nil Config")
	}
	orig := &Config{
		LocalPath:         "/tmp/a",
		RcloneCommonArgs:  []string{"--fast-list"},
		FilesToCleanup:    []string{"tmp.bak"},
		TrustedProxies:    []string{"127.0.0.1"},
		AllowedLocalRoots: []string{"/tmp/a"},
		Features:          map[string]bool{"beta": true},
	}
	cp := orig.Clone()
	cp.RcloneCommonArgs[0] = "--other"
	cp.FilesToCleanup[0] = "other"
	cp.TrustedProxies[0] = "10.0.0.1"
	cp.AllowedLocalRoots[0] = "/tmp/b"
	cp.Features["beta"] = false
	if orig.RcloneCommonArgs[0] != "--fast-list" ||
		orig.FilesToCleanup[0] != "tmp.bak" ||
		orig.TrustedProxies[0] != "127.0.0.1" ||
		orig.AllowedLocalRoots[0] != "/tmp/a" ||
		!orig.Features["beta"] {
		t.Fatal("expected deep copy of all Config slice and map fields")
	}
}
