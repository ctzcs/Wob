package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"wob/internal/config"
)

// Aggregator routes translation requests across multiple AI protocols and providers.
type Aggregator struct {
	adapters map[config.Protocol]Adapter
}

// NewAggregator constructs an Aggregator with all built-in protocol adapters registered.
func NewAggregator() *Aggregator {
	return &Aggregator{
		adapters: map[config.Protocol]Adapter{
			config.ProtocolOpenAIChat:      OpenAIChatAdapter{},
			config.ProtocolOpenAIResponses: OpenAIResponsesAdapter{},
			config.ProtocolAnthropic:       AnthropicAdapter{},
			config.ProtocolGemini:          GeminiAdapter{},
			config.ProtocolOllama:          OllamaAdapter{},
			config.ProtocolOpenCode:        OpenCodeAdapter{},
			config.ProtocolOpenCodeGo:      OpenCodeGoAdapter{},
			config.ProtocolCustomHTTP:      CustomHTTPAdapter{},
		},
	}
}

// AdapterFor returns the protocol adapter for a given protocol.
func (a *Aggregator) AdapterFor(proto config.Protocol) (Adapter, error) {
	adp, ok := a.adapters[proto]
	if !ok {
		return nil, fmt.Errorf("unsupported protocol %q", proto)
	}
	return adp, nil
}

// Translate executes translation across selected providers according to req.AggregationMode,
// streaming StreamEvents to emit and returning final per-provider summaries.
func (a *Aggregator) Translate(
	ctx context.Context,
	providers []config.Provider,
	req TranslateRequest,
	emit func(StreamEvent),
) ([]ProviderResult, PromptBundle, error) {
	prompt := BuildPrompt(req)
	if prompt.OriginalText == "" {
		return nil, prompt, errors.New("empty translation text")
	}

	targets := selectProviders(providers, req.ProviderIDs)
	if len(targets) == 0 {
		return nil, prompt, errors.New("没有已启用的 AI 提供商，请先在设置中启用并填写 API Key")
	}

	mode := req.AggregationMode
	if mode == "" {
		mode = config.AggregationParallel
	}
	if len(req.ProviderIDs) == 1 {
		mode = config.AggregationParallel
	}

	if mode == config.AggregationFallback {
		return a.runFallback(ctx, targets, req.SessionID, prompt, emit), prompt, nil
	}
	return a.runParallel(ctx, targets, req.SessionID, prompt, emit), prompt, nil
}

func (a *Aggregator) runParallel(
	ctx context.Context,
	targets []config.Provider,
	sessionID string,
	prompt PromptBundle,
	emit func(StreamEvent),
) []ProviderResult {
	results := make([]ProviderResult, len(targets))
	var wg sync.WaitGroup
	var emitMu sync.Mutex
	safeEmit := func(ev StreamEvent) {
		if emit == nil {
			return
		}
		emitMu.Lock()
		emit(ev)
		emitMu.Unlock()
	}

	for i, p := range targets {
		wg.Add(1)
		go func(idx int, prov config.Provider) {
			defer wg.Done()
			results[idx] = a.runOne(ctx, prov, sessionID, prompt, safeEmit)
		}(i, p)
	}
	wg.Wait()
	return results
}

func (a *Aggregator) runFallback(
	ctx context.Context,
	targets []config.Provider,
	sessionID string,
	prompt PromptBundle,
	emit func(StreamEvent),
) []ProviderResult {
	results := make([]ProviderResult, 0, len(targets))
	for i, prov := range targets {
		if ctx.Err() != nil {
			break
		}
		res := a.runOne(ctx, prov, sessionID, prompt, emit)
		results = append(results, res)
		if res.Error == "" {
			return results
		}
		if i+1 < len(targets) && emit != nil {
			next := targets[i+1]
			emit(StreamEvent{
				SessionID:          sessionID,
				ProviderID:         prov.ID,
				ProviderName:       prov.Name,
				Protocol:           prov.Protocol,
				Model:              prov.Model,
				Kind:               EventFallback,
				Error:              fmt.Sprintf("%s 失败，自动切换至 %s", prov.Name, next.Name),
				EffectiveTarget:    prompt.EffectiveTarget,
				DetectedSourceLang: prompt.DetectedSourceLang,
			})
		}
	}
	return results
}

