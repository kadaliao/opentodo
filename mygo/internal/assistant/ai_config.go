// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/AIConfig.swift.
//
// The assistant's settings on this device: on or off, our server or an
// OpenAI-compatible address of the person's own (with a model per tier and
// optional extra request fields per tier), and how many existing tasks one
// command may change before it asks first. Kept in the device's own
// preferences (Prefs; Swift's UserDefaults), not in `key_values`: signing
// out clears `key_values` (the sync engine), and a key the person typed in
// shouldn't go with it. The key itself is in the system's credential store
// (a data.TokenStore under AIKeyService / AIKeyAccount), never the database.
//
//	config := assistant.LoadAIConfig(prefs)
//	config.Provider = assistant.ProviderCustom
//	config.CustomBaseURL = "https://api.deepseek.com/v1"
//	config.Save(prefs)
//	client, err := assistant.MakeLLMClient(ctx, config, account, keys)
//
// Not ported: AIKeyStore's keychain lookup (Apple's keychain; the app layer
// owns the credential store) and UserDefaults (Prefs stands in for it).

package assistant

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// AIProvider is where requests go. Its value is what Save stores (Swift's
// raw value).
type AIProvider string

const (
	// ProviderServer is our server, with the sign-in; a daily limit.
	ProviderServer AIProvider = "server"
	// ProviderCustom is the person's own address and key; no limit.
	ProviderCustom AIProvider = "custom"
)

// DefaultConfirmThreshold is how many existing tasks one command changes
// without asking first.
const DefaultConfirmThreshold = 5

// AIConfig is the assistant's settings. Start from NewAIConfig (Swift's
// `AIConfig()`): the zero value is turned off, with no provider.
// Comparable with `==`.
type AIConfig struct {
	Enabled  bool
	Provider AIProvider
	// CustomBaseURL is `https://api.deepseek.com/v1` and the like
	// (`/chat/completions` is added).
	CustomBaseURL   string
	CustomFastModel string
	// CustomSmartModel empty: the fast one.
	CustomSmartModel string
	// CustomFastExtra and CustomSmartExtra are a JSON object merged into
	// each fast / smart request body as it is (`{"thinking":{"type":
	// "disabled"}}`, `{"temperature":0.3}` …). Empty or not an object:
	// nothing.
	CustomFastExtra  string
	CustomSmartExtra string
	// ConfirmThreshold: more existing tasks than this in one command are
	// shown first and changed only when confirmed; 0 asks before every
	// change.
	ConfirmThreshold int
}

// NewAIConfig returns the settings out of the box: on, through our server,
// asking first above DefaultConfirmThreshold tasks.
func NewAIConfig() AIConfig {
	return AIConfig{Enabled: true, Provider: ProviderServer, ConfirmThreshold: DefaultConfirmThreshold}
}

// IsCustomComplete reports whether the address and a model are filled in
// (the key is checked apart).
func (c AIConfig) IsCustomComplete() bool {
	return trimWhitespaces(c.CustomBaseURL) != "" && trimWhitespaces(c.CustomFastModel) != ""
}

// Extra returns the extra fields for tier, read; None when the text is set
// but isn't a JSON object (the settings screen can say so).
func (c AIConfig) Extra(tier LLMTier) domain.Opt[domain.JSONObject] {
	text := c.CustomFastExtra
	if tier != TierFast {
		text = c.CustomSmartExtra
	}
	text = domain.FoundationTrimmed(text)
	if text == "" {
		return domain.Some(domain.JSONObject{})
	}
	v, ok := domain.ParseJSON(text).Get()
	if !ok {
		return domain.None[domain.JSONObject]()
	}
	return v.ObjectValue()
}

// MARK: Stored

// Prefs is where AIConfig is kept: the device's own preferences (Swift's
// UserDefaults), outside the database. Values are strings: booleans as
// "true" / "false", numbers in decimal. Implementations must be safe for
// use from any goroutine.
type Prefs interface {
	// Pref returns the value stored under key; false when there is none.
	Pref(key string) (string, bool)
	// SetPref stores value under key.
	SetPref(key, value string)
}

// The Prefs keys of AIConfig (Swift's `AIPrefs`).
const (
	// PrefEnabled is a bool, default true.
	PrefEnabled = "OTAIEnabled"
	// PrefProvider is `server` / `custom`, default server.
	PrefProvider         = "OTAIProvider"
	PrefCustomBaseURL    = "OTAICustomBaseURL"
	PrefCustomFastModel  = "OTAICustomFastModel"
	PrefCustomSmartModel = "OTAICustomSmartModel"
	PrefCustomFastExtra  = "OTAICustomFastExtra"
	PrefCustomSmartExtra = "OTAICustomSmartExtra"
	// PrefConfirmThreshold is an int, default 5.
	PrefConfirmThreshold = "OTAIConfirmThreshold"
)

