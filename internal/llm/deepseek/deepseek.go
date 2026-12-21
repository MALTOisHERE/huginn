// Package deepseek implements llm.Provider against DeepSeek's
// OpenAI-compatible Messages endpoint (https://api-docs.deepseek.com), using
// plain net/http: there is no official Go SDK, and the request shape is a
// handful of JSON fields, not enough to justify a dependency.
package deepseek

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/MALTOisHERE/huginn/internal/llm"
)

const (
	// DefaultModel is deepseek-v4-pro: the model requested for this project.
	// deepseek-flash is cheaper and available as a drop-in if cost ever
	// needs to come down further; nothing here is model-specific.
	DefaultModel   = "deepseek-v4-pro"
	defaultBaseURL = "https://api.deepseek.com"

	// defaultMaxTokens caps total generated tokens (reasoning plus visible
	// output) per call. DeepSeek's own unset default is already 64K in
	// thinking mode, so this exists only as a safety ceiling, not to save
	// cost: capping it below what a dense week's draft or revise pass
	// actually needs is what silently truncated a real digest post once
	// (the model got cut off mid-item and left a note about it in the
	// published body instead of failing loudly). Thinking is left on
	// deliberately (the "thinking" field is simply omitted from the
	// request, which is DeepSeek's documented default) rather than
	// disabled, per instruction.
	defaultMaxTokens = 32768

	requestTimeout = 120 * time.Second
)

// Provider calls DeepSeek's chat completions endpoint.
type Provider struct {
	apiKey  string
	model   string
	baseURL string
	http    *http.Client
}

// New builds a Provider for DefaultModel against DeepSeek's real API.
func New(apiKey string) *Provider {
	return &Provider{
		apiKey:  apiKey,
		model:   DefaultModel,
		baseURL: defaultBaseURL,
		http:    &http.Client{Timeout: requestTimeout},
	}
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model     string    `json:"model"`
	Messages  []message `json:"messages"`
	MaxTokens int       `json:"max_tokens,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
}

// Complete implements llm.Provider.
func (p *Provider) Complete(ctx context.Context, system, user string) (llm.Response, error) {
	reqBody := chatRequest{
		Model:     p.model,
		MaxTokens: defaultMaxTokens,
		Messages: []message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return llm.Response{}, fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return llm.Response{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.http.Do(req)
	if err != nil {
		return llm.Response{}, fmt.Errorf("deepseek request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return llm.Response{}, fmt.Errorf("read deepseek response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return llm.Response{}, fmt.Errorf("deepseek returned status %d: %s", resp.StatusCode, truncate(string(respBody), 500))
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return llm.Response{}, fmt.Errorf("decode deepseek response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return llm.Response{}, fmt.Errorf("deepseek response had no choices: %s", truncate(string(respBody), 500))
	}

	text := strings.TrimSpace(parsed.Choices[0].Message.Content)
	finishReason := parsed.Choices[0].FinishReason
	if text == "" {
		return llm.Response{}, fmt.Errorf(
			"deepseek returned no text content: finish_reason=%q reasoning_content_len=%d",
			finishReason, len(parsed.Choices[0].Message.ReasoningContent),
		)
	}
	// finish_reason "length" (DeepSeek's documented value) or "max_tokens"
	// (seen in practice) both mean the response was cut off by the token
	// cap, not by the model finishing naturally. Partial content here looks
	// like real text, but it can end mid-sentence or mid-link, and the
	// model sometimes appends a note about the cutoff rather than silently
	// stopping, either of which is unfit to publish as-is.
	if finishReason == "length" || finishReason == "max_tokens" {
		return llm.Response{}, fmt.Errorf(
			"deepseek response was truncated by the token limit (finish_reason=%q), not using the partial content",
			finishReason,
		)
	}

	return llm.Response{
		Text:         text,
		InputTokens:  parsed.Usage.PromptTokens,
		OutputTokens: parsed.Usage.CompletionTokens,
	}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
