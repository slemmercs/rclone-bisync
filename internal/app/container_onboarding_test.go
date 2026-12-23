package app

import (
	"path/filepath"
	"testing"

	"github.com/slemmercs/rclone-bisync/internal/config"
)

func TestInitProfilesSubsystem_BootstrapOnlyWhenExplicit(t *testing.T) {
	t.Run("fresh unconfigured instance does not auto-create default profile", func(t *testing.T) {
		tmp := t.TempDir()
		cfg := &config.Config{
			BaseDir:             tmp,
			LocalPath:           filepath.Join(tmp, "gdrive"),
			LocalPathExplicit:   false,
			RemotePath:          "gdrive:",
			RemotePathExplicit:  false,
			ProfilesFile:        filepath.Join(tmp, "profiles.json"),
			ProfilesHistoryFile: filepath.Join(tmp, "profiles_history.json"),
		}
		c := &Container{Config: cfg}
		c.initProfilesSubsystem(cfg)

		if c.ProfileStore == nil {
			t.Fatal("expected ProfileStore to be initialized")
		}
		if got := c.ProfileStore.List(false); len(got) != 0 {
			t.Fatalf("expected 0 profiles on fresh unconfigured startup, got %d (%+v)", len(got), got)
		}
	})

	t.Run("only REMOTE_PATH explicit does not auto-create default profile", func(t *testing.T) {
		tmp := t.TempDir()
		cfg := &config.Config{
			BaseDir:             tmp,
			LocalPath:           filepath.Join(tmp, "gdrive"),
			LocalPathExplicit:   false,
			RemotePath:          "gdrive:",
			RemotePathExplicit:  true,
			ProfilesFile:        filepath.Join(tmp, "profiles.json"),
			ProfilesHistoryFile: filepath.Join(tmp, "profiles_history.json"),
		}
		c := &Container{Config: cfg}
		c.initProfilesSubsystem(cfg)

		if got := c.ProfileStore.List(false); len(got) != 0 {
			t.Fatalf("expected 0 profiles when LOCAL_PATH is not explicit, got %d", len(got))
		}
	})

	t.Run("explicit LOCAL_PATH and REMOTE_PATH bootstraps default profile", func(t *testing.T) {
		tmp := t.TempDir()
		cfg := &config.Config{
			BaseDir:             tmp,
			LocalPath:           filepath.Join(tmp, "local"),
			LocalPathExplicit:   true,
			RemotePath:          "testremote:",
			RemotePathExplicit:  true,
			ProfilesFile:        filepath.Join(tmp, "profiles.json"),
			ProfilesHistoryFile: filepath.Join(tmp, "profiles_history.json"),
		}
		c := &Container{Config: cfg}
		c.initProfilesSubsystem(cfg)

		got := c.ProfileStore.List(false)
		if len(got) != 1 || got[0].ID != "default" {
			t.Fatalf("expected single bootstrapped default profile, got %+v", got)
		}
	})
}
