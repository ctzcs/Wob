package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"wob/internal/config"
)

// CustomHTTPAdapter supports arbitrary third-party or private HTTP/JSON/SSE endpoints.
type CustomHTTPAdapter struct{}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func renderTemplate(tmpl string, p config.Provider, prompt PromptBundle) string {
	replacer := strings.NewReplacer(
		"{{json_model}}", jsonQuote(p.Model),
		"{{json_system}}", jsonQuote(prompt.System),
		"{{json_prompt}}", jsonQuote(prompt.User),
		"{{json_text}}", jsonQuote(prompt.OriginalText),
		"{{json_sourceLang}}", jsonQuote(prompt.SourceLang),
		"{{json_targetLang}}", jsonQuote(prompt.EffectiveTarget),
		"{{model}}", p.Model,
		"{{system}}", prompt.System,
		"{{prompt}}", prompt.User,
		"{{text}}", prompt.OriginalText,
		"{{sourceLang}}", prompt.SourceLang,
		"{{targetLang}}", prompt.EffectiveTarget,
		"{{apiKey}}", p.APIKey,
	)
	return replacer.Replace(tmpl)
}

func (CustomHTTPAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	cfg := p.CustomHTTP
	if cfg == nil {
		return fmt.Errorf("custom_http provider %q missing customHttp configuration", p.Name)
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodPost
	}
	endpoint := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if path := strings.TrimSpace(cfg.Path); path != "" {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		endpoint += path
	}
	endpoint = renderTemplate(endpoint, p, prompt)

	var bodyReader io.Reader
	if cfg.BodyTemplate != "" {
		rendered := renderTemplate(cfg.BodyTemplate, p, prompt)
		bodyReader = strings.NewReader(rendered)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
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

	if cfg.Stream {
		deltaPath := cfg.StreamDeltaPath
		if deltaPath == "" {
			deltaPath = cfg.ResponsePath
		}
		return readSSE(resp.Body, func(_ string, data string) error {
			if data == "[DONE]" {
				return nil
			}
			var obj any
			if err := json.Unmarshal([]byte(data), &obj); err != nil {
				return nil
			}
			if text, ok := extractJSONPath(obj, deltaPath); ok && text != "" && cb.OnDelta != nil {
				cb.OnDelta(text)
			}
			return nil
		})
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if cfg.ResponsePath == "" {
		if cb.OnDelta != nil {
			cb.OnDelta(strings.TrimSpace(string(raw)))
		}
		return nil
	}
	var obj any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return fmt.Errorf("invalid JSON response: %w", err)
	}
	text, ok := extractJSONPath(obj, cfg.ResponsePath)
	if !ok {
		return fmt.Errorf("response path %q not found in JSON", cfg.ResponsePath)
	}
	if cb.OnDelta != nil {
		cb.OnDelta(text)
	}
	return nil
}

// extractJSONPath walks a dot-separated path such as "choices.0.message.content" in decoded JSON.
func extractJSONPath(root any, path string) (string, bool) {
	cur := root
	for _, seg := range strings.Split(path, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			next, exists := node[seg]
			if !exists {
				return "", false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return "", false
			}
			cur = node[idx]
		default:
			return "", false
		}
	}
	switch v := cur.(type) {
	case string:
		return v, true
	case nil:
		return "", false
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}