// LoadAIConfig reads the settings from p; what isn't stored (or can't be
// read) takes its default.
func LoadAIConfig(p Prefs) AIConfig {
	c := NewAIConfig()
	if v, ok := p.Pref(PrefEnabled); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			c.Enabled = b
		}
	}
	if v, ok := p.Pref(PrefProvider); ok && (v == string(ProviderServer) || v == string(ProviderCustom)) {
		c.Provider = AIProvider(v)
	}
	str := func(key string) string {
		v, _ := p.Pref(key)
		return v
	}
	c.CustomBaseURL = str(PrefCustomBaseURL)
	c.CustomFastModel = str(PrefCustomFastModel)
	c.CustomSmartModel = str(PrefCustomSmartModel)
	c.CustomFastExtra = str(PrefCustomFastExtra)
	c.CustomSmartExtra = str(PrefCustomSmartExtra)
	if v, ok := p.Pref(PrefConfirmThreshold); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.ConfirmThreshold = n
		}
	}
	c.ConfirmThreshold = max(c.ConfirmThreshold, 0)
	return c
}

// Save stores the settings in p.
func (c AIConfig) Save(p Prefs) {
	p.SetPref(PrefEnabled, strconv.FormatBool(c.Enabled))
	p.SetPref(PrefProvider, string(c.Provider))
	p.SetPref(PrefCustomBaseURL, c.CustomBaseURL)
	p.SetPref(PrefCustomFastModel, c.CustomFastModel)
	p.SetPref(PrefCustomSmartModel, c.CustomSmartModel)
	p.SetPref(PrefCustomFastExtra, c.CustomFastExtra)
	p.SetPref(PrefCustomSmartExtra, c.CustomSmartExtra)
	p.SetPref(PrefConfirmThreshold, strconv.Itoa(c.ConfirmThreshold))
}

// MemoryPrefs are preferences in memory: tests and previews.
type MemoryPrefs struct {
	mu     sync.Mutex
	values map[string]string
}

// NewMemoryPrefs returns empty preferences.
func NewMemoryPrefs() *MemoryPrefs { return &MemoryPrefs{values: map[string]string{}} }

// Pref implements Prefs.
func (m *MemoryPrefs) Pref(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[key]
	return v, ok
}

// SetPref implements Prefs.
func (m *MemoryPrefs) SetPref(key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = value
}

// Where the person's own API key is kept, in the system's credential store:
// service `<app id>.ai`, account `key` (Swift's `AIKeyStore.keychain`).
// Never the database: KeyValueTokenStore is where the sign-in token falls
// back to, and the key would overwrite it.
const AIKeyAccount = "key"

// AIKeyService returns the credential store's service for the key of the
// app appID (`com.liaoxingyi.opentodo`): the sign-in's own service with
// `.ai` after it, so the two never share an item.
func AIKeyService(appID string) string { return appID + ".ai" }

// MemoryKeyStore is a key kept in memory: tests and previews (Swift's
// `InMemoryKeyStore`). It is data.MemoryTokenStore.
func MemoryKeyStore(key domain.Opt[string]) data.TokenStore { return data.NewMemoryTokenStore(key) }

// MakeLLMClient returns the client config calls for: through the server
// with account's sign-in (None: signed out), or the custom address with the
// key in keys (nil: no key can be kept). The error is an AssistantError.
func MakeLLMClient(ctx context.Context, config AIConfig, account domain.Opt[data.Account], keys data.TokenStore) (*OpenAICompatibleClient, error) {
	if !config.Enabled {
		return nil, ErrNotConfigured
	}
	switch config.Provider {
	case ProviderServer:
		a, ok := account.Get()
		if !ok || a.Token == "" {
			return nil, ErrSignedOut
		}
		return NewOpenAICompatibleClient(ServerEndpoint(a.ServerURL, a.Token)), nil
	case ProviderCustom:
		if !config.IsCustomComplete() || keys == nil {
			return nil, ErrNotConfigured
		}
		key, err := keys.Token(ctx)
		k, ok := key.Get()
		if err != nil || !ok || k == "" {
			return nil, ErrNotConfigured
		}
		return NewOpenAICompatibleClient(CustomEndpoint(
			config.CustomBaseURL, k, trimWhitespaces(config.CustomFastModel), trimWhitespaces(config.CustomSmartModel),
			config.Extra(TierFast).Or(domain.JSONObject{}), config.Extra(TierSmart).Or(domain.JSONObject{}),
		)), nil
	}
	return nil, ErrNotConfigured
}

// trimWhitespaces is Swift's `s.trimmingCharacters(in: .whitespaces)`:
// spaces and tabs (Unicode Zs, U+0009 and U+200B, which Foundation keeps
// in the set) off both ends, newlines left.
func trimWhitespaces(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '\t' || r == 0x200B || unicode.Is(unicode.Zs, r) })
}
