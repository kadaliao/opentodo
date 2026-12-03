package ai

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestFromEnvDefaults(t *testing.T) {
	c, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Enabled() || c.BaseURL != DefaultBaseURL || c.ModelFast != DefaultModelFast || c.ModelSmart != DefaultModelSmart ||
		c.DailyLimit != 200 || c.GlobalDailyLimit != 5000 || c.MaxTokens != 8192 || c.Location.String() != "Asia/Shanghai" {
		t.Fatalf("defaults: %+v", c)
	}
	if string(c.FastExtra["thinking"]) != `{"type":"disabled"}` || len(c.FastExtra) != 1 ||
		string(c.SmartExtra["thinking"]) != `{"type":"enabled"}` || string(c.SmartExtra["reasoning_effort"]) != `"high"` {
		t.Fatalf("default extras: %s / %s", c.FastExtra, c.SmartExtra)
	}
	// 16:30 UTC is already the next day in Shanghai.
	if d := c.Day(time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)); d != "2026-12-04" {
		t.Fatalf("Day = %s", d)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	c, err := FromEnv(env(map[string]string{
		"OPENTODO_AI_BASE_URL": "https://example.com/v1/", "OPENTODO_AI_KEY": " k ",
		"OPENTODO_AI_MODEL_FAST": "f", "OPENTODO_AI_MODEL_SMART": "s",
		"OPENTODO_AI_DAILY_LIMIT": "3", "OPENTODO_AI_GLOBAL_DAILY_LIMIT": "9",
		"OPENTODO_AI_MAX_TOKENS": "100", "OPENTODO_AI_TZ": "UTC",
		"OPENTODO_AI_FAST_EXTRA": "{}", "OPENTODO_AI_SMART_EXTRA": ` {"top_p": 0.5} `,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Enabled() || c.Key != "k" || c.BaseURL != "https://example.com/v1" || c.ModelFast != "f" || c.ModelSmart != "s" ||
		c.DailyLimit != 3 || c.GlobalDailyLimit != 9 || c.MaxTokens != 100 || c.Location != time.UTC {
		t.Fatalf("overrides: %+v", c)
	}
	if len(c.FastExtra) != 0 || len(c.SmartExtra) != 1 || string(c.SmartExtra["top_p"]) != "0.5" {
		t.Fatalf("extras: %s / %s", c.FastExtra, c.SmartExtra)
	}
	for _, bad := range []map[string]string{
		{"OPENTODO_AI_DAILY_LIMIT": "0"},
		{"OPENTODO_AI_MAX_TOKENS": "lots"},
		{"OPENTODO_AI_TZ": "Mars/Base"},
		{"OPENTODO_AI_FAST_EXTRA": `{"thinking":`},
		{"OPENTODO_AI_FAST_EXTRA": `["thinking"]`},
		{"OPENTODO_AI_SMART_EXTRA": `null`},
		{"OPENTODO_AI_SMART_EXTRA": `{"model":"x"}`},
		{"OPENTODO_AI_SMART_EXTRA": `{"stream":false,"max_tokens":9}`},
	} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}

func TestUsageFromLine(t *testing.T) {
	for line, want := range map[string]bool{
		`data: {"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":6}}`: true,
		`data: {"choices":[{"delta":{}}],"usage":null}`:                          false,
		`data: [DONE]`: false,
		`: keep-alive`: false,
	} {
		u, ok := UsageFromLine([]byte(line + "\n"))
		if ok != want || (ok && u != (Usage{5, 6})) {
			t.Errorf("%s: %+v %v", line, u, ok)
		}
	}
}
