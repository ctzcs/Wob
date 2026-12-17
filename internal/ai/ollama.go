package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"wob/internal/config"
)

// OllamaAdapter supports Ollama's native /api/chat NDJSON streaming protocol.
type OllamaAdapter struct{}

func ollamaEndpoint(baseURL, path string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:11434"
	}
	base = strings.TrimSuffix(base, "/api/chat")
	base = strings.TrimSuffix(base, "/v1")
	return base + path
}

func (OllamaAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	payload := map[string]any{
		"model":  p.Model,
		"stream": true,
		"messages": []map[string]string{
			{"role": "system", "content": prompt.System},
			{"role": "user", "content": prompt.User},
		},
		"options": map[string]any{
			"temperature": p.Temperature,
		},
	}
	for k, v := range p.ExtraBody {
		payload[k] = v
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaEndpoint(p.BaseURL, "/api/chat"), bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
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

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var chunk struct {
			Message struct {
				Content  string `json:"content"`
				Thinking string `json:"thinking"`
			} `json:"message"`
			Done  bool   `json:"done"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			continue
		}
		if chunk.Error != "" {
			return fmt.Errorf("ollama error: %s", chunk.Error)
		}
		if chunk.Message.Thinking != "" && cb.OnReasoning != nil {
			cb.OnReasoning(chunk.Message.Thinking)
		}
		if chunk.Message.Content != "" && cb.OnDelta != nil {
			cb.OnDelta(chunk.Message.Content)
		}
		if chunk.Done {
			return nil
		}
	}
	return scanner.Err()
}

func (OllamaAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ollamaEndpoint(p.BaseURL, "/api/tags"), nil)
	if err != nil {
		return nil, err
	}
	applyCustomHeaders(req, p)

	resp, err := newHTTPClient(15).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Name != "" {
			models = append(models, m.Name)
		}
	}
	sort.Strings(models)
	return models, nil
}
