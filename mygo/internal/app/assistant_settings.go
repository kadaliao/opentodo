package app

// 设置 → AI 助手 (AssistantSettings.swift): the switch, the service (the
// OpenTodo server with today's requests left, or an OpenAI-compatible
// address of one's own with its models, key and extra fields), when to
// confirm, and 今日计划和回顾's two switches.
//
// Where things are kept:
//   - AIConfig in key_values under its Prefs keys (OTAIEnabled …): the
//     Swift version keeps them in UserDefaults, this client has the
//     database (signing out clears key_values, and with it these).
//   - The custom service's key in the system's credential store, under
//     its own key (aiKeyName), never with the sign-in token, never in the
//     database, never in a log or on screen (the field shows dots, the
//     model only whether one is kept). Where there is no credential store
//     there is no key, and the custom service can't be used.

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// aiPrefKeys are the keys AIConfig is kept under.
var aiPrefKeys = []string{
	assistant.PrefEnabled, assistant.PrefProvider, assistant.PrefCustomBaseURL, assistant.PrefCustomFastModel,
	assistant.PrefCustomSmartModel, assistant.PrefCustomFastExtra, assistant.PrefCustomSmartExtra, assistant.PrefConfirmThreshold,
}

// KVPrefs are assistant.Prefs over the database's key_values: read once,
// kept in memory, each change written through (on the goroutine that
// makes it: in the app, the database's).
type KVPrefs struct {
	db     *data.DB
	mu     sync.Mutex
	values map[string]string
}

// LoadAIPrefs reads AIConfig's keys from db's key_values.
func LoadAIPrefs(ctx context.Context, db *data.DB) *KVPrefs {
	p := &KVPrefs{db: db, values: map[string]string{}}
	for _, k := range aiPrefKeys {
		if v, err := db.GetValue(ctx, k); err == nil && v.OK {
			p.values[k] = v.V
		}
	}
	return p
}

// Pref implements assistant.Prefs.
func (p *KVPrefs) Pref(key string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.values[key]
	return v, ok
}

// SetPref implements assistant.Prefs; it writes to the database.
func (p *KVPrefs) SetPref(key, value string) {
	p.mu.Lock()
	same := p.values[key] == value
	_, had := p.values[key]
	p.values[key] = value
	p.mu.Unlock()
	if same && had {
		return
	}
	if err := p.db.SetValue(context.Background(), key, domain.Some(value)); err != nil {
		log.Print("ai: keeping a setting: ", err)
	}
}

// aiKeyName is the custom service's key in the credential store, under
// the app's identifier (AIKeyStore's `<bundleId>.ai` / `key`).
const aiKeyName = "ai.key"

// secretKeyStore keeps the key in the system's credential store.
type secretKeyStore struct{ secrets secretStore }

func (s secretKeyStore) Token(context.Context) (domain.Opt[string], error) {
	v, err := s.secrets.Get(aiKeyName)
	switch {
	case errors.Is(err, mygo.ErrSecretNotFound):
		return domain.None[string](), nil
	case err != nil:
		return domain.None[string](), err
	}
	return domain.Some(string(v)), nil
}

