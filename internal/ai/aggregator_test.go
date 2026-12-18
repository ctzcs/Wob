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

func TestOpenCodeAdapterStreamingAndModels(t *testing.T) {
	var deletedSession bool
	sseConnected := make(chan struct{}, 1)
	sendSSE := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic b3BlbmNvZGU6c2VjcmV0" {
			t.Errorf("unexpected basic auth header: %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/config/providers":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"providers":[{"id":"anthropic","models":{"claude-sonnet-4-5":{}}},{"id":"deepseek","models":[{"id":"deepseek-chat"}]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"ses_123"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/event":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			flusher.Flush()
			select {
			case sseConnected <- struct{}{}:
			default:
			}
			<-sendSSE
			fmt.Fprint(w, "data: {\"type\":\"message.part.updated\",\"properties\":{\"part\":{\"id\":\"p_r\",\"sessionID\":\"ses_123\",\"type\":\"reasoning\",\"text\":\"思考中\"}}}\n\n")
			flusher.Flush()
			fmt.Fprint(w, "data: {\"type\":\"message.part.delta\",\"properties\":{\"sessionID\":\"ses_123\",\"partID\":\"p_t\",\"field\":\"text\",\"delta\":\"你好，\"}}\n\n")
			flusher.Flush()
			fmt.Fprint(w, "data: {\"type\":\"message.part.delta\",\"properties\":{\"sessionID\":\"ses_123\",\"partID\":\"p_t\",\"field\":\"text\",\"delta\":\"OpenCode\"}}\n\n")
			flusher.Flush()
			<-r.Context().Done()
		case r.Method == http.MethodPost && r.URL.Path == "/session/ses_123/message":
			<-sseConnected
			sendSSE <- struct{}{}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"parts":[{"type":"text","text":"你好，OpenCode"}]}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/session/ses_123":
			deletedSession = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prov := config.Provider{
		ID:       "oc-1",
		Name:     "OpenCode Server",
		Protocol: config.ProtocolOpenCode,
		Enabled:  true,
		BaseURL:  srv.URL,
		APIKey:   "secret",
		Model:    "deepseek/deepseek-chat",
	}

	agg := NewAggregator()
	models, err := agg.FetchModels(context.Background(), prov)
	if err != nil {
		t.Fatalf("FetchModels failed: %v", err)
	}
	if len(models) != 2 || models[0] != "anthropic/claude-sonnet-4-5" || models[1] != "deepseek/deepseek-chat" {
		t.Fatalf("unexpected models: %v", models)
	}

	results, _, err := agg.Translate(context.Background(), []config.Provider{prov}, TranslateRequest{
		SessionID:       "sess-oc",
		Text:            "Hello OpenCode",
		SourceLang:      "en",
		TargetLang:      "zh-CN",
		AggregationMode: config.AggregationParallel,
	}, nil)
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(results) != 1 || results[0].Error != "" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if results[0].Content != "你好，OpenCode" || results[0].Reasoning != "思考中" {
		t.Fatalf("got (%q, %q), want (%q, %q)", results[0].Content, results[0].Reasoning, "你好，OpenCode", "思考中")
	}
	if !deletedSession {
		t.Fatalf("expected ephemeral session to be deleted after translation")
	}
}

func TestOpenCodeAdapterSyncFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			fmt.Fprint(w, `{"id":"ses_sync"}`)
		case r.Method == http.MethodGet && (r.URL.Path == "/event" || r.URL.Path == "/global/event"):
			http.NotFound(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/session/ses_sync/message":
			fmt.Fprint(w, `{"parts":[{"type":"reasoning","text":"sync-think"},{"type":"text","text":"同步回退译文"}]}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/session/ses_sync":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prov := config.Provider{
		ID:       "oc-sync",
		Name:     "OpenCode Sync",
		Protocol: config.ProtocolOpenCode,
		Enabled:  true,
		BaseURL:  srv.URL,
	}
	agg := NewAggregator()
	results, _, err := agg.Translate(context.Background(), []config.Provider{prov}, TranslateRequest{
		SessionID:  "sess-oc-sync",
		Text:       "Sync fallback",
		SourceLang: "en",
		TargetLang: "zh-CN",
	}, nil)
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(results) != 1 || results[0].Content != "同步回退译文" || results[0].Reasoning != "sync-think" {
		t.Fatalf("unexpected sync fallback result: %+v", results)
	}
}

func TestOpenCodeGoAutoRoutingAndCapabilities(t *testing.T) {
	var srvURL string
	var gotClaudeHadTemp bool
	var gotSessionHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/inference/go/v1/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{
				"data": [
					{
						"id": "deepseek-v4.1-flash",
						"type": "chat",
						"recommended_api": "chat-completions",
						"capabilities": {"temperature": true},
						"api": {"chat-completions": {"base_url": "%s/inference/go/openai/v1"}}
					},
					{
						"id": "gpt-6-luna",
						"type": "chat",
						"recommended_api": "responses",
						"capabilities": {"temperature": true},
						"api": {"responses": {"base_url": "%s/inference/go/openai/v1"}}
					},
					{
						"id": "claude-haiku-5-5",
						"type": "chat",
						"recommended_api": "messages",
						"capabilities": {"temperature": false},
						"api": {"messages": {"base_url": "%s/inference/go/anthropic/v1"}}
					},
					{
						"id": "gemini-4-argon",
						"type": "chat",
						"recommended_api": "interactions",
						"capabilities": {"temperature": false},
						"api": {
							"interactions": {"base_url": "%s/inference/go/google/v1beta"},
							"generate-content": {"base_url": "%s/inference/go/google/v1beta"}
						}
					},
					{
						"id": "text-embedding-3-small",
						"type": "embedding",
						"recommended_api": "embeddings",
						"api": {"embeddings": {"base_url": "%s/inference/go/openai/v1"}}
					}
				]
			}`, srvURL, srvURL, srvURL, srvURL, srvURL, srvURL)

		case r.Method == http.MethodPost && r.URL.Path == "/inference/go/openai/v1/chat/completions":
			gotSessionHeader = r.Header.Get("x-opencode-session")
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"go-chat\"}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")

		case r.Method == http.MethodPost && r.URL.Path == "/inference/go/openai/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"go-resp\"}\n\n")

		case r.Method == http.MethodPost && r.URL.Path == "/inference/go/anthropic/v1/messages":
			body := readErrorBody(r.Body)
			if strings.Contains(body, `"temperature"`) {
				gotClaudeHadTemp = true
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"go-claude\"}}\n\n")

		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/inference/go/google/v1beta/models/gemini-4-argon:streamGenerateContent"):
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"go-gemini\"}]}}]}\n\n")

		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	base := srv.URL + "/inference/go/v1"
	agg := NewAggregator()

	// 1. ListModels should filter out non-chat (embedding) models
	models, err := agg.FetchModels(context.Background(), config.Provider{
		ID:       "go-list",
		Name:     "OpenCode Go",
		Protocol: config.ProtocolOpenCodeGo,
		BaseURL:  base,
		APIKey:   "oc_test",
	})
	if err != nil {
		t.Fatalf("FetchModels failed: %v", err)
	}
	if len(models) != 4 {
		t.Fatalf("expected 4 chat models (embedding filtered out), got %v", models)
	}

	// 2. Parallel translation across all 4 routed protocols (including opencode-go/ prefix stripping)
	providers := []config.Provider{
		{ID: "g1", Name: "Go DeepSeek", Protocol: config.ProtocolOpenCodeGo, Enabled: true, BaseURL: base, APIKey: "oc_test", Model: "opencode-go/deepseek-v4.1-flash", Temperature: 0.2},
		{ID: "g2", Name: "Go GPT", Protocol: config.ProtocolOpenCodeGo, Enabled: true, BaseURL: base, APIKey: "oc_test", Model: "gpt-6-luna", Temperature: 0.2},
		{ID: "g3", Name: "Go Claude", Protocol: config.ProtocolOpenCodeGo, Enabled: true, BaseURL: base, APIKey: "oc_test", Model: "claude-haiku-5-5", Temperature: 0.2},
		{ID: "g4", Name: "Go Gemini", Protocol: config.ProtocolOpenCodeGo, Enabled: true, BaseURL: base, APIKey: "oc_test", Model: "gemini-4-argon", Temperature: 0.2},
	}

	results, _, err := agg.Translate(context.Background(), providers, TranslateRequest{
		SessionID:       "sess-go",
		Text:            "Hello Go",
		SourceLang:      "en",
		TargetLang:      "zh-CN",
		AggregationMode: config.AggregationParallel,
	}, nil)
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	want := map[string]string{
		"g1": "go-chat",
		"g2": "go-resp",
		"g3": "go-claude",
		"g4": "go-gemini",
	}
	for _, r := range results {
		if r.Error != "" {
			t.Fatalf("provider %s error: %s", r.ProviderID, r.Error)
		}
		if r.Content != want[r.ProviderID] {
			t.Fatalf("provider %s got %q, want %q", r.ProviderID, r.Content, want[r.ProviderID])
		}
	}
	if gotClaudeHadTemp {
		t.Fatalf("expected temperature to be omitted for claude-haiku-5-5 (capabilities.temperature=false)")
	}
	if gotSessionHeader == "" {
		t.Fatalf("expected x-opencode-session header to be sent")
	}
}
