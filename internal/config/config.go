package config

import (
	"fmt"
	"strings"
)

// Protocol identifies the wire protocol used to talk to an AI provider.
type Protocol string

const (
	ProtocolOpenAIChat      Protocol = "openai_chat"
	ProtocolOpenAIResponses Protocol = "openai_responses"
	ProtocolAnthropic       Protocol = "anthropic"
	ProtocolGemini          Protocol = "gemini"
	ProtocolOllama          Protocol = "ollama"
	ProtocolOpenCode        Protocol = "opencode"
	ProtocolOpenCodeGo      Protocol = "opencode_go"
	ProtocolCustomHTTP      Protocol = "custom_http"
)

// AggregationMode controls how enabled providers are executed during translation.
type AggregationMode string

const (
	AggregationParallel AggregationMode = "parallel"
	AggregationFallback AggregationMode = "fallback"
)

// ThemeMode selects UI theme preference.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// MouseTriggerButton identifies which mouse button directly invokes selection translation.
type MouseTriggerButton string

const (
	MouseTriggerNone     MouseTriggerButton = "none"
	MouseTriggerXButton1 MouseTriggerButton = "xbutton1"
	MouseTriggerXButton2 MouseTriggerButton = "xbutton2"
	MouseTriggerMiddle   MouseTriggerButton = "middle"
)

// CustomHTTPConfig configures generic HTTP/JSON/SSE endpoints when Protocol == ProtocolCustomHTTP.
type CustomHTTPConfig struct {
	Method          string `json:"method"`                    // Default: POST
	Path            string `json:"path"`                      // Optional path appended to BaseURL
	BodyTemplate    string `json:"bodyTemplate"`              // JSON template using {{model}}, {{system}}, {{prompt}}, {{text}}, {{sourceLang}}, {{targetLang}}
	ResponsePath    string `json:"responsePath"`              // Dot path in JSON response, e.g. choices.0.message.content
	Stream          bool   `json:"stream"`                    // Whether response is SSE ("data: ...")
	StreamDeltaPath string `json:"streamDeltaPath,omitempty"` // Dot path in each SSE JSON chunk, e.g. choices.0.delta.content
}

// Provider represents one configured AI translation backend.
type Provider struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Preset        string            `json:"preset,omitempty"` // e.g. deepseek, openai, anthropic, gemini, openrouter, ollama, custom
	Protocol      Protocol          `json:"protocol"`
	Enabled       bool              `json:"enabled"`
	BaseURL       string            `json:"baseUrl"`
	APIKey        string            `json:"apiKey"`
	Model         string            `json:"model"`
	Temperature   float64           `json:"temperature"`
	TimeoutSec    int               `json:"timeoutSec"`
	CustomHeaders map[string]string `json:"customHeaders,omitempty"`
	ExtraBody     map[string]any    `json:"extraBody,omitempty"`
	CustomHTTP    *CustomHTTPConfig `json:"customHttp,omitempty"`
}

// TriggerConfig controls Windows selection triggers and shortcuts.
type TriggerConfig struct {
	SelectionShortcut     string             `json:"selectionShortcut"`     // e.g. "Alt+T"
	InputShortcut         string             `json:"inputShortcut"`         // e.g. "Alt+Shift+T"
	MouseTriggerButton    MouseTriggerButton `json:"mouseTriggerButton"`    // "none", "xbutton1", "xbutton2", "middle"
	InterceptMouseTrigger bool               `json:"interceptMouseTrigger"` // Swallow bound mouse button so browsers do not navigate back/forward
	MouseHoverEnabled     bool               `json:"mouseHoverEnabled"`     // Show floating icon on mouse text selection
	MouseHoverDelayMs     int                `json:"mouseHoverDelayMs"`     // Auto-hide timeout in ms (0 = keep until click elsewhere)
	MouseMinDragPx        int                `json:"mouseMinDragPx"`        // Minimum drag distance in px to count as selection
	RestoreClipboard      bool               `json:"restoreClipboard"`      // Restore user clipboard text after Ctrl+C capture
	HideOnBlur            bool               `json:"hideOnBlur"`            // Hide popup when focus leaves (unless pinned)
	ProcessBlacklist      []string           `json:"processBlacklist"`      // Lowercase exe names where mouse triggers are suppressed
	LaunchAtLogin         bool               `json:"launchAtLogin"`         // Auto-start with Windows
}

