package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wob/internal/config"
)

// OpenCodeAdapter connects to a local or remote `opencode serve` HTTP server
// (default http://127.0.0.1:4096), using /session, /session/{id}/message,
// /event (or /global/event) SSE streaming, and /config/providers model discovery.
type OpenCodeAdapter struct{}

func openCodeBaseURL(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return "http://127.0.0.1:4096"
	}
	return base
}

func applyOpenCodeAuth(req *http.Request, p config.Provider) {
	key := strings.TrimSpace(p.APIKey)
	if key != "" {
		cred := key
		if !strings.Contains(cred, ":") {
			cred = "opencode:" + cred
		}
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(cred)))
	}
	applyCustomHeaders(req, p)
}

func parseOpenCodeModel(model string) (providerID, modelID string, ok bool) {
	m := strings.TrimSpace(model)
	if m == "" {
		return "", "", false
	}
	if idx := strings.IndexByte(m, '/'); idx > 0 && idx < len(m)-1 {
		return strings.TrimSpace(m[:idx]), strings.TrimSpace(m[idx+1:]), true
	}
	return "", m, false
}

func (OpenCodeAdapter) StreamTranslate(ctx context.Context, p config.Provider, prompt PromptBundle, cb StreamCallback) error {
	base := openCodeBaseURL(p.BaseURL)
	client := newHTTPClient(p.TimeoutSec)

	// 1. Create an ephemeral translation session.
	sessionID, err := createOpenCodeSession(ctx, client, base, p)
	if err != nil {
		return err
	}
	defer deleteOpenCodeSession(base, sessionID, p)

	// 2. Subscribe to SSE stream before sending the message so no early deltas are missed.
	sseCtx, cancelSSE := context.WithCancel(ctx)
	defer cancelSSE()

	var emittedText atomic.Bool
	var emittedReasoning atomic.Bool
	sseReady := make(chan struct{})
	var sseWG sync.WaitGroup
	sseWG.Add(1)
	go func() {
		defer sseWG.Done()
		streamOpenCodeEvents(sseCtx, base, sessionID, p, cb, sseReady, &emittedText, &emittedReasoning)
	}()

	// Wait briefly for SSE connection to establish (non-fatal if SSE is unavailable).
	select {
	case <-sseReady:
	case <-time.After(350 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}

	// 3. Send prompt message to the session.
	payload := map[string]any{
		"system": prompt.System,
		"parts": []map[string]any{
			{
				"type": "text",
				"text": prompt.User,
			},
		},
	}
	if provID, modID, ok := parseOpenCodeModel(p.Model); ok {
		payload["model"] = map[string]string{
			"providerID": provID,
			"modelID":    modID,
		}
	}
	for k, v := range p.ExtraBody {
		payload[k] = v
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/session/"+sessionID+"/message", bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	applyOpenCodeAuth(req, p)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	// Give SSE a brief moment to flush final buffered frames, then stop it.
	time.Sleep(40 * time.Millisecond)
	cancelSSE()
	sseWG.Wait()

	// 4. Parse final synchronous response as fallback if SSE emitted no text.
	var msgResp struct {
		Parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"parts"`
		Info *struct {
			Error *struct {
				Message string `json:"message"`
				Data    *struct {
					Message string `json:"message"`
				} `json:"data"`
			} `json:"error"`
		} `json:"info"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&msgResp); err == nil {
		if msgResp.Info != nil && msgResp.Info.Error != nil {
			if msgResp.Info.Error.Data != nil && msgResp.Info.Error.Data.Message != "" {
				return fmt.Errorf("opencode error: %s", msgResp.Info.Error.Data.Message)
			}
			if msgResp.Info.Error.Message != "" {
				return fmt.Errorf("opencode error: %s", msgResp.Info.Error.Message)
			}
		}
		if !emittedReasoning.Load() && cb.OnReasoning != nil {
			var rb strings.Builder
			for _, part := range msgResp.Parts {
				if part.Type == "reasoning" && part.Text != "" {
					rb.WriteString(part.Text)
				}
			}
			if rb.Len() > 0 {
				cb.OnReasoning(rb.String())
			}
		}
		if !emittedText.Load() && cb.OnDelta != nil {
			var tb strings.Builder
			for _, part := range msgResp.Parts {
				if part.Type == "text" && part.Text != "" {
					tb.WriteString(part.Text)
				}
			}
			if tb.Len() > 0 {
				cb.OnDelta(tb.String())
			}
		}
	}
	return nil
}

func createOpenCodeSession(ctx context.Context, client *http.Client, base string, p config.Provider) (string, error) {
	body := []byte(`{"title":"Wob Translate"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/session", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	applyOpenCodeAuth(req, p)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接 OpenCode Server (%s) 失败: %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return "", fmt.Errorf("解析 OpenCode session 响应失败: %w", err)
	}
	if strings.TrimSpace(created.ID) == "" {
		return "", fmt.Errorf("OpenCode Server 返回空 session id")
	}
	return created.ID, nil
}

func deleteOpenCodeSession(base, sessionID string, p config.Provider) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, base+"/session/"+sessionID, nil)
	if err != nil {
		return
	}
	applyOpenCodeAuth(req, p)
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

func streamOpenCodeEvents(
	ctx context.Context,
	base, sessionID string,
	p config.Provider,
	cb StreamCallback,
	ready chan struct{},
	emittedText *atomic.Bool,
	emittedReasoning *atomic.Bool,
) {
	client := &http.Client{}
	paths := []string{"/event", "/global/event"}

	var resp *http.Response
	for _, path := range paths {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "text/event-stream")
		applyOpenCodeAuth(req, p)
		r, err := client.Do(req)
		if err != nil {
			continue
		}
		if r.StatusCode >= 200 && r.StatusCode < 300 {
			resp = r
			break
		}
		r.Body.Close()
	}

	close(ready)
	if resp == nil {
		return
	}
	defer resp.Body.Close()

	// Track cumulative text per partID so older OpenCode servers that emit full text on
	// message.part.updated still stream incremental diffs cleanly.
	seenPartLen := make(map[string]int)
	partKinds := make(map[string]string)

	_ = readSSE(resp.Body, func(_ string, data string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(data), &raw); err != nil {
			return nil
		}
		// Unwrap `/global/event` envelope: {"directory":"...", "payload": { ... }}
		ev := raw
		if payload, ok := raw["payload"].(map[string]any); ok {
			ev = payload
		}

		evType, _ := ev["type"].(string)
		props, _ := ev["properties"].(map[string]any)
		if props == nil {
			props = ev
		}

		switch evType {
		case "message.part.delta":
			sid, _ := props["sessionID"].(string)
			if sid != "" && sid != sessionID {
				return nil
			}
			partID, _ := props["partID"].(string)
			field, _ := props["field"].(string)
			delta, _ := props["delta"].(string)
			if delta == "" {
				return nil
			}
			kind := partKinds[partID]
			if field == "reasoning" || kind == "reasoning" {
				if cb.OnReasoning != nil {
					emittedReasoning.Store(true)
					cb.OnReasoning(delta)
				}
			} else if field == "" || field == "text" {
				if cb.OnDelta != nil {
					emittedText.Store(true)
					cb.OnDelta(delta)
				}
			}
			if partID != "" {
				seenPartLen[partID] += len(delta)
			}

		case "message.part.updated":
			part, _ := props["part"].(map[string]any)
			sid, _ := props["sessionID"].(string)
			if sid == "" && part != nil {
				sid, _ = part["sessionID"].(string)
			}
			if sid != "" && sid != sessionID {
				return nil
			}
			partID, _ := props["partID"].(string)
			partType := ""
			fullText := ""
			if part != nil {
				if id, ok := part["id"].(string); ok && id != "" {
					partID = id
				}
				partType, _ = part["type"].(string)
				fullText, _ = part["text"].(string)
				// Ignore echoed user prompt parts if marked with role=user.
				if role, _ := part["role"].(string); role == "user" {
					return nil
				}
			}
			if partID != "" && partType != "" {
				partKinds[partID] = partType
			}
			if partType != "text" && partType != "reasoning" {
				return nil
			}

			delta, _ := props["delta"].(string)
			if delta == "" && fullText != "" && partID != "" {
				prev := seenPartLen[partID]
				if len(fullText) > prev {
					delta = fullText[prev:]
					seenPartLen[partID] = len(fullText)
				}
			} else if delta != "" && partID != "" {
				seenPartLen[partID] += len(delta)
			}

			if delta == "" {
				return nil
			}
			if partType == "reasoning" {
				if cb.OnReasoning != nil {
					emittedReasoning.Store(true)
					cb.OnReasoning(delta)
				}
			} else if cb.OnDelta != nil {
				emittedText.Store(true)
				cb.OnDelta(delta)
			}
		}
		return nil
	})
}

func (OpenCodeAdapter) ListModels(ctx context.Context, p config.Provider) ([]string, error) {
	base := openCodeBaseURL(p.BaseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/config/providers", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	applyOpenCodeAuth(req, p)

	resp, err := newHTTPClient(15).Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 OpenCode Server (%s) 失败: %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, formatHTTPError(resp.StatusCode, readErrorBody(resp.Body))
	}

	var parsed struct {
		Providers []struct {
			ID     string          `json:"id"`
			Models json.RawMessage `json:"models"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	var models []string
	for _, prov := range parsed.Providers {
		if prov.ID == "" || len(prov.Models) == 0 {
			continue
		}
		// Models may be an object map keyed by modelID or an array of model objects.
		var asMap map[string]json.RawMessage
		if json.Unmarshal(prov.Models, &asMap) == nil && asMap != nil {
			for modelID := range asMap {
				if modelID != "" {
					models = append(models, prov.ID+"/"+modelID)
				}
			}
			continue
		}
		var asSlice []struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(prov.Models, &asSlice) == nil {
			for _, m := range asSlice {
				if m.ID != "" {
					models = append(models, prov.ID+"/"+m.ID)
				}
			}
		}
	}
	sort.Strings(models)
	return models, nil
}
