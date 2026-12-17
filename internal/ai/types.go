package ai

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"wob/internal/config"
)

// TranslateRequest describes one user translation request.
type TranslateRequest struct {
	SessionID       string                 `json:"sessionId"`
	Text            string                 `json:"text"`
	SourceLang      string                 `json:"sourceLang"`
	TargetLang      string                 `json:"targetLang"`
	SecondaryTarget string                 `json:"secondaryTarget,omitempty"`
	AggregationMode config.AggregationMode `json:"aggregationMode,omitempty"`
	ProviderIDs     []string               `json:"providerIds,omitempty"` // Optional subset/single-provider retry
	EnableWordMode  bool                   `json:"enableWordMode"`
	SystemPrompt    string                 `json:"systemPrompt,omitempty"`
}

// StreamEventKind describes the lifecycle stage of a provider's translation stream.
type StreamEventKind string

const (
	EventStart     StreamEventKind = "start"
	EventReasoning StreamEventKind = "reasoning"
	EventDelta     StreamEventKind = "delta"
	EventDone      StreamEventKind = "done"
	EventError     StreamEventKind = "error"
	EventFallback  StreamEventKind = "fallback"
)

// StreamEvent is emitted for every incremental update from a provider.
type StreamEvent struct {
	SessionID          string          `json:"sessionId"`
	ProviderID         string          `json:"providerId"`
	ProviderName       string          `json:"providerName"`
	Protocol           config.Protocol `json:"protocol"`
	Model              string          `json:"model"`
	Kind               StreamEventKind `json:"kind"`
	Delta              string          `json:"delta,omitempty"`
	Reasoning          string          `json:"reasoning,omitempty"`
	Error              string          `json:"error,omitempty"`
	LatencyMs          int64           `json:"latencyMs,omitempty"`
	EffectiveTarget    string          `json:"effectiveTarget,omitempty"`
	DetectedSourceLang string          `json:"detectedSourceLang,omitempty"`
}

// ProviderResult is the completed summary of one provider's run (used for history & tests).
type ProviderResult struct {
	ProviderID   string          `json:"providerId"`
	ProviderName string          `json:"providerName"`
	Protocol     config.Protocol `json:"protocol"`
	Model        string          `json:"model"`
	Content      string          `json:"content"`
	Reasoning    string          `json:"reasoning,omitempty"`
	Error        string          `json:"error,omitempty"`
	LatencyMs    int64           `json:"latencyMs"`
}

// TestResult is returned when testing a provider's connectivity and credentials.
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Reply     string `json:"reply,omitempty"`
	Error     string `json:"error,omitempty"`
}

// PromptBundle holds the resolved system and user messages sent to adapters.
type PromptBundle struct {
	System             string
	User               string
	OriginalText       string
	SourceLang         string
	DetectedSourceLang string
	EffectiveTarget    string
	IsWordMode         bool
}

// StreamCallback receives incremental text or reasoning chunks from an adapter.
type StreamCallback struct {
	OnDelta     func(text string)
	OnReasoning func(text string)
}

// Adapter is implemented by each AI wire protocol.
type Adapter interface {
	StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error
}

// ModelFetcher is optionally implemented by adapters that support listing available models.
type ModelFetcher interface {
	ListModels(ctx context.Context, p config.Provider) ([]string, error)
}

// newHTTPClient creates an HTTP client respecting the provider timeout.
func newHTTPClient(timeoutSec int) *http.Client {
	if timeoutSec <= 0 {
		timeoutSec = 45
	}
	return &http.Client{
		Timeout: time.Duration(timeoutSec) * time.Second,
	}
}

// applyCustomHeaders attaches provider-defined headers, replacing {{apiKey}} if present.
func applyCustomHeaders(req *http.Request, p config.Provider) {
	for k, v := range p.CustomHeaders {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		v = strings.ReplaceAll(v, "{{apiKey}}", p.APIKey)
		req.Header.Set(k, v)
	}
}

// readErrorBody reads a bounded snippet of an HTTP error response body.
func readErrorBody(r io.Reader) string {
	b, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// formatHTTPError formats a clean user-facing error from a non-2xx API response.
func formatHTTPError(status int, body string) error {
	if body == "" {
		return fmt.Errorf("HTTP %d", status)
	}
	if len(body) > 300 {
		body = body[:300] + "..."
	}
	return fmt.Errorf("HTTP %d: %s", status, body)
}

// readSSE iterates Server-Sent Events lines from r, calling onData for each `data:` payload.
func readSSE(r io.Reader, onEvent func(eventType, data string) error) error {
	scanner := bufio.NewScanner(r)
	// Support large SSE chunks (up to 4MB).
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var eventType string
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			eventType = ""
			return nil
		}
		payload := strings.Join(dataLines, "\n")
		ev := eventType
		eventType = ""
		dataLines = dataLines[:0]
		return onEvent(ev, payload)
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			d := strings.TrimPrefix(line, "data:")
			if strings.HasPrefix(d, " ") {
				d = d[1:]
			}
			dataLines = append(dataLines, d)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return flush()
}
