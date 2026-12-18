package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"wob/internal/config"
)

// OpenCodeGoAdapter talks to OpenCode Go (`https://opencode.ai/inference/go/v1` / `/zen/go/v1`)
// and OpenCode Zen (`https://opencode.ai/zen/v1`), automatically resolving each model's
// native wire protocol (chat-completions, responses, messages, generate-content), exact
// per-protocol base_url, and temperature capability from the gateway's `/models` catalog.
type OpenCodeGoAdapter struct{}

type openCodeGoAPIRoute struct {
	BaseURL string `json:"base_url"`
}

type openCodeGoModelMeta struct {
	ID             string                        `json:"id"`
	Type           string                        `json:"type"`
	RecommendedAPI string                        `json:"recommended_api"`
	API            map[string]openCodeGoAPIRoute `json:"api"`
	Capabilities   *struct {
		Temperature *bool `json:"temperature"`
	} `json:"capabilities"`
}

type openCodeGoCatalogCacheEntry struct {
	fetchedAt time.Time
	models    map[string]openCodeGoModelMeta
	chatIDs   []string
}

var (
	openCodeGoCacheMu sync.RWMutex
	openCodeGoCache   = make(map[string]openCodeGoCatalogCacheEntry)
)

const openCodeGoCacheTTL = 10 * time.Minute

func openCodeGoModelsURL(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://opencode.ai/inference/go/v1/models"
	}
	if strings.HasSuffix(base, "/models") {
		return base
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") {
		return base + "/models"
	}
	return base + "/v1/models"
}

func normalizeOpenCodeGoModelID(raw string) string {
	m := strings.TrimSpace(raw)
	for _, prefix := range []string{"opencode-go/", "opencode/"} {
		if strings.HasPrefix(m, prefix) {
			return strings.TrimPrefix(m, prefix)
		}
	}
	return m
}

func fetchOpenCodeGoCatalog(ctx context.Context, p config.Provider, forceRefresh bool) (openCodeGoCatalogCacheEntry, error) {
	modelsURL := openCodeGoModelsURL(p.BaseURL)

	if !forceRefresh {
		openCodeGoCacheMu.RLock()
		entry, ok := openCodeGoCache[modelsURL]
		openCodeGoCacheMu.RUnlock()
		if ok && time.Since(entry.fetchedAt) < openCodeGoCacheTTL {
			return entry, nil
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return openCodeGoCatalogCacheEntry{}, err
	}
	req.Header.Set("Accept", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	applyCustomHeaders(req, p)

	resp, err := newHTTPClient(15).Do(req)
	if err != nil {
		return openCodeGoCatalogCacheEntry{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return openCodeGoCatalogCacheEntry{}, formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	var parsed struct {
		Data []openCodeGoModelMeta `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return openCodeGoCatalogCacheEntry{}, err
	}

	byID := make(map[string]openCodeGoModelMeta, len(parsed.Data))
	chatIDs := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID == "" {
			continue
		}
		byID[m.ID] = m
		// Only list chat/translation-capable models (skip embedding & decision models).
		if m.Type == "" || m.Type == "chat" {
			chatIDs = append(chatIDs, m.ID)
		}
	}
	sort.Strings(chatIDs)

	entry := openCodeGoCatalogCacheEntry{
		fetchedAt: time.Now(),
		models:    byID,
		chatIDs:   chatIDs,
	}
	openCodeGoCacheMu.Lock()
	openCodeGoCache[modelsURL] = entry
	openCodeGoCacheMu.Unlock()
	return entry, nil
}

func selectOpenCodeGoRoute(meta *openCodeGoModelMeta, modelID, fallbackBase string) (adapter Adapter, baseURL string, omitTemp bool) {
	if meta != nil {
		if meta.Capabilities != nil && meta.Capabilities.Temperature != nil && !*meta.Capabilities.Temperature {
			omitTemp = true
		}

		// Try recommended_api first if it's one of our supported streaming adapters.
		candidates := make([]string, 0, 5)
		if meta.RecommendedAPI != "" {
			candidates = append(candidates, meta.RecommendedAPI)
		}
		candidates = append(candidates, "chat-completions", "responses", "messages", "generate-content")

		for _, kind := range candidates {
			route, exists := meta.API[kind]
			if !exists {
				continue
			}
			targetBase := strings.TrimRight(strings.TrimSpace(route.BaseURL), "/")
			if targetBase == "" {
				targetBase = fallbackBase
			}
			switch kind {
			case "chat-completions":
				return OpenAIChatAdapter{}, targetBase, omitTemp
			case "responses":
				return OpenAIResponsesAdapter{}, targetBase, omitTemp
			case "messages":
				return AnthropicAdapter{}, targetBase, omitTemp
			case "generate-content":
				return GeminiAdapter{}, targetBase, omitTemp
			}
		}
	}

	// Fallback heuristic when /models catalog is unreachable or model is custom/unlisted.
	low := strings.ToLower(modelID)
	switch {
	case strings.HasPrefix(low, "claude-") || strings.HasPrefix(low, "qwen"):
		return AnthropicAdapter{}, fallbackBase, omitTemp
	case strings.HasPrefix(low, "gpt-") || strings.HasPrefix(low, "grok-"):
		return OpenAIResponsesAdapter{}, fallbackBase, omitTemp
	case strings.HasPrefix(low, "gemini-"):
		return GeminiAdapter{}, fallbackBase, omitTemp
	default:
		return OpenAIChatAdapter{}, fallbackBase, omitTemp
	}
}

func (OpenCodeGoAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	modelID := normalizeOpenCodeGoModelID(p.Model)
	if modelID == "" {
		return fmt.Errorf("%s 缺少模型名称", p.Name)
	}

	fallbackBase := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if fallbackBase == "" {
		fallbackBase = "https://opencode.ai/inference/go/v1"
	}

	var meta *openCodeGoModelMeta
	if entry, err := fetchOpenCodeGoCatalog(ctx, p, false); err == nil {
		if m, ok := entry.models[modelID]; ok {
			meta = &m
		}
	}

	adp, targetBase, omitTemp := selectOpenCodeGoRoute(meta, modelID, fallbackBase)

	routed := p
	routed.Model = modelID
	routed.BaseURL = targetBase
	if omitTemp {
		routed.Temperature = -1
	}

	// Attach x-opencode-session header for prompt-cache friendliness without mutating caller map.
	headers := make(map[string]string, len(p.CustomHeaders)+1)
	headers["x-opencode-session"] = "wob-translator"
	for k, v := range p.CustomHeaders {
		headers[k] = v
	}
	routed.CustomHeaders = headers

	return adp.StreamTranslate(ctx, routed, prompt, cb)
}

func (OpenCodeGoAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	entry, err := fetchOpenCodeGoCatalog(ctx, p, true)
	if err != nil {
		return nil, err
	}
	return append([]string(nil), entry.chatIDs...), nil
}
