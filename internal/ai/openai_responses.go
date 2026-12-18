package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"wob/internal/config"
)

// OpenAIResponsesAdapter supports OpenAI's /v1/responses streaming API.
type OpenAIResponsesAdapter struct{}

func openAIResponsesEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "https://api.openai.com/v1/responses"
	}
	if strings.HasSuffix(base, "/responses") {
		return base
	}
	if strings.HasSuffix(base, "/v1") || strings.Contains(base, "/v1/") {
		return base + "/responses"
	}
	return base + "/v1/responses"
}

func (OpenAIResponsesAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	payload := map[string]any{
		"model":        p.Model,
		"instructions": prompt.System,
		"input":        prompt.User,
		"stream":       true,
	}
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

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIResponsesEndpoint(p.BaseURL), bytes.NewReader(bodyBytes))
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

	return readSSE(resp.Body, func(eventType string, data string) error {
		if data == "[DONE]" {
			return nil
		}
		var ev struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
			Response *struct {
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		kind := ev.Type
		if kind == "" {
			kind = eventType
		}
		switch kind {
		case "response.output_text.delta":
			if ev.Delta != "" && cb.OnDelta != nil {
				cb.OnDelta(ev.Delta)
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if ev.Delta != "" && cb.OnReasoning != nil {
				cb.OnReasoning(ev.Delta)
			}
		case "error":
			if ev.Error != nil && ev.Error.Message != "" {
				return fmt.Errorf("api error: %s", ev.Error.Message)
			}
		case "response.failed":
			if ev.Response != nil && ev.Response.Error != nil && ev.Response.Error.Message != "" {
				return fmt.Errorf("response failed: %s", ev.Response.Error.Message)
			}
			return fmt.Errorf("response failed")
		}
		return nil
	})
}

func (OpenAIResponsesAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	return OpenAIChatAdapter{}.ListModels(ctx, p)
}
