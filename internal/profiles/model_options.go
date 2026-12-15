package profiles

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// UnmarshalJSON flexibly deserializes SafetySettings supporting both delete_threshold_pct
// and max_delete_percent (as float, int, or string percentage), failure_threshold, and canary_validation.
func (s *SafetySettings) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" || trimmed == "" {
		return nil
	}
	type Alias SafetySettings
	aux := (*Alias)(s)
	if err := json.Unmarshal(data, aux); err != nil {
		// Non-fatal if fields were typed differently; fallback to raw parsing
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	for _, key := range []string{"max_delete_percent", "delete_threshold_pct"} {
		if val, exists := raw[key]; exists && val != nil {
			switch v := val.(type) {
			case float64:
				s.DeleteThresholdPct = v
			case string:
				v = strings.TrimSuffix(strings.TrimSpace(v), "%")
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					s.DeleteThresholdPct = f
				}
			}
			break
		}
	}
	if val, exists := raw["failure_threshold"]; exists && val != nil {
		switch v := val.(type) {
		case float64:
			s.FailureThreshold = int(v)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				s.FailureThreshold = n
			}
		}
	}
	if val, exists := raw["canary_validation"]; exists && val != nil {
		switch v := val.(type) {
		case bool:
			s.CanaryValidation = v
		case string:
			s.CanaryValidation = strings.EqualFold(v, "true") || v == "1"
		}
	}
	return nil
}

// MaxDeleteValue represents a max-delete threshold as either an absolute file count (e.g. "10")
// or a percentage ratio (e.g. "10%").
type MaxDeleteValue string

func (m *MaxDeleteValue) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" || trimmed == `""` || trimmed == "" {
		*m = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		*m = MaxDeleteValue(strings.Trim(trimmed, `"`))
		return nil
	}
	*m = MaxDeleteValue(trimmed)
	return nil
}

func (m MaxDeleteValue) MarshalJSON() ([]byte, error) {
	s := string(m)
	if s == "" {
		return []byte("null"), nil
	}
	if strings.HasSuffix(s, "%") {
		return json.Marshal(s)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return json.Marshal(n)
	}
	return json.Marshal(s)
}

func (m MaxDeleteValue) String() string {
	return string(m)
}

// Validate checks that MaxDeleteValue is a non-negative integer or percentage between 0% and 100%.
func (m MaxDeleteValue) Validate() error {
	s := strings.TrimSpace(string(m))
	if s == "" {
		return nil
	}
	if strings.HasSuffix(s, "%") {
		numStr := strings.TrimSpace(strings.TrimSuffix(s, "%"))
		val, err := strconv.ParseFloat(numStr, 64)
		if err != nil || val < 0 || val > 100 {
			return fmt.Errorf("%w: %q", ErrInvalidMaxDelete, s)
		}
		return nil
	}
	val, err := strconv.Atoi(s)
	if err != nil || val < 0 {
		return fmt.Errorf("%w: %q", ErrInvalidMaxDelete, s)
	}
	return nil
}

// Clone creates a deep copy of Profile, isolating mutable pointers, slices, and maps.
func (p *Profile) Clone() *Profile {
	if p == nil {
		return nil
	}
	c := *p

	if p.Flags.ConflictResolve != nil {
		cr := *p.Flags.ConflictResolve
		c.Flags.ConflictResolve = &cr
	}
	if p.Flags.MaxDelete != nil {
		md := *p.Flags.MaxDelete
		c.Flags.MaxDelete = &md
	}
	if p.Flags.CanaryValidation != nil {
		cv := *p.Flags.CanaryValidation
		c.Flags.CanaryValidation = &cv
	}
	if p.Flags.CompareMode != nil {
		cm := *p.Flags.CompareMode
		c.Flags.CompareMode = &cm
	}
	if p.Flags.RemoveEmptyDirs != nil {
		red := *p.Flags.RemoveEmptyDirs
		c.Flags.RemoveEmptyDirs = &red
	}
	if p.Flags.CreateEmptyDirs != nil {
		ced := *p.Flags.CreateEmptyDirs
		c.Flags.CreateEmptyDirs = &ced
	}
	if p.Flags.ProviderOptions != nil {
		po := make(ProviderOptionsMap, len(p.Flags.ProviderOptions))
		for k, v := range p.Flags.ProviderOptions {
			po[k] = v
		}
		c.Flags.ProviderOptions = po
	}

	if p.ExcludePatterns != nil {
		ep := make([]string, len(p.ExcludePatterns))
		copy(ep, p.ExcludePatterns)
		c.ExcludePatterns = ep
	}
	if p.Tags != nil {
		tags := make([]string, len(p.Tags))
		copy(tags, p.Tags)
		c.Tags = tags
	}

	if p.State.LastSync != nil {
		ls := *p.State.LastSync
		c.State.LastSync = &ls
	}
	if p.State.NextSync != nil {
		ns := *p.State.NextSync
		c.State.NextSync = &ns
	}

	return &c
}

// ProviderOptionsMap maps provider-specific option names to string values.
// It implements flexible JSON unmarshaling to coerce booleans, numbers, and strings into strings.
type ProviderOptionsMap map[string]string

func (p *ProviderOptionsMap) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" || trimmed == "" {
		*p = make(ProviderOptionsMap)
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	res := make(ProviderOptionsMap, len(raw))
	for k, v := range raw {
		if v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			res[k] = val
		case bool:
			res[k] = strconv.FormatBool(val)
		case float64:
			if val == float64(int64(val)) {
				res[k] = strconv.FormatInt(int64(val), 10)
			} else {
				res[k] = strconv.FormatFloat(val, 'f', -1, 64)
			}
		default:
			b, err := json.Marshal(val)
			if err == nil {
				res[k] = string(b)
			} else {
				res[k] = fmt.Sprint(val)
			}
		}
	}
	*p = res
	return nil
}
