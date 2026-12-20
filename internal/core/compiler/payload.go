package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CompileBisyncPayload translates CLI arguments into /sync/bisync parameters.
// If any unrecognized or disallowed flags are encountered, it fails closed with an error.
func CompileBisyncPayload(
	argsList []string,
	localPath string,
	remotePath string,
	resyncAttempt bool,
	forceAttempt bool,
	dryRunAttempt bool,
) (map[string]interface{}, error) {
	compiled, err := CompileFlagsToParams(argsList)
	if err != nil {
		return nil, err
	}

	// Fail closed on unrecognized flags
	if len(compiled.UnrecognizedFlags) > 0 {
		return nil, fmt.Errorf("unrecognized flag(s) rejected: %s", strings.Join(compiled.UnrecognizedFlags, ", "))
	}

	bisyncParams := compiled.Params
	if bisyncParams == nil {
		bisyncParams = make(map[string]interface{})
	}
	bisyncParams["path1"] = remotePath
	bisyncParams["path2"] = localPath
	if resyncAttempt {
		bisyncParams["resync"] = true
	} else if _, ok := bisyncParams["resync"]; !ok {
		bisyncParams["resync"] = false
	}
	if forceAttempt {
		bisyncParams["force"] = true
	} else if _, ok := bisyncParams["force"]; !ok {
		bisyncParams["force"] = false
	}
	if dryRunAttempt {
		bisyncParams["dryRun"] = true
	} else if _, ok := bisyncParams["dryRun"]; !ok {
		bisyncParams["dryRun"] = false
	}

	// Attach backend connection string options to path1
	if len(compiled.BackendOptions) > 0 {
		currRemote := bisyncParams["path1"].(string)
		if colonIdx := strings.Index(currRemote, ":"); colonIdx != -1 {
			baseRemote := currRemote[:colonIdx]
			subPath := currRemote[colonIdx+1:]
			optsStr := strings.Join(compiled.BackendOptions, ",")
			bisyncParams["path1"] = fmt.Sprintf("%s,%s:%s", baseRemote, optsStr, subPath)
		}
	}

	// Strict Canary Guard
	if checkAccess, ok := bisyncParams["checkAccess"].(bool); ok && checkAccess {
		testFile := filepath.Join(localPath, "RCLONE_TEST")
		fi, err := os.Stat(testFile)
		if err != nil {
			return nil, fmt.Errorf("safety guard triggered: --check-access is enabled, but '%s' was not found - aborting sync to prevent unintended deletions or sync of an unmounted filesystem", testFile)
		}
		if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("safety guard triggered: canary file '%s' must be a regular file, got mode %s", testFile, fi.Mode())
		}
	}

	// Ensure filtersFile is an absolute path if explicitly provided and free of path traversal
	if ff, ok := bisyncParams["filtersFile"].(string); ok && ff != "" {
		if strings.Contains(ff, "..") {
			return nil, fmt.Errorf("invalid filters-file %q: path traversal forbidden", ff)
		}
		if abs, err := filepath.Abs(ff); err == nil {
			bisyncParams["filtersFile"] = abs
		}
	}

	if len(compiled.Filter) > 0 {
		bisyncParams["_filter"] = compiled.Filter
	}

	if len(compiled.Config) > 0 {
		bisyncParams["_config"] = compiled.Config
	}

	return bisyncParams, nil
}