// TranslationConfig controls language routing and prompt defaults.
type TranslationConfig struct {
	SourceLang      string          `json:"sourceLang"`      // "auto" or ISO code
	TargetLang      string          `json:"targetLang"`      // e.g. "zh-CN", "en"
	SecondaryTarget string          `json:"secondaryTarget"` // Used when SourceLang is "auto" and detected text is already TargetLang
	AggregationMode AggregationMode `json:"aggregationMode"` // "parallel" or "fallback"
	SystemPrompt    string          `json:"systemPrompt"`    // Optional custom system prompt override
	EnableWordMode  bool            `json:"enableWordMode"`  // Single words get dictionary-style breakdown (phonetics, POS, examples)
	MaxHistory      int             `json:"maxHistory"`
}

// UpdateConfig controls in-app version checking and update source settings.
type UpdateConfig struct {
	AutoCheck          bool   `json:"autoCheck"`
	IncludePrereleases bool   `json:"includePrereleases"`
	GitHubRepo         string `json:"githubRepo"` // Optional "owner/repo" for GitHub Releases fallback
}

// AppConfig is the full persisted configuration for Wob.
type AppConfig struct {
	Version     int               `json:"version"`
	Theme       ThemeMode         `json:"theme"`
	Triggers    TriggerConfig     `json:"triggers"`
	Translation TranslationConfig `json:"translation"`
	Updates     UpdateConfig      `json:"updates"`
	Providers   []Provider        `json:"providers"`
}

// ProviderPreset describes a one-click preset template for the settings UI.
type ProviderPreset struct {
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Protocol       Protocol `json:"protocol"`
	BaseURL        string   `json:"baseUrl"`
	DefaultModel   string   `json:"defaultModel"`
	SuggestedModels []string `json:"suggestedModels"`
	NeedsAPIKey    bool     `json:"needsApiKey"`
	Description    string   `json:"description"`
}

