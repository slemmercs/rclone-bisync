package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var validKeyRegex = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// BlockedProcessEnvKeys lists keys that should never be inherited or loaded into process environment from env files.
var BlockedProcessEnvKeys = map[string]bool{
	"PATH":                    true,
	"LD_PRELOAD":              true,
	"LD_LIBRARY_PATH":         true,
	"RCLONE_PASSWORD_COMMAND": true,
	"IFS":                     true,
	"SHELL":                   true,
}

// ValidateKey ensures an environment key follows valid naming conventions.
func ValidateKey(key string) error {
	if !validKeyRegex.MatchString(key) {
		return fmt.Errorf("invalid environment variable key %q: must match ^[A-Za-z_][A-Za-z0-9_]*$", key)
	}
	return nil
}

// ValidateValue ensures an environment value does not contain control characters (newline, carriage return, null byte).
func ValidateValue(val string) error {
	if strings.ContainsAny(val, "\n\r\x00") {
		return fmt.Errorf("environment value contains illegal characters (newline or null byte)")
	}
	return nil
}

// parseEnvLine parses a single line from a .env file, handling comments, 'export ' prefix, and quote unescaping.
func parseEnvLine(rawLine string) (key string, val string, isKV bool, err error) {
	trimmed := strings.TrimSpace(rawLine)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false, nil
	}

	trimmed = strings.TrimPrefix(trimmed, "export ")
	trimmed = strings.TrimSpace(trimmed)

	idx := strings.Index(trimmed, "=")
	if idx == -1 {
		return "", "", false, nil
	}

	k := strings.TrimSpace(trimmed[:idx])
	v := strings.TrimSpace(trimmed[idx+1:])

	// Handle quotes
	if len(v) >= 2 {
		if strings.HasPrefix(v, `'`) && strings.HasSuffix(v, `'`) {
			// Single quotes: literal content without unescaping
			v = v[1 : len(v)-1]
		} else if strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
			// Double quotes: unescape \" and \\
			inner := v[1 : len(v)-1]
			var unescaped strings.Builder
			unescaped.Grow(len(inner))
			escaped := false
			for i := 0; i < len(inner); i++ {
				ch := inner[i]
				if escaped {
					switch ch {
					case '"':
						unescaped.WriteByte('"')
					case '\\':
						unescaped.WriteByte('\\')
					case 'n':
						unescaped.WriteByte('\n')
					case 'r':
						unescaped.WriteByte('\r')
					case 't':
						unescaped.WriteByte('\t')
					default:
						unescaped.WriteByte('\\')
						unescaped.WriteByte(ch)
					}
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else {
					unescaped.WriteByte(ch)
				}
			}
			if escaped {
				unescaped.WriteByte('\\')
			}
			v = unescaped.String()
		}
	}

	return k, v, true, nil
}

// ParseEnvFile reads a .env file and parses its key-value pairs into a map.
// It supports comments (#), optional 'export ' prefix, and balanced single/double quotes with unescaping.
func ParseEnvFile(path string) (map[string]string, error) {
	// #nosec G304 - reading configured environment file
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]string), nil
		}
		return nil, err
	}
	defer f.Close()

	envMap := make(map[string]string)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		k, v, isKV, err := parseEnvLine(scanner.Text())
		if err != nil {
			return nil, err
		}
		if isKV && k != "" {
			envMap[k] = v
		}
	}
	return envMap, scanner.Err()
}

// LoadEnvFile reads a .env file and sets values into the environment if not already set,
// while skipping dangerous or blocked process environment variables.
func LoadEnvFile(path string) error {
	cleanPath := filepath.Clean(path)
	fi, err := os.Stat(cleanPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	// Warn if file permissions are overly permissive (group or world readable)
	if perm := fi.Mode().Perm(); perm&0077 != 0 {
		fmt.Fprintf(os.Stderr, "WARNING: env file %s has permissive permissions %04o (expected 0600)\n", cleanPath, perm)
	}

	envMap, err := ParseEnvFile(cleanPath)
	if err != nil {
		return err
	}
	for key, val := range envMap {
		if BlockedProcessEnvKeys[key] {
			continue
		}
		if current := os.Getenv(key); current == "" {
			_ = os.Setenv(key, val)
		}
	}
	return nil
}

func str2bool(val string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(val))
	switch v {
	case "true", "1", "t", "yes", "y", "on":
		return true
	case "false", "0", "f", "no", "n", "off":
		return false
	default:
		return def
	}
}

func getEnv(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return def
}

func getEnvInt(key string, def int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return def
}

func getEnvFloat(key string, def float64) float64 {
	if val := os.Getenv(key); val != "" {
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f
		}
	}
	return def
}

func getEnvBool(key string, def bool) bool {
	if val := os.Getenv(key); val != "" {
		return str2bool(val, def)
	}
	return def
}

func splitArgs(raw string) []string {
	var args []string
	fields := strings.Fields(raw)
	for _, f := range fields {
		if tr := strings.TrimSpace(f); tr != "" {
			args = append(args, tr)
		}
	}
	return args
}

func parseCommaList(raw string) []string {
	var list []string
	for _, item := range strings.Split(raw, ",") {
		if tr := strings.TrimSpace(item); tr != "" {
			list = append(list, tr)
		}
	}
	return list
}