func (s secretKeyStore) SetToken(_ context.Context, key domain.Opt[string]) error {
	if k, ok := key.Get(); ok {
		return s.secrets.Set(aiKeyName, []byte(k))
	}
	err := s.secrets.Delete(aiKeyName)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

// OpenAIKeyStore is where this device keeps the custom service's key: the
// system's credential store, or nil where there is none (the custom
// service can't be used there; the key never goes to the database).
func OpenAIKeyStore() data.TokenStore { return openAIKeyStore(mygo.Secrets) }

func openAIKeyStore(secrets secretStore) data.TokenStore {
	if _, err := secrets.Get(aiKeyName); errors.Is(err, errors.ErrUnsupported) {
		return nil
	}
	return secretKeyStore{secrets: secrets}
}

// MARK: - The state

// aiStatusLine is the server's 今天 line.
type aiStatusLine struct {
	text string
	warn bool
}

// loadKeyState learns, off the main thread, whether a key is kept.
func (a *assistantState) loadKeyState() {
	keys := a.keys
	if keys == nil {
		return
	}
	a.begin()
	go func() {
		defer a.end()
		k, err := keys.Token(context.Background())
		stored := err == nil && k.OK && k.V != ""
		a.post(func() { a.keyStored.Set(stored) })
	}()
}

// setConfig changes the config: at once on screen, kept on the database's
// goroutine.
func (a *assistantState) setConfig(fn func(*assistant.AIConfig)) {
	c := a.config.Peek()
	fn(&c)
	if c == a.config.Peek() {
		return
	}
	a.config.Set(c)
	prefs := a.prefs
	a.l.write(func(context.Context) error { c.Save(prefs); return nil }, nil)
	if c.Enabled && c.Provider == assistant.ProviderServer {
		a.refreshStatus()
	}
}

// setKey keeps the key (empty: none), off the main thread.
func (a *assistantState) setKey(key string) {
	keys := a.keys
	if keys == nil {
		return
	}
	key = strings.TrimSpace(key)
	a.keyStored.Set(key != "")
	value := domain.None[string]()
	if key != "" {
		value = domain.Some(key)
	}
	a.begin()
	go func() {
		defer a.end()
		if err := keys.SetToken(context.Background(), value); err != nil {
			// Never the key itself: only that keeping it failed.
			a.post(func() {
				a.keyStored.Set(false)
				a.l.notice("没能保存密钥", nil)
			})
		}
	}()
}

// refreshStatus asks the server for today's requests left.
func (a *assistantState) refreshStatus() {
	c := a.config.Peek()
	if !c.Enabled || c.Provider != assistant.ProviderServer {
		return
	}
	acct, ok := a.account().Get()
	if !ok || acct.Token == "" {
		a.status.Set(aiStatusLine{text: "登录后可以用"})
		return
	}
	a.status.Set(aiStatusLine{})
	fetch := a.fetch
	a.begin()
	go func() {
		defer a.end()
		ctx, cancel := context.WithTimeout(context.Background(), assistant.StatusTimeout+time.Second)
		defer cancel()
		s, err := fetch(ctx, acct)
		line := statusLine(s, err)
		a.post(func() { a.status.Set(line) })
	}()
}

// statusLine is AssistantSettings' StatusLine in words.
func statusLine(s assistant.AIStatus, err error) aiStatusLine {
	if err != nil {
		e := assistant.AsAssistantError(err)
		switch e {
		case assistant.ErrSignedOut:
			return aiStatusLine{text: "登录后可以用"}
		case assistant.ErrDisabled:
			return aiStatusLine{text: "服务器暂时没有开放 AI", warn: true}
		}
		return aiStatusLine{text: e.Message()}
	}
	if !s.Enabled {
		return aiStatusLine{text: "服务器暂时没有开放 AI", warn: true}
	}
	text := "还剩 " + strconv.Itoa(s.Remaining) + " 次"
	if s.Limit > 0 {
		text += "（每天 " + strconv.Itoa(s.Limit) + " 次）"
	}
	return aiStatusLine{text: text, warn: s.Remaining == 0}
}

// thresholds are 确认's choices, with value among them.
func thresholds(value int) []int {
	all := []int{0, 3, 5, 10, 20}
	for i, n := range all {
		if n == value {
			return all
		}
		if n > value {
			return append(append(append([]int{}, all[:i]...), value), all[i:]...)
		}
	}
	return append(all, value)
}

// settingsValues are what 设置 → AI 助手 shows.
func (a *assistantState) settingsValues() ui.AssistantSettingsValues {
	c := a.config.Get()
	app := a.l.st.app.Get()
	v := ui.AssistantSettingsValues{
		Enabled: c.Enabled, Provider: string(c.Provider),
		URL: c.CustomBaseURL, Fast: c.CustomFastModel, Smart: c.CustomSmartModel,
		FastExtra: c.CustomFastExtra, SmartExtra: c.CustomSmartExtra,
		FastExtraBad:  !c.Extra(assistant.TierFast).OK,
		SmartExtraBad: !c.Extra(assistant.TierSmart).OK,
		KeysAvailable: a.keys != nil,
		PlanCard:      app.PlanCard,
		WeeklyReview:  app.WeeklyReview,
	}
	st := a.status.Get()
	v.Status, v.StatusWarn = st.text, st.warn
	switch {
	case a.keys == nil:
		v.CustomNote = "这台设备不能把密钥存进钥匙串，自定义服务用不了。"
	case !c.IsCustomComplete() || !a.keyStored.Get():
		v.CustomNote = "填好地址、快模型和密钥后才能用。密钥只存在这台设备的钥匙串里。"
	default:
		v.CustomNote = "密钥只存在这台设备的钥匙串里。普通指令用快模型，计划、复盘这类用强模型。"
	}
	for _, n := range thresholds(c.ConfirmThreshold) {
		title := "超过 " + strconv.Itoa(n) + " 个时"
		if n == 0 {
			title = "每次都先确认"
		}
		v.Thresholds = append(v.Thresholds, ui.Choice{ID: strconv.Itoa(n), Title: title, Checked: n == c.ConfirmThreshold})
	}
	return v
}

// settingsModel is 设置 → AI 助手 for the screens.
func (a *assistantState) settingsModel() *ui.AssistantSettingsModel {
	return &ui.AssistantSettingsModel{
		Values:     a.settingsValues,
		SetEnabled: func(on bool) { a.setConfig(func(c *assistant.AIConfig) { c.Enabled = on }) },
		SetProvider: func(id string) {
			a.setConfig(func(c *assistant.AIConfig) {
				if id == string(assistant.ProviderCustom) {
					c.Provider = assistant.ProviderCustom
				} else {
					c.Provider = assistant.ProviderServer
				}
			})
		},
		SetField: func(field, value string) {
			a.setConfig(func(c *assistant.AIConfig) {
				switch field {
				case "url":
					c.CustomBaseURL = value
				case "fast":
					c.CustomFastModel = value
				case "smart":
					c.CustomSmartModel = value
				case "fastExtra":
					c.CustomFastExtra = value
				case "smartExtra":
					c.CustomSmartExtra = value
				}
			})
		},
		SetKey:    a.setKey,
		KeyStored: a.keyStored.Get,
		SetThreshold: func(id string) {
			if n, err := strconv.Atoi(id); err == nil {
				a.setConfig(func(c *assistant.AIConfig) { c.ConfirmThreshold = n })
			}
		},
		SetPlanCard: func(on bool) { a.l.st.change(func(s *data.LocalSettings) { s.SetPlanCard(on) }) },
		SetWeeklyReview: func(on bool) {
			a.l.st.change(func(s *data.LocalSettings) { s.SetWeeklyReview(on) })
		},
		Refresh: a.refreshStatus,
		MCP:     a.l.mcpModel(),
	}
}
