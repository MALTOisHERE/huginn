package deepseek

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testProvider(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &Provider{
		apiKey:  "test-key",
		model:   DefaultModel,
		baseURL: server.URL,
		http:    server.Client(),
	}
}

func TestCompleteReturnsTextAndUsage(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization header = %q, want Bearer test-key", got)
		}
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		if body.Model != DefaultModel {
			t.Errorf("model = %q, want %q", body.Model, DefaultModel)
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" {
			t.Fatalf("unexpected messages: %+v", body.Messages)
		}
		// Thinking must not be explicitly disabled: no "thinking" or
		// "reasoning_effort" field should be sent.
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "thinking") || strings.Contains(string(raw), "reasoning_effort") {
			t.Errorf("request body unexpectedly mentions thinking controls: %s", raw)
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "TITLE: Test\n\nBody text."}, "finish_reason": "stop"}],
			"usage": {"prompt_tokens": 100, "completion_tokens": 50}
		}`))
	})

	resp, err := p.Complete(context.Background(), "system prompt", "user prompt")
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if resp.Text != "TITLE: Test\n\nBody text." {
		t.Errorf("Text = %q", resp.Text)
	}
	if resp.InputTokens != 100 || resp.OutputTokens != 50 {
		t.Errorf("usage = %d/%d, want 100/50", resp.InputTokens, resp.OutputTokens)
	}
}

func TestCompleteErrorsOnNonOKStatus(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error": "rate limited"}`))
	})

	_, err := p.Complete(context.Background(), "s", "u")
	if err == nil {
		t.Fatal("expected an error for a 429 response")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("error = %v, want it to mention status 429", err)
	}
}

func TestCompleteErrorsOnEmptyText(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"choices": [{"message": {"content": "", "reasoning_content": "long chain of thought"}, "finish_reason": "max_tokens"}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 16384}
		}`))
	})

	_, err := p.Complete(context.Background(), "s", "u")
	if err == nil {
		t.Fatal("expected an error when the model returns no text content")
	}
	if !strings.Contains(err.Error(), "max_tokens") {
		t.Errorf("error = %v, want it to mention the finish_reason", err)
	}
}

func TestCompleteErrorsOnLengthFinishReasonEvenWithNonEmptyContent(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"choices": [{"message": {"content": "## Breaches\n\nTA393 phishing campaign used spoofed brands and a nati"}, "finish_reason": "length"}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 32768}
		}`))
	})

	_, err := p.Complete(context.Background(), "s", "u")
	if err == nil {
		t.Fatal("expected an error when finish_reason is length, even though content is non-empty")
	}
	if !strings.Contains(err.Error(), "length") {
		t.Errorf("error = %v, want it to mention the finish_reason", err)
	}
	if !strings.Contains(err.Error(), "truncated") {
		t.Errorf("error = %v, want it to say the response was truncated", err)
	}
}