// BuiltinPresets returns ready-to-use provider templates across protocols.
func BuiltinPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			Key:             "deepseek",
			Name:            "DeepSeek",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://api.deepseek.com",
			DefaultModel:    "deepseek-chat",
			SuggestedModels: []string{"deepseek-chat", "deepseek-reasoner"},
			NeedsAPIKey:     true,
			Description:     "DeepSeek 官方 API（OpenAI 兼容协议，支持 deepseek-reasoner 思考过程展示）",
		},
		{
			Key:             "openai",
			Name:            "OpenAI (Chat)",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://api.openai.com/v1",
			DefaultModel:    "gpt-4.1-mini",
			SuggestedModels: []string{"gpt-4.1-mini", "gpt-4.1", "gpt-4o-mini", "o4-mini"},
			NeedsAPIKey:     true,
			Description:     "OpenAI Chat Completions 协议（也适用于 OneAPI / NewAPI 等中转站）",
		},
		{
			Key:             "openai-responses",
			Name:            "OpenAI (Responses)",
			Protocol:        ProtocolOpenAIResponses,
			BaseURL:         "https://api.openai.com/v1",
			DefaultModel:    "gpt-4.1-mini",
			SuggestedModels: []string{"gpt-4.1-mini", "gpt-4.1", "o4-mini"},
			NeedsAPIKey:     true,
			Description:     "OpenAI 新一代 /v1/responses 协议",
		},
		{
			Key:             "anthropic",
			Name:            "Anthropic Claude",
			Protocol:        ProtocolAnthropic,
			BaseURL:         "https://api.anthropic.com",
			DefaultModel:    "claude-sonnet-4-20250514",
			SuggestedModels: []string{"claude-sonnet-4-20250514", "claude-3-7-sonnet-latest", "claude-3-5-haiku-latest"},
			NeedsAPIKey:     true,
			Description:     "Anthropic Messages 协议 (/v1/messages)，支持官方及兼容代理",
		},
		{
			Key:             "gemini",
			Name:            "Google Gemini",
			Protocol:        ProtocolGemini,
			BaseURL:         "https://generativelanguage.googleapis.com",
			DefaultModel:    "gemini-2.5-flash",
			SuggestedModels: []string{"gemini-2.5-flash", "gemini-2.5-pro", "gemini-2.0-flash"},
			NeedsAPIKey:     true,
			Description:     "Google Gemini 原生流式协议 (:streamGenerateContent)",
		},
		{
			Key:             "openrouter",
			Name:            "OpenRouter",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://openrouter.ai/api/v1",
			DefaultModel:    "deepseek/deepseek-chat-v3-0324",
			SuggestedModels: []string{"deepseek/deepseek-chat-v3-0324", "anthropic/claude-sonnet-4", "google/gemini-2.5-flash"},
			NeedsAPIKey:     true,
			Description:     "聚合多模型路由平台（OpenAI Chat 兼容协议）",
		},
		{
			Key:             "siliconflow",
			Name:            "SiliconFlow (硅基流动)",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://api.siliconflow.cn/v1",
			DefaultModel:    "deepseek-ai/DeepSeek-V3",
			SuggestedModels: []string{"deepseek-ai/DeepSeek-V3", "deepseek-ai/DeepSeek-R1", "Qwen/Qwen3-32B"},
			NeedsAPIKey:     true,
			Description:     "硅基流动 API（OpenAI Chat 兼容协议）",
		},
		{
			Key:             "qwen",
			Name:            "通义千问 (DashScope)",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://dashscope.aliyuncs.com/compatible-mode/v1",
			DefaultModel:    "qwen-plus",
			SuggestedModels: []string{"qwen-turbo", "qwen-plus", "qwen-max"},
			NeedsAPIKey:     true,
			Description:     "阿里云百炼 OpenAI 兼容模式",
		},
		{
			Key:             "moonshot",
			Name:            "Moonshot (Kimi)",
			Protocol:        ProtocolOpenAIChat,
			BaseURL:         "https://api.moonshot.cn/v1",
			DefaultModel:    "moonshot-v1-8k",
			SuggestedModels: []string{"moonshot-v1-8k", "kimi-k2-0711-preview"},
			NeedsAPIKey:     true,
			Description:     "月之暗面 Kimi API（OpenAI Chat 兼容协议）",
		},
		{
			Key:             "opencode-go",
			Name:            "OpenCode Go (订阅套餐)",
			Protocol:        ProtocolOpenCodeGo,
			BaseURL:         "https://opencode.ai/inference/go/v1",
			DefaultModel:    "deepseek-v4.1-flash",
			SuggestedModels: []string{"deepseek-v4.1-flash", "deepseek-v4-pro", "glm-5.4", "kimi-k3.1-pro", "qwen4-max", "minimax-m4", "claude-haiku-5-5", "gpt-5.6-luna", "gemini-4-argon"},
			NeedsAPIKey:     true,
			Description:     "OpenCode Go 月度订阅套餐（自动按模型路由 OpenAI Chat / Responses / Anthropic / Gemini 协议并适配 temperature 参数，点“拉取模型”获取全部 Go 套餐模型）",
		},
		{
			Key:             "opencode-zen",
			Name:            "OpenCode Zen (按量网关)",
			Protocol:        ProtocolOpenCodeGo,
			BaseURL:         "https://opencode.ai/zen/v1",
			DefaultModel:    "deepseek-v4.1-flash-free",
			SuggestedModels: []string{"deepseek-v4.1-flash-free", "mimo-v2.6-flash-free", "big-pickle", "gpt-5.2-codex", "claude-sonnet-4-5"},
			NeedsAPIKey:     true,
			Description:     "OpenCode Zen 按量付费 / 免费模型网关（支持自动按模型路由协议，可点击“拉取模型”获取最新列表）",
		},
		{
			Key:             "opencode-serve",
			Name:            "OpenCode Server",
			Protocol:        ProtocolOpenCode,
			BaseURL:         "http://127.0.0.1:4096",
			DefaultModel:    "",
			SuggestedModels: []string{"anthropic/claude-sonnet-4-5", "openai/gpt-4.1-mini", "deepseek/deepseek-chat"},
			NeedsAPIKey:     false,
			Description:     "连接本地或远程 opencode serve（默认端口 4096），直接复用 OpenCode 中已配置的所有提供商与模型；API Key 栏填 OPENCODE_SERVER_PASSWORD（无密码留空）",
		},
		{
			Key:             "ollama",
			Name:            "Ollama (本地模型)",
			Protocol:        ProtocolOllama,
			BaseURL:         "http://127.0.0.1:11434",
			DefaultModel:    "qwen2.5:7b",
			SuggestedModels: []string{"qwen2.5:7b", "deepseek-r1:8b", "llama3.1:8b", "gemma3:4b"},
			NeedsAPIKey:     false,
			Description:     "本地 Ollama 原生 /api/chat 流式协议，无需 API Key",
		},
		{
			Key:             "custom",
			Name:            "自定义 HTTP 协议",
			Protocol:        ProtocolCustomHTTP,
			BaseURL:         "https://example.com/api/translate",
			DefaultModel:    "default",
			SuggestedModels: []string{"default"},
			NeedsAPIKey:     false,
			Description:     "自定义请求体模板、请求头和响应 JSON 路径，适配任意私有或非标准 AI/翻译接口",
		},
	}
}

