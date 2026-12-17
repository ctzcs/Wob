package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wob/internal/config"
)

func TestBuildPromptSmartRouting(t *testing.T) {
	p1 := BuildPrompt(TranslateRequest{
		Text:            "hello world",
		SourceLang:      "auto",
		TargetLang:      "zh-CN",
		SecondaryTarget: "en",
		EnableWordMode:  true,
	})
	if p1.EffectiveTarget != "zh-CN" {
		t.Fatalf("expected zh-CN, got %s", p1.EffectiveTarget)
	}
	if !p1.IsWordMode {
		t.Fatalf("expected word mode for short 2-word phrase")
	}

	p2 := BuildPrompt(TranslateRequest{
		Text:            "你好，这是一个划词翻译测试句子。",
		SourceLang:      "auto",
		TargetLang:      "zh-CN",
		SecondaryTarget: "en",
		EnableWordMode:  true,
	})
	if p2.EffectiveTarget != "en" {
		t.Fatalf("expected smart flip to en for Chinese input, got %s", p2.EffectiveTarget)
	}
	if p2.IsWordMode {
		t.Fatalf("expected sentence mode for Chinese sentence")
	}
}

func TestAllProtocolsStreaming(t *testing.T) {
	// 1. OpenAI Chat + DeepSeek reasoning_content
	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/chat/completions") {
			t.Errorf("unexpected openai path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("missing bearer auth")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think...\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"世界\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer openaiSrv.Close()

	// 2. OpenAI Responses
	responsesSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/responses") {
			t.Errorf("unexpected responses path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"你好\"}\n\n")
		fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"，响应\"}\n\n")
	}))
	defer responsesSrv.Close()

	// 3. Anthropic Messages
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ant-key" {
			t.Errorf("missing x-api-key")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"plan\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"克劳德翻译\"}}\n\n")
	}))
	defer anthropicSrv.Close()

	// 4. Google Gemini
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "gem-key" {
			t.Errorf("missing x-goog-api-key")
		}
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			t.Errorf("unexpected gemini path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"thought\",\"thought\":true}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"双子座翻译\"}]}}]}\n\n")
	}))
	defer geminiSrv.Close()

	// 5. Ollama Native NDJSON
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("unexpected ollama path: %s", r.URL.Path)
		}
		fmt.Fprint(w, "{\"message\":{\"thinking\":\"local\"},\"done\":false}\n")
		fmt.Fprint(w, "{\"message\":{\"content\":\"本地翻译\"},\"done\":true}\n")
	}))
	defer ollamaSrv.Close()

	// 6. Custom HTTP JSON
	customSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"result":"自定义翻译"}}`)
	}))
	defer customSrv.Close()

	providers := []config.Provider{
		{ID: "p1", Name: "DeepSeek", Protocol: config.ProtocolOpenAIChat, Enabled: true, BaseURL: openaiSrv.URL, APIKey: "sk-test", Model: "deepseek-reasoner"},
		{ID: "p2", Name: "Responses", Protocol: config.ProtocolOpenAIResponses, Enabled: true, BaseURL: responsesSrv.URL, APIKey: "sk-test", Model: "gpt-4.1-mini"},
		{ID: "p3", Name: "Claude", Protocol: config.ProtocolAnthropic, Enabled: true, BaseURL: anthropicSrv.URL, APIKey: "ant-key", Model: "claude-sonnet-4"},
		{ID: "p4", Name: "Gemini", Protocol: config.ProtocolGemini, Enabled: true, BaseURL: geminiSrv.URL, APIKey: "gem-key", Model: "gemini-2.5-flash"},
		{ID: "p5", Name: "Ollama", Protocol: config.ProtocolOllama, Enabled: true, BaseURL: ollamaSrv.URL, Model: "qwen2.5:7b"},
		{
			ID: "p6", Name: "Custom", Protocol: config.ProtocolCustomHTTP, Enabled: true, BaseURL: customSrv.URL,
			CustomHTTP: &config.CustomHTTPConfig{
				Method:       "POST",
				BodyTemplate: `{"q":{{json_text}}}`,
				ResponsePath: "data.result",
			},
		},
	}

	agg := NewAggregator()
	results, _, err := agg.Translate(context.Background(), providers, TranslateRequest{
		SessionID:       "sess-1",
		Text:            "Hello world",
		SourceLang:      "en",
		TargetLang:      "zh-CN",
		AggregationMode: config.AggregationParallel,
	}, nil)
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(results) != 6 {
		t.Fatalf("expected 6 results, got %d", len(results))
	}

	expected := map[string]struct {
		content   string
		reasoning string
	}{
		"p1": {"你好世界", "think..."},
		"p2": {"你好，响应", ""},
		"p3": {"克劳德翻译", "plan"},
		"p4": {"双子座翻译", "thought"},
		"p5": {"本地翻译", "local"},
		"p6": {"自定义翻译", ""},
	}
	for _, r := range results {
		if r.Error != "" {
			t.Fatalf("provider %s failed: %s", r.ProviderID, r.Error)
		}
		want := expected[r.ProviderID]
		if r.Content != want.content || r.Reasoning != want.reasoning {
			t.Fatalf("provider %s got (%q, %q), want (%q, %q)", r.ProviderID, r.Content, r.Reasoning, want.content, want.reasoning)
		}
	}
}

func TestFallbackAggregation(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer failSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"备用成功\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer okSrv.Close()

	providers := []config.Provider{
		{ID: "primary", Name: "Primary", Protocol: config.ProtocolOpenAIChat, Enabled: true, BaseURL: failSrv.URL, APIKey: "k1", Model: "m1"},
		{ID: "backup", Name: "Backup", Protocol: config.ProtocolOpenAIChat, Enabled: true, BaseURL: okSrv.URL, APIKey: "k2", Model: "m2"},
	}

	var fallbackSeen bool
	agg := NewAggregator()
	results, _, err := agg.Translate(context.Background(), providers, TranslateRequest{
		SessionID:       "sess-fb",
		Text:            "Fallback test",
		SourceLang:      "en",
		TargetLang:      "zh-CN",
		AggregationMode: config.AggregationFallback,
	}, func(ev StreamEvent) {
		if ev.Kind == EventFallback {
			fallbackSeen = true
		}
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !fallbackSeen {
		t.Fatalf("expected EventFallback to be emitted")
	}
	if len(results) != 2 || results[0].Error == "" || results[1].Content != "备用成功" {
		t.Fatalf("unexpected fallback results: %+v", results)
	}
}
