// Package digest turns a week's worth of fetched items into the blog post
// body: one draft pass, then one critique-and-revise pass against a strict
// style checklist.
package digest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/MALTOisHERE/huginn/internal/fetch"
)

const (
	model              = anthropic.ModelClaudeSonnet5_5
	maxFullTextPerItem = 3000
	draftMaxTokens     = 8192
	reviseMaxTokens    = 8192
)

// This model defaults to adaptive thinking when the Thinking param is
// omitted, and thinking tokens count against MaxTokens. On a real run that
// burned the entire 4096-token budget on invisible reasoning and returned
// zero text (stop_reason "max_tokens", block_types ["thinking"]). This model
// does not support {"type": "disabled"} (the API rejects it with a 400:
// "To turn thinking off on this model, send... between_tools instead...
// The model does not think before responding"), so between_tools is this
// model's actual "off" switch, not a tool-use-specific mode.
var noThinking = anthropic.ThinkingConfigParamUnion{OfBetweenTools: &betweenToolsThinking}

var betweenToolsThinking = anthropic.NewThinkingConfigBetweenToolsParam()

const systemPromptDraft = `You are writing the weekly security news digest for a personal
cybersecurity blog, read by other security practitioners.

Hard rules:
- Write like a practitioner briefing other practitioners. No hype, no
  clickbait, no phrases like "in today's digital landscape" or "exciting week
  in cybersecurity."
- Every claim must trace to a specific source item you were given. Link to it.
- Be specific: CVE IDs, CVSS scores, affected product versions, exploitation
  status, vendor patch status, named threat actors or campaigns where known.
  Do not generalize when a specific is available in the source material.
- Do not use em-dashes anywhere in the text.
- Organize the post into exactly these three sections, in this order:
  "New CVEs & Patches", "Breaches & Incidents", "Tools, Research & Writeups".
  Skip a section entirely if there is nothing substantive for it, rather than
  padding it.
- Each item gets a short paragraph or tight bullet, not a one-line blurb.
  Prioritize depth on fewer items over shallow coverage of everything.
- Output Markdown. Use "## <section name>" for section headings. Do not
  include a top-level title or any frontmatter, the publisher adds that.
- Write in plain, direct sentences. No filler adjectives.`

const systemPromptRevise = `You are editing a draft of a weekly security news digest before it goes
on a public blog read by security practitioners.

Review the draft against this checklist and rewrite anything that fails it:
1. Vague filler phrases ("in today's threat landscape", "it's important to
   note", "exciting week") must be cut or replaced with a concrete statement.
2. Any claim lacking a specific (CVE ID, CVSS score, affected version,
   vendor, exploitation status) when the source material had one must be
   tightened to include it.
3. No em-dashes anywhere.
4. Tone must read like one practitioner briefing another, not a marketing
   blog or a listicle.
5. Keep the three-section structure and Markdown formatting from the draft.
   Do not add a title or frontmatter.

Output only the corrected Markdown body, nothing else: no preamble, no
explanation of what you changed.`

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func buildItemsBlock(items []fetch.Item) string {
	var b strings.Builder
	for i, item := range items {
		fmt.Fprintf(&b, "### Item %d\n", i+1)
		fmt.Fprintf(&b, "Source: %s\n", item.Source)
		fmt.Fprintf(&b, "Title: %s\n", item.Title)
		fmt.Fprintf(&b, "URL: %s\n", item.URL)
		fmt.Fprintf(&b, "Published: %s\n", item.Published.Format("2006-01-02"))
		if cvss, ok := item.Extra["cvss"]; ok {
			fmt.Fprintf(&b, "CVSS: %v\n", cvss)
		}
		fmt.Fprintf(&b, "Content:\n%s\n\n", truncate(item.FullText, maxFullTextPerItem))
	}
	return b.String()
}

// Generate drafts, then revises, the digest body for the given window.
// Returns Markdown with no frontmatter and no top-level title.
func Generate(ctx context.Context, client anthropic.Client, items []fetch.Item, weekStart, weekEnd time.Time) (string, error) {
	itemsBlock := buildItemsBlock(items)

	draftUser := fmt.Sprintf(
		"Week covered: %s to %s.\n\nSource items:\n\n%s",
		weekStart.Format("2006-01-02"), weekEnd.Format("2006-01-02"), itemsBlock,
	)

	draftResp, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: draftMaxTokens,
		Thinking:  noThinking,
		System:    []anthropic.TextBlockParam{{Text: systemPromptDraft}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(draftUser)),
		},
	})
	if err != nil {
		return "", fmt.Errorf("draft call: %w", err)
	}
	draft := extractText(draftResp)
	if draft == "" {
		return "", fmt.Errorf("draft call returned no text content: %s", diagnose(draftResp))
	}

	reviseResp, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: reviseMaxTokens,
		Thinking:  noThinking,
		System:    []anthropic.TextBlockParam{{Text: systemPromptRevise}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("Draft to review and correct:\n\n" + draft)),
		},
	})
	if err != nil {
		return "", fmt.Errorf("revise call: %w", err)
	}
	final := extractText(reviseResp)
	if final == "" {
		return "", fmt.Errorf("revise call returned no text content: %s", diagnose(reviseResp))
	}

	return final, nil
}

// diagnose explains why a response had no text content: the stop reason
// (refusal, max_tokens, model_context_window_exceeded, ...) and what block
// types actually came back, so a failure says why instead of just that it
// happened.
func diagnose(msg *anthropic.Message) string {
	types := make([]string, len(msg.Content))
	for i, block := range msg.Content {
		types[i] = block.Type
	}
	return fmt.Sprintf("stop_reason=%q input_tokens=%d output_tokens=%d block_types=%v",
		msg.StopReason, msg.Usage.InputTokens, msg.Usage.OutputTokens, types)
}

func extractText(msg *anthropic.Message) string {
	var b strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	return strings.TrimSpace(b.String())
}
