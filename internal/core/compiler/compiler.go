package compiler

import (
	"fmt"
	"strconv"
	"strings"
)

type TargetType int

const (
	TypeIgnore TargetType = iota
	TypeParamBool
	TypeConfigBool
	TypeBackendBool
	TypeBackendStr
	TypeParam
	TypeConfigStr
	TypeConfigInt
	TypeConfigFloat
	TypeParamMaxDelete
)

type OptionMapping struct {
	Type      TargetType
	TargetKey string
}

// DisallowedFlags contains dangerous or unsupported flags that must be explicitly rejected.
var DisallowedFlags = map[string]string{
	"--rc":               "remote control daemon flags cannot be passed inside sync arguments",
	"--rc-addr":          "remote control daemon flags cannot be passed inside sync arguments",
	"--rc-user":          "remote control daemon flags cannot be passed inside sync arguments",
	"--rc-pass":          "remote control daemon flags cannot be passed inside sync arguments",
	"--rc-web-gui":       "remote control daemon flags cannot be passed inside sync arguments",
	"--daemon":           "daemon execution flags cannot be passed inside sync arguments",
	"--pid-file":         "pid file management flags cannot be passed inside sync arguments",
	"--password-command": "disallowed external authentication flag",    // betterleaks:allow
	"--ask-password":     "disallowed interactive authentication flag", // betterleaks:allow
}

var CLIToRCMap = map[string]OptionMapping{
	// Logging & console formatting
	"--use-json-log": {TypeConfigBool, "LogJSON"},
	"--verbose":      {TypeConfigBool, "Verbose"},
	"-v":             {TypeConfigBool, "Verbose"},
	"--color":        {TypeIgnore, "color"},

	// Drive-specific options (passed as connection string options on path1)
	"--drive-export-formats":    {TypeBackendStr, "export_formats"},
	"--drive-import-formats":    {TypeBackendStr, "import_formats"},
	"--drive-skip-gdocs":        {TypeBackendBool, "skip_gdocs"},
	"--drive-use-trash":         {TypeBackendBool, "use_trash"},
	"--drive-shared-with-me":    {TypeBackendBool, "shared_with_me"},
	"--drive-acknowledge-abuse": {TypeBackendBool, "acknowledge_abuse"},
	"--drive-skip-shortcuts":    {TypeBackendBool, "skip_shortcuts"},

	// OneDrive-specific options
	"--onedrive-delta":       {TypeBackendBool, "delta"},
	"--onedrive-no-versions": {TypeBackendBool, "no_versions"},
	"--onedrive-chunk-size":  {TypeBackendStr, "chunk_size"},

	// S3-specific options
	"--s3-chunk-size":    {TypeBackendStr, "chunk_size"},
	"--s3-storage-class": {TypeBackendStr, "storage_class"},

	// Dropbox-specific options
	"--dropbox-chunk-size": {TypeBackendStr, "chunk_size"},

	// Bisync parameters
	"--check-access":      {TypeParamBool, "checkAccess"},
	"--check-first":       {TypeParamBool, "checkFirst"},
	"--max-delete":        {TypeParamMaxDelete, "maxDelete"},
	"--remove-empty-dirs": {TypeParamBool, "removeEmptyDirs"},
	"--resilient":         {TypeParamBool, "resilient"},
	"--recover":           {TypeParamBool, "recover"},
	"--compare":           {TypeParam, "compare"},

	// Conflict handling
	"--conflict-resolve": {TypeParam, "conflictResolve"},
	"--conflict-loser":   {TypeParam, "conflictLoser"},

	// Filters
	"--filters-file": {TypeParam, "filtersFile"},

	// Global Engine Config (under _config)
	"--track-renames":          {TypeConfigBool, "TrackRenames"},
	"--track-renames-strategy": {TypeConfigStr, "TrackRenamesStrategy"},
	"--fast-list":              {TypeConfigBool, "UseListR"},
	"--buffer-size":            {TypeConfigStr, "BufferSize"},
	"--bwlimit":                {TypeConfigStr, "BwLimit"},
	"--checkers":               {TypeConfigInt, "Checkers"},
	"--transfers":              {TypeConfigInt, "Transfers"},
	"--checksum":               {TypeConfigBool, "CheckSum"},
	"--slow-hash":              {TypeParamBool, "slowHash"},
	"--retries":                {TypeConfigInt, "Retries"},
	"--retries-sleep":          {TypeConfigStr, "RetriesSleep"},
	"--low-level-retries":      {TypeConfigInt, "LowLevelRetries"},
	"--tpslimit":               {TypeConfigFloat, "TPSLimit"},
	"--tpslimit-burst":         {TypeConfigInt, "TPSLimitBurst"},

	// Execution Controls & Safety
	"--dry-run":               {TypeParamBool, "dryRun"},
	"--resync":                {TypeParamBool, "resync"},
	"--force":                 {TypeParamBool, "force"},
	"--check-filename":        {TypeIgnore, "checkFilename"},
	"--create-empty-src-dirs": {TypeParamBool, "createEmptySrcDirs"},
}