// DefaultConfig creates a sensible out-of-the-box configuration.
func DefaultConfig() AppConfig {
	return AppConfig{
		Version: 1,
		Theme:   ThemeSystem,
		Triggers: TriggerConfig{
			SelectionShortcut:     "Alt+T",
			InputShortcut:         "Alt+Shift+T",
			MouseTriggerButton:    MouseTriggerXButton1,
			InterceptMouseTrigger: true,
			MouseHoverEnabled:     false,
			MouseHoverDelayMs:     4500,
			MouseMinDragPx:        16,
			RestoreClipboard:      true,
			HideOnBlur:            true,
			ProcessBlacklist: []string{
				"mstsc.exe",
				"taskmgr.exe",
			},
			LaunchAtLogin: false,
		},
		Translation: TranslationConfig{
			SourceLang:      "auto",
			TargetLang:      "zh-CN",
			SecondaryTarget: "en",
			AggregationMode: AggregationParallel,
			SystemPrompt:    "",
			EnableWordMode:  true,
			MaxHistory:      200,
		},
		Updates: UpdateConfig{
			AutoCheck:          true,
			IncludePrereleases: false,
			GitHubRepo:         "ctzcs/Wob",
		},
		Providers: []Provider{
			{
				ID:          "deepseek-default",
				Name:        "DeepSeek",
				Preset:      "deepseek",
				Protocol:    ProtocolOpenAIChat,
				Enabled:     true,
				BaseURL:     "https://api.deepseek.com",
				APIKey:      "",
				Model:       "deepseek-chat",
				Temperature: 0.2,
				TimeoutSec:  45,
			},
			{
				ID:          "openai-default",
				Name:        "OpenAI",
				Preset:      "openai",
				Protocol:    ProtocolOpenAIChat,
				Enabled:     false,
				BaseURL:     "https://api.openai.com/v1",
				APIKey:      "",
				Model:       "gpt-4.1-mini",
				Temperature: 0.2,
				TimeoutSec:  45,
			},
			{
				ID:          "claude-default",
				Name:        "Claude",
				Preset:      "anthropic",
				Protocol:    ProtocolAnthropic,
				Enabled:     false,
				BaseURL:     "https://api.anthropic.com",
				APIKey:      "",
				Model:       "claude-sonnet-4-20250514",
				Temperature: 0.2,
				TimeoutSec:  45,
			},
			{
				ID:          "gemini-default",
				Name:        "Gemini",
				Preset:      "gemini",
				Protocol:    ProtocolGemini,
				Enabled:     false,
				BaseURL:     "https://generativelanguage.googleapis.com",
				APIKey:      "",
				Model:       "gemini-2.5-flash",
				Temperature: 0.2,
				TimeoutSec:  45,
			},
		},
	}
}

