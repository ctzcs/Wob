package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"wob/internal/config"
)

// AnthropicAdapter supports Anthropic Messages API (/v1/messages) and compatible proxies.
type AnthropicAdapter struct{}

func anthropicMessagesEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://api.anthropic.com/v1/messages"
	}
	if strings.HasSuffix(base, "/messages") {
		return base
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") {
		return base + "/messages"
	}
	return base + "/v1/messages"
}

func anthropicModelsEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://api.anthropic.com/v1/models"
	}
	if strings.HasSuffix(base, "/messages") {
		return strings.TrimSuffix(base, "/messages") + "/models"
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") {
		return base + "/models"
	}
	return base + "/v1/models"
}

func (AnthropicAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	payload := map[string]any{
		"model":      p.Model,
		"max_tokens": 4096,
		"system":     prompt.System,
		"stream":     true,
		"messages": []map[string]string{
			{"role": "user", "content": prompt.User},
		},
	}
	if p.Temperature >= 0 {
		payload["temperature"] = p.Temperature
	}
	for k, v := range p.ExtraBody {
		payload[k] = v
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicMessagesEndpoint(p.BaseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("anthropic-version", "2023-06-01")
	if p.APIKey != "" {
		req.Header.Set("x-api-key", p.APIKey)
	}
	applyCustomHeaders(req, p)

	resp, err := newHTTPClient(p.TimeoutSec).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	return readSSE(resp.Body, func(eventType string, data string) error {
		var ev struct {
			Type  string `json:"type"`
			Delta *struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		kind := ev.Type
		if kind == "" {
			kind = eventType
		}
		switch kind {
		case "content_block_delta":
			if ev.Delta == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" && cb.OnDelta != nil {
					cb.OnDelta(ev.Delta.Text)
				}
			case "thinking_delta":
				if ev.Delta.Thinking != "" && cb.OnReasoning != nil {
					cb.OnReasoning(ev.Delta.Thinking)
				}
			}
		case "error":
			if ev.Error != nil && ev.Error.Message != "" {
				return fmt.Errorf("anthropic error: %s", ev.Error.Message)
			}
			return fmt.Errorf("anthropic stream error")
		}
		return nil
	})
}

func (AnthropicAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, anthropicModelsEndpoint(p.BaseURL), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	if p.APIKey != "" {
		req.Header.Set("x-api-key", p.APIKey)
	}
	applyCustomHeaders(req, p)

	resp, err := newHTTPClient(20).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	sort.Strings(models)
	return models, nil
}
