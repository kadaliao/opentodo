// Package ai holds the configuration and request handling for the AI relay:
// signed-in users call an OpenAI-compatible model through the server, which
// keeps the key, picks the model and counts requests.
package ai

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the server may run without a zoneinfo database
)

// Config is read from OPENTODO_AI_* environment variables. An empty Key
// turns the relay off.
type Config struct {
	BaseURL    string // without the trailing /chat/completions
	Key        string
	ModelFast  string
	ModelSmart string
	// DailyLimit and GlobalDailyLimit count upstream requests per user and
	// for everyone, per day in Location.
	DailyLimit       int
	GlobalDailyLimit int
	MaxTokens        int // upper bound on max_tokens
	Location         *time.Location
	// FastExtra and SmartExtra are top-level fields merged into every
	// upstream request of that tier, such as DeepSeek's thinking switch.
	FastExtra  map[string]json.RawMessage
	SmartExtra map[string]json.RawMessage
}

// Defaults. The DeepSeek names are the current public ones (deepseek-chat
// and deepseek-reasoner were retired on 2026-07-24).
const (
	DefaultBaseURL          = "https://api.deepseek.com"
	DefaultModelFast        = "deepseek-flash"
	DefaultModelSmart       = "deepseek-v4-pro"
	DefaultDailyLimit       = 200
	DefaultGlobalDailyLimit = 5000
	DefaultMaxTokens        = 8192
	DefaultTZ               = "Asia/Shanghai"
	// DeepSeek thinks unless told not to: fast turns it off, smart asks for
	// it explicitly at the documented default effort.
	DefaultFastExtra  = `{"thinking":{"type":"disabled"}}`
	DefaultSmartExtra = `{"thinking":{"type":"enabled"},"reasoning_effort":"high"}`
)

// reserved are the upstream fields the relay sets itself; an extra may not
// override them.
var reserved = map[string]bool{
	"model": true, "messages": true, "tools": true, "tool_choice": true,
	"parallel_tool_calls": true, "max_tokens": true, "stream": true, "stream_options": true,
}

// FromEnv reads the configuration through getenv (os.Getenv in main).
func FromEnv(getenv func(string) string) (Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var err error
	num := func(key string, def int) int {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return def
		}
		n, e := strconv.Atoi(v)
		if e != nil || n <= 0 {
			if err == nil {
				err = fmt.Errorf("%s must be a positive integer", key)
			}
			return def
		}
		return n
	}
	c := Config{
		BaseURL:          strings.TrimRight(str("OPENTODO_AI_BASE_URL", DefaultBaseURL), "/"),
		Key:              strings.TrimSpace(getenv("OPENTODO_AI_KEY")),
		ModelFast:        str("OPENTODO_AI_MODEL_FAST", DefaultModelFast),
		ModelSmart:       str("OPENTODO_AI_MODEL_SMART", DefaultModelSmart),
		DailyLimit:       num("OPENTODO_AI_DAILY_LIMIT", DefaultDailyLimit),
		GlobalDailyLimit: num("OPENTODO_AI_GLOBAL_DAILY_LIMIT", DefaultGlobalDailyLimit),
		MaxTokens:        num("OPENTODO_AI_MAX_TOKENS", DefaultMaxTokens),
	}
	if err != nil {
		return Config{}, err
	}
	if c.FastExtra, err = parseExtra("OPENTODO_AI_FAST_EXTRA", str("OPENTODO_AI_FAST_EXTRA", DefaultFastExtra)); err != nil {
		return Config{}, err
	}
	if c.SmartExtra, err = parseExtra("OPENTODO_AI_SMART_EXTRA", str("OPENTODO_AI_SMART_EXTRA", DefaultSmartExtra)); err != nil {
		return Config{}, err
	}
	tz := str("OPENTODO_AI_TZ", DefaultTZ)
	if c.Location, err = time.LoadLocation(tz); err != nil {
		return Config{}, fmt.Errorf("OPENTODO_AI_TZ: %w", err)
	}
	return c, nil
}

// parseExtra reads a JSON object of extra upstream fields. "{}" means none.
func parseExtra(key, v string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(v), &m); err != nil || m == nil {
		return nil, fmt.Errorf("%s must be a JSON object", key)
	}
	var bad []string
	for k := range m {
		if reserved[k] {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return nil, fmt.Errorf("%s may not set %s: the server sets those itself", key, strings.Join(bad, ", "))
	}
	return m, nil
}

// Extra is the extra upstream fields for a tier.
func (c Config) Extra(tier string) map[string]json.RawMessage {
	if tier == "smart" {
		return c.SmartExtra
	}
	return c.FastExtra
}

// Enabled reports whether a key is configured.
func (c Config) Enabled() bool { return c.Key != "" }

// Model maps a tier ("fast", "smart", or empty for fast) to a model name.
func (c Config) Model(tier string) (string, bool) {
	switch tier {
	case "", "fast":
		return c.ModelFast, true
	case "smart":
		return c.ModelSmart, true
	}
	return "", false
}

// Day is the quota day t falls on, as YYYY-MM-DD in the configured zone.
func (c Config) Day(t time.Time) string {
	loc := c.Location
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format(time.DateOnly)
}