func (a *Aggregator) runOne(
	ctx context.Context,
	p config.Provider,
	sessionID string,
	prompt PromptBundle,
	emit func(StreamEvent),
) ProviderResult {
	start := time.Now()
	res := ProviderResult{
		ProviderID:   p.ID,
		ProviderName: p.Name,
		Protocol:     p.Protocol,
		Model:        p.Model,
	}

	if emit != nil {
		emit(StreamEvent{
			SessionID:          sessionID,
			ProviderID:         p.ID,
			ProviderName:       p.Name,
			Protocol:           p.Protocol,
			Model:              p.Model,
			Kind:               EventStart,
			EffectiveTarget:    prompt.EffectiveTarget,
			DetectedSourceLang: prompt.DetectedSourceLang,
		})
	}

	if err := validateProviderForCall(p); err != nil {
		res.Error = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		if emit != nil {
			emit(StreamEvent{
				SessionID:          sessionID,
				ProviderID:         p.ID,
				ProviderName:       p.Name,
				Protocol:           p.Protocol,
				Model:              p.Model,
				Kind:               EventError,
				Error:              res.Error,
				LatencyMs:          res.LatencyMs,
				EffectiveTarget:    prompt.EffectiveTarget,
				DetectedSourceLang: prompt.DetectedSourceLang,
			})
		}
		return res
	}

	adp, err := a.AdapterFor(p.Protocol)
	if err != nil {
		res.Error = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		if emit != nil {
			emit(StreamEvent{
				SessionID:    sessionID,
				ProviderID:   p.ID,
				ProviderName: p.Name,
				Protocol:     p.Protocol,
				Model:        p.Model,
				Kind:         EventError,
				Error:        res.Error,
				LatencyMs:    res.LatencyMs,
			})
		}
		return res
	}

	var contentBuf strings.Builder
	var reasoningBuf strings.Builder

	err = adp.StreamTranslate(ctx, p, prompt, StreamCallback{
		OnDelta: func(delta string) {
			contentBuf.WriteString(delta)
			if emit != nil {
				emit(StreamEvent{
					SessionID:          sessionID,
					ProviderID:         p.ID,
					ProviderName:       p.Name,
					Protocol:           p.Protocol,
					Model:              p.Model,
					Kind:               EventDelta,
					Delta:              delta,
					EffectiveTarget:    prompt.EffectiveTarget,
					DetectedSourceLang: prompt.DetectedSourceLang,
				})
			}
		},
		OnReasoning: func(reasoning string) {
			reasoningBuf.WriteString(reasoning)
			if emit != nil {
				emit(StreamEvent{
					SessionID:          sessionID,
					ProviderID:         p.ID,
					ProviderName:       p.Name,
					Protocol:           p.Protocol,
					Model:              p.Model,
					Kind:               EventReasoning,
					Reasoning:          reasoning,
					EffectiveTarget:    prompt.EffectiveTarget,
					DetectedSourceLang: prompt.DetectedSourceLang,
				})
			}
		},
	})

	res.Content = contentBuf.String()
	res.Reasoning = reasoningBuf.String()
	res.LatencyMs = time.Since(start).Milliseconds()

	if err != nil {
		if errors.Is(err, context.Canceled) {
			res.Error = "已取消"
		} else {
			res.Error = err.Error()
		}
		if emit != nil {
			emit(StreamEvent{
				SessionID:          sessionID,
				ProviderID:         p.ID,
				ProviderName:       p.Name,
				Protocol:           p.Protocol,
				Model:              p.Model,
				Kind:               EventError,
				Error:              res.Error,
				LatencyMs:          res.LatencyMs,
				EffectiveTarget:    prompt.EffectiveTarget,
				DetectedSourceLang: prompt.DetectedSourceLang,
			})
		}
		return res
	}

	if emit != nil {
		emit(StreamEvent{
			SessionID:          sessionID,
			ProviderID:         p.ID,
			ProviderName:       p.Name,
			Protocol:           p.Protocol,
			Model:              p.Model,
			Kind:               EventDone,
			LatencyMs:          res.LatencyMs,
			EffectiveTarget:    prompt.EffectiveTarget,
			DetectedSourceLang: prompt.DetectedSourceLang,
		})
	}
	return res
}

