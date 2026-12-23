package notifier

import (
	"os"
	"runtime"
	"strings"
)

var (
	headlessGOOS       = func() string { return runtime.GOOS }
	headlessFileExists = func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	headlessGetenv = os.Getenv
)

// IsHeadless reports whether the current process is running without a desktop
// notification environment (e.g. inside a container or headless Linux server).
func IsHeadless() bool {
	if isTruthyEnv(headlessGetenv("BISYNC_HEADLESS")) {
		return true
	}

	if headlessFileExists("/.dockerenv") || headlessFileExists("/run/.containerenv") {
		return true
	}

	if headlessGOOS() == "linux" {
		display := strings.TrimSpace(headlessGetenv("DISPLAY"))
		wayland := strings.TrimSpace(headlessGetenv("WAYLAND_DISPLAY"))
		dbus := strings.TrimSpace(headlessGetenv("DBUS_SESSION_BUS_ADDRESS"))
		if display == "" && wayland == "" && dbus == "" {
			return true
		}
	}

	return false
}

func isTruthyEnv(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
