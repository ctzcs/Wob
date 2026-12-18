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

// OpenAIChatAdapter supports OpenAI Chat Completions and all compatible APIs
// (DeepSeek, OpenRouter, SiliconFlow, Qwen, Moonshot, Groq, Ollama /v1, OneAPI, etc.).
type OpenAIChatAdapter struct{}

func openAIChatEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://api.openai.com/v1/chat/completions"
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") || strings.HasSuffix(base, "/compatible-mode/v1") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

func openAIModelsEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://api.openai.com/v1/models"
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return strings.TrimSuffix(base, "/chat/completions") + "/models"
	}
	if strings.HasSuffix(base, "/responses") {
		return strings.TrimSuffix(base, "/responses") + "/models"
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") {
		return base + "/models"
	}
	return base + "/v1/models"
}

func (OpenAIChatAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	payload := map[string]any{
		"model": p.Model,
		"messages": []map[string]string{
			{"role": "system", "content": prompt.System},
			{"role": "user", "content": prompt.User},
		},
		"stream": true,
	}
	// Some reasoning models (like o1/o3/o4) or models with capabilities.temperature=false
	// reject temperature; omit when Temperature < 0 or model is an OpenAI o-series reasoning model.
	if p.Temperature >= 0 && !isOpenAIReasoningModel(p.Model) {
		payload["temperature"] = p.Temperature
	}
	for k, v := range p.ExtraBody {
		payload[k] = v
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIChatEndpoint(p.BaseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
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

	// Fallback if an OpenAI-compatible proxy returns plain JSON instead of SSE.
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		var nonStream struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&nonStream); err != nil {
			return err
		}
		if nonStream.Error != nil && nonStream.Error.Message != "" {
			return fmt.Errorf("api error: %s", nonStream.Error.Message)
		}
		if len(nonStream.Choices) > 0 {
			if nonStream.Choices[0].Message.ReasoningContent != "" && cb.OnReasoning != nil {
				cb.OnReasoning(nonStream.Choices[0].Message.ReasoningContent)
			}
			if nonStream.Choices[0].Message.Content != "" && cb.OnDelta != nil {
				cb.OnDelta(nonStream.Choices[0].Message.Content)
			}
		}
		return nil
	}

	return readSSE(resp.Body, func(_ string, data string) error {
		if data == "[DONE]" {
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return fmt.Errorf("api error: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) == 0 {
			return nil
		}
		d := chunk.Choices[0].Delta
		if r := d.ReasoningContent; r != "" && cb.OnReasoning != nil {
			cb.OnReasoning(r)
		} else if d.Reasoning != "" && cb.OnReasoning != nil {
			cb.OnReasoning(d.Reasoning)
		}
		if d.Content != "" && cb.OnDelta != nil {
			cb.OnDelta(d.Content)
		}
		return nil
	})
}

func (OpenAIChatAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, openAIModelsEndpoint(p.BaseURL), nil)
	if err != nil {
		return nil, err
	}
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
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

func isOpenAIReasoningModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4")
}