// TestProvider runs a lightweight translation call to verify endpoint, auth, and model.
func (a *Aggregator) TestProvider(ctx context.Context, p config.Provider) TestResult {
	start := time.Now()
	if err := validateProviderForCall(p); err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	adp, err := a.AdapterFor(p.Protocol)
	if err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	prompt := BuildPrompt(TranslateRequest{
		Text:           "Hello",
		SourceLang:     "en",
		TargetLang:     "zh-CN",
		EnableWordMode: false,
	})
	var buf strings.Builder
	err = adp.StreamTranslate(ctx, p, prompt, StreamCallback{
		OnDelta: func(text string) {
			buf.WriteString(text)
		},
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return TestResult{OK: false, LatencyMs: latency, Error: err.Error()}
	}
	return TestResult{
		OK:        true,
		LatencyMs: latency,
		Reply:     strings.TrimSpace(buf.String()),
	}
}

// FetchModels queries available models for providers whose protocol supports listing models.
func (a *Aggregator) FetchModels(ctx context.Context, p config.Provider) ([]string, error) {
	adp, err := a.AdapterFor(p.Protocol)
	if err != nil {
		return nil, err
	}
	fetcher, ok := adp.(ModelFetcher)
	if !ok {
		return nil, fmt.Errorf("协议 %s 暂不支持自动拉取模型列表，请手动填写模型名称", p.Protocol)
	}
	return fetcher.ListModels(ctx, p)
}

func validateProviderForCall(p config.Provider) error {
	if strings.TrimSpace(p.BaseURL) == "" && p.Protocol != config.ProtocolOpenAIChat && p.Protocol != config.ProtocolOpenAIResponses && p.Protocol != config.ProtocolAnthropic && p.Protocol != config.ProtocolGemini && p.Protocol != config.ProtocolOllama && p.Protocol != config.ProtocolOpenCode && p.Protocol != config.ProtocolOpenCodeGo {
		return fmt.Errorf("%s 缺少 Base URL", p.Name)
	}
	if strings.TrimSpace(p.Model) == "" && p.Protocol != config.ProtocolCustomHTTP && p.Protocol != config.ProtocolOpenCode {
		return fmt.Errorf("%s 缺少模型名称", p.Name)
	}
	switch p.Protocol {
	case config.ProtocolOpenAIChat, config.ProtocolOpenAIResponses, config.ProtocolAnthropic, config.ProtocolGemini, config.ProtocolOpenCodeGo:
		if strings.TrimSpace(p.APIKey) == "" && !isLocalURL(p.BaseURL) {
			return fmt.Errorf("%s 未配置 API Key", p.Name)
		}
	}
	return nil
}

func isLocalURL(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(low, "http://127.0.0.1") ||
		strings.HasPrefix(low, "http://localhost") ||
		strings.HasPrefix(low, "http://[::1]")
}

func selectProviders(all []config.Provider, filterIDs []string) []config.Provider {
	if len(filterIDs) > 0 {
		wanted := make(map[string]bool, len(filterIDs))
		for _, id := range filterIDs {
			wanted[id] = true
		}
		out := make([]config.Provider, 0, len(filterIDs))
		for _, p := range all {
			if wanted[p.ID] {
				out = append(out, p)
			}
		}
		return out
	}
	out := make([]config.Provider, 0, len(all))
	for _, p := range all {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out
}