// FlagCompilationResult captures the parsed parameters, engine config, filter rules,
// backend connection options, unrecognized flags, and errors from CLI argument validation.
type FlagCompilationResult struct {
	Valid             bool                   `json:"valid"`
	Params            map[string]interface{} `json:"params"`
	Config            map[string]interface{} `json:"config,omitempty"`
	Filter            map[string]interface{} `json:"filter,omitempty"`
	BackendOptions    []string               `json:"backend_options,omitempty"`
	UnrecognizedFlags []string               `json:"unrecognized_flags,omitempty"`
	Errors            []string               `json:"errors,omitempty"`
}

// parseStrictBoolFlag validates boolean CLI flag values, failing closed on malformed values.
func parseStrictBoolFlag(flagName, rawVal string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(rawVal)) {
	case "true", "1", "yes", "on", "t":
		return true, nil
	case "false", "0", "no", "off", "f":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q for flag %s (expected true/false, 1/0)", rawVal, flagName)
	}
}

// CompileFlagsToParams parses and compiles CLI flags into bisync parameters, engine config,
// and backend options without requiring local filesystem presence or canary validation.
func CompileFlagsToParams(argsList []string) (FlagCompilationResult, error) {
	bisyncParams := make(map[string]interface{})
	engineConfig := make(map[string]interface{})
	var backendOptions []string
	var excludeRules []string
	var unrecognized []string
	var errMsgs []string

	i := 0
	for i < len(argsList) {
		arg := argsList[i]
		if arg == "--exclude" {
			i++
			if i < len(argsList) && !strings.HasPrefix(argsList[i], "-") {
				pattern := strings.TrimSpace(argsList[i])
				if pattern != "" {
					excludeRules = append(excludeRules, pattern)
				} else {
					errMsgs = append(errMsgs, "flag --exclude requires a non-empty value")
				}
				i++
			} else {
				errMsgs = append(errMsgs, "flag --exclude requires a value")
			}
			continue
		}
		if strings.HasPrefix(arg, "--exclude=") {
			pattern := strings.TrimSpace(strings.TrimPrefix(arg, "--exclude="))
			if pattern != "" {
				excludeRules = append(excludeRules, pattern)
			} else {
				errMsgs = append(errMsgs, "flag --exclude requires a non-empty value")
			}
			i++
			continue
		}
		flagName := arg
		flagVal := ""
		hasEqual := false
		if cutFlag, cutVal, ok := strings.Cut(arg, "="); ok {
			flagName = cutFlag
			flagVal = cutVal
			hasEqual = true
		}

		if reason, disallowed := DisallowedFlags[flagName]; disallowed {
			errMsgs = append(errMsgs, fmt.Sprintf("disallowed flag %s: %s", flagName, reason))
			if !hasEqual && i+1 < len(argsList) && !strings.HasPrefix(argsList[i+1], "-") {
				i++
			}
			i++
			continue
		}

		// Helper to consume next argument as flag value if not using =
		consumeValue := func() (string, bool) {
			if hasEqual {
				if strings.TrimSpace(flagVal) == "" {
					errMsgs = append(errMsgs, fmt.Sprintf("flag %s requires a non-empty value", flagName))
					return "", false
				}
				return flagVal, true
			}
			if i+1 < len(argsList) && !strings.HasPrefix(argsList[i+1], "-") {
				i++
				if strings.TrimSpace(argsList[i]) == "" {
					errMsgs = append(errMsgs, fmt.Sprintf("flag %s requires a non-empty value", flagName))
					return "", false
				}
				return argsList[i], true
			}
			errMsgs = append(errMsgs, fmt.Sprintf("flag %s requires a value", flagName))
			return "", false
		}

		if mapping, found := CLIToRCMap[flagName]; found {
			switch mapping.Type {
			case TypeIgnore:
				if !hasEqual && i+1 < len(argsList) && !strings.HasPrefix(argsList[i+1], "-") {
					i++
				}
			case TypeParamBool:
				valBool := true
				if hasEqual {
					var bErr error
					valBool, bErr = parseStrictBoolFlag(flagName, flagVal)
					if bErr != nil {
						errMsgs = append(errMsgs, bErr.Error())
					}
				}
				bisyncParams[mapping.TargetKey] = valBool
			case TypeConfigBool:
				valBool := true
				if hasEqual {
					var bErr error
					valBool, bErr = parseStrictBoolFlag(flagName, flagVal)
					if bErr != nil {
						errMsgs = append(errMsgs, bErr.Error())
					}
				}
				if mapping.TargetKey == "Verbose" {
					if valBool {
						engineConfig["Verbose"] = 1
					} else {
						engineConfig["Verbose"] = 0
					}
				} else {
					engineConfig[mapping.TargetKey] = valBool
				}
			case TypeBackendBool:
				valStr := "true"
				if hasEqual {
					b, bErr := parseStrictBoolFlag(flagName, flagVal)
					if bErr != nil {
						errMsgs = append(errMsgs, bErr.Error())
					}
					valStr = strconv.FormatBool(b)
				}
				backendOptions = append(backendOptions, fmt.Sprintf("%s=%s", mapping.TargetKey, valStr))
			case TypeBackendStr:
				val, ok := consumeValue()
				if ok {
					if strings.ContainsAny(val, "\":\\\r\n\x00") || containsUnprintable(val) {
						errMsgs = append(errMsgs, fmt.Sprintf("invalid value for %s: contains illegal characters (quotes, colons, backslashes, or control characters)", flagName))
					} else if strings.Contains(val, ",") || strings.Contains(val, " ") {
						backendOptions = append(backendOptions, fmt.Sprintf("%s=\"%s\"", mapping.TargetKey, val))
					} else {
						backendOptions = append(backendOptions, fmt.Sprintf("%s=%s", mapping.TargetKey, val))
					}
				}
			case TypeParam:
				val, ok := consumeValue()
				if ok {
					bisyncParams[mapping.TargetKey] = val
				}
			case TypeParamMaxDelete:
				valStr, ok := consumeValue()
				if ok {
					valStr = strings.TrimSuffix(strings.TrimSpace(valStr), "%")
					if intVal, err := strconv.Atoi(valStr); err == nil {
						bisyncParams[mapping.TargetKey] = intVal
						engineConfig["MaxDelete"] = intVal
					} else {
						errMsgs = append(errMsgs, fmt.Sprintf("invalid integer or percentage for %s: %q", flagName, valStr))
					}
				}
			case TypeConfigStr:
				val, ok := consumeValue()
				if ok {
					engineConfig[mapping.TargetKey] = val
				}
			case TypeConfigInt:
				valStr, ok := consumeValue()
				if ok {
					if intVal, err := strconv.Atoi(valStr); err == nil {
						engineConfig[mapping.TargetKey] = intVal
					} else {
						errMsgs = append(errMsgs, fmt.Sprintf("invalid integer for %s: %q", flagName, valStr))
					}
				}
			case TypeConfigFloat:
				valStr, ok := consumeValue()
				if ok {
					if fVal, err := strconv.ParseFloat(valStr, 64); err == nil {
						engineConfig[mapping.TargetKey] = fVal
					} else {
						errMsgs = append(errMsgs, fmt.Sprintf("invalid float for %s: %q", flagName, valStr))
					}
				}
			}
		} else {
			if strings.HasPrefix(arg, "-") {
				unrecognized = append(unrecognized, flagName)
			}
			if !hasEqual && strings.HasPrefix(arg, "-") && i+1 < len(argsList) && !strings.HasPrefix(argsList[i+1], "-") {
				i++
			}
		}
		i++
	}

	var filterMap map[string]interface{}
	if len(excludeRules) > 0 {
		filterMap = map[string]interface{}{
			"ExcludeRule": excludeRules,
		}
	}

	result := FlagCompilationResult{
		Valid:             len(errMsgs) == 0,
		Params:            bisyncParams,
		Config:            engineConfig,
		Filter:            filterMap,
		BackendOptions:    backendOptions,
		UnrecognizedFlags: unrecognized,
		Errors:            errMsgs,
	}

	var err error
	if len(errMsgs) > 0 {
		err = fmt.Errorf("flag validation failed: %s", strings.Join(errMsgs, "; "))
	}
	return result, err
}

func containsUnprintable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