// Normalize fills in missing defaults and validates fields.
func (c *AppConfig) Normalize() error {
	if c.Version == 0 {
		c.Version = 1
	}
	if c.Theme == "" {
		c.Theme = ThemeSystem
	}
	if c.Triggers.SelectionShortcut == "" {
		c.Triggers.SelectionShortcut = "Alt+T"
	}
	if c.Triggers.InputShortcut == "" {
		c.Triggers.InputShortcut = "Alt+Shift+T"
	}
	switch c.Triggers.MouseTriggerButton {
	case MouseTriggerNone, MouseTriggerXButton1, MouseTriggerXButton2, MouseTriggerMiddle:
	default:
		c.Triggers.MouseTriggerButton = MouseTriggerXButton1
		c.Triggers.InterceptMouseTrigger = true
	}
	if c.Triggers.MouseMinDragPx <= 0 {
		c.Triggers.MouseMinDragPx = 16
	}
	if c.Triggers.MouseHoverDelayMs < 0 {
		c.Triggers.MouseHoverDelayMs = 4500
	}
	if c.Triggers.ProcessBlacklist == nil {
		c.Triggers.ProcessBlacklist = []string{}
	}
	for i, name := range c.Triggers.ProcessBlacklist {
		c.Triggers.ProcessBlacklist[i] = strings.ToLower(strings.TrimSpace(name))
	}

	if c.Translation.SourceLang == "" {
		c.Translation.SourceLang = "auto"
	}
	if c.Translation.TargetLang == "" {
		c.Translation.TargetLang = "zh-CN"
	}
	if c.Translation.SecondaryTarget == "" {
		c.Translation.SecondaryTarget = "en"
	}
	if c.Translation.AggregationMode != AggregationParallel && c.Translation.AggregationMode != AggregationFallback {
		c.Translation.AggregationMode = AggregationParallel
	}
	if c.Translation.MaxHistory <= 0 {
		c.Translation.MaxHistory = 200
	}
	c.Updates.GitHubRepo = normalizeGitHubRepo(c.Updates.GitHubRepo)
	if c.Updates.GitHubRepo == "" {
		c.Updates.GitHubRepo = "ctzcs/Wob"
	}

	seen := make(map[string]bool, len(c.Providers))
	for i := range c.Providers {
		p := &c.Providers[i]
		p.ID = strings.TrimSpace(p.ID)
		if p.ID == "" {
			return fmt.Errorf("provider at index %d has empty id", i)
		}
		if seen[p.ID] {
			return fmt.Errorf("duplicate provider id %q", p.ID)
		}
		seen[p.ID] = true
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			p.Name = p.ID
		}
		p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		p.Model = strings.TrimSpace(p.Model)
		if p.TimeoutSec <= 0 {
			p.TimeoutSec = 45
		}
		if p.Temperature < 0 {
			p.Temperature = 0
		}
		if p.Temperature > 2 {
			p.Temperature = 2
		}
		switch p.Protocol {
		case ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropic, ProtocolGemini, ProtocolOllama, ProtocolOpenCode, ProtocolOpenCodeGo, ProtocolCustomHTTP:
		default:
			return fmt.Errorf("provider %q has unsupported protocol %q", p.Name, p.Protocol)
		}
		if p.Protocol == ProtocolCustomHTTP && p.CustomHTTP == nil {
			p.CustomHTTP = &CustomHTTPConfig{
				Method:       "POST",
				BodyTemplate: `{"model":{{json_model}},"messages":[{"role":"system","content":{{json_system}}},{"role":"user","content":{{json_prompt}}}]}`,
				ResponsePath: "choices.0.message.content",
			}
		}
	}
	return nil
}

// EnabledProviders returns the ordered slice of enabled providers.
func (c AppConfig) EnabledProviders() []Provider {
	out := make([]Provider, 0, len(c.Providers))
	for _, p := range c.Providers {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out
}

func normalizeGitHubRepo(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://github.com/")
	s = strings.TrimPrefix(s, "http://github.com/")
	s = strings.TrimPrefix(s, "github.com/")
	s = strings.TrimSuffix(s, ".git")
	s = strings.Trim(s, "/")
	return s
}
