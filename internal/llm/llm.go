// Package llm defines the one capability internal/digest needs from a
// language model: a single text completion given a system and user prompt.
// Keeping the interface this narrow means swapping providers (DeepSeek
// today, anything else later) is a new implementation of this interface,
// not a change to the draft/revise pipeline or its prompts.
package llm

import "context"

// Provider serves one completion call.
type Provider interface {
	// Complete sends system and user as the system and user messages and
	// returns the model's text response plus token usage for cost tracking.
	Complete(ctx context.Context, system, user string) (Response, error)
}

// Response is one completion call's result.
type Response struct {
	Text         string
	InputTokens  int64
	OutputTokens int64
}
