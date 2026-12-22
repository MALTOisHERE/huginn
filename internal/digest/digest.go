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
	// draftMaxTokens/reviseMaxTokens: the revise call regenerates the whole
	// post (title, description and full body), not a diff, so a dense week
	// (many CVEs and breach items) needs real headroom. 8192 was tight
	// enough that a real dense-week revise call got cut off mid-item; the
	// model noted the cutoff in the published text instead of failing
	// loudly, because nothing checked StopReason at the time. That gap is
	// fixed below, but raising the ceiling here means it has to trigger far
	// less often in the first place. This only affects cost on weeks that
	// would otherwise have been truncated, not quiet weeks.
	draftMaxTokens  = 16384
	reviseMaxTokens = 16384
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

const (
	titleLinePrefix       = "TITLE: "
	descriptionLinePrefix = "DESCRIPTION: "
)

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
- Within each section, split items into two tiers by actual significance
  (CVSS, confirmed exploitation, scale of impact), not by the order sources
  gave them to you:
  - Headline items (the few that matter most): a dense paragraph with the
    specifics (CVE ID, CVSS, affected versions, patch status), exactly as
    before, immediately followed by a separate sentence starting with
    "**Why it matters:**" giving the practical takeaway or what a reader
    should actually do about it. That sentence is not a restatement of the
    paragraph; it is the one thing a busy practitioner needs if they only
    read that line.
  - Everything else worth a mention but not worth a full paragraph goes in
    a tight bulleted list titled "**Also noted:**" at the end of the
    section, one line per item (name, CVE/score if there is one, a single
    clause), not a paragraph. Most sections should have more "Also noted"
    bullets than headline paragraphs; do not inflate minor items into full
    paragraphs just to fill the section.
- Right after the DESCRIPTION line and before the first "## " heading,
  write a "**This week:**" bullet list of the 2 to 4 single biggest stories
  of the week, one line each (bold lead name plus one clause of outcome,
  no paragraph). This is a scannable summary for a reader deciding whether
  to read on, not a repeat of the deck/description sentence.
- Output Markdown. Use "## <section name>" for section headings. Do not
  include a top-level title heading in the body, the publisher adds one.
- Write in plain, direct sentences. No filler adjectives.
- Never include meta-commentary about your own drafting process, confidence,
  or what you did or didn't review (no "note:", no remarks about a source
  being cut off or incomplete). If a source item is too thin or broken to
  write about properly, leave it out of the post entirely rather than
  explaining why.

Title and description: the first two lines of your output must be exactly:
TITLE: <headline>
DESCRIPTION: <one sentence>
The title is a natural, specific headline for the whole week, like a real
security outlet would write (The Hacker News, Krebs on Security), not a
template like "Weekly Digest: Week of ...". Lead with whatever single story
is the week's biggest one; the rest of the digest covers the others.
Specific, not generic: name the product, the CVE, or the actor, not "major
vulnerability discovered". Under 70 characters where possible.
The description is one sentence (under 160 characters) summarizing the
week's actual content for a social/search preview, specific in the same way,
not a reused boilerplate line.
Neither line uses an em-dash. After both lines, a blank line, then the
"**This week:**" summary bullets, then the body starting with the first
"## " section heading.`

const systemPromptRevise = `You are editing a draft of a weekly security news digest before it goes
on a public blog read by security practitioners.

Review the draft against this checklist and rewrite anything that fails it:
1. Vague filler phrases ("in today's threat landscape", "it's important to
   note", "exciting week") must be cut or replaced with a concrete statement.
2. Any claim lacking a specific (CVE ID, CVSS score, affected version,
   vendor, exploitation status) when the source material had one must be
   tightened to include it.
3. No em-dashes anywhere, including in the title line.
4. Tone must read like one practitioner briefing another, not a marketing
   blog or a listicle.
5. The TITLE and DESCRIPTION lines must be specific and natural, not a
   template. If either is generic ("Weekly Security Roundup") or templated
   ("Digest: Week of ..."), rewrite it to name the week's actual content.
6. Keep the three-section structure and Markdown formatting from the draft.
   Do not add a second, duplicate title heading in the body.
7. Remove any meta-commentary about the drafting process itself (a "note:"
   about a source being cut off, incomplete, or not fully reviewed). Either
   finish the item properly from the source material given, or cut it
   entirely; never leave a remark about it in the published text.
8. There must be a "**This week:**" bullet list (2 to 4 items) right after
   the description and before the first section heading. If it is missing,
   add it. If it has more than 4 items or just restates minor items, cut it
   down to the real headlines.
9. Every headline paragraph (not an "Also noted" bullet) must end with a
   "**Why it matters:**" sentence that is a genuine takeaway, not a rephrase
   of the paragraph above it. If a headline item is missing this sentence,
   add one; if a "Why it matters" sentence is just restating facts already
   in the paragraph, rewrite it to say what to actually do or watch for.
10. Each section should have more "Also noted" bullets than headline
    paragraphs. If every item in a section got full-paragraph treatment,
    demote the less significant ones (lower CVSS, no confirmed exploitation,
    narrower impact) to the "Also noted" bullet list instead.

Output the corrected "TITLE: " line, then the "DESCRIPTION: " line, a blank
line, then the Markdown body. Nothing else: no preamble, no explanation of
what you changed.`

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

// Result is what a digest run produced, plus enough usage data to estimate
// its cost against the project's budget ceiling.
type Result struct {
	// Title and Description are natural, content-driven (the model's own
	// "TITLE: "/"DESCRIPTION: " lines), empty if the model didn't follow the
	// format; the caller falls back to deterministic values rather than
	// failing the run over it.
	Title       string
	Description string
	// Body is Markdown with no frontmatter and no top-level title heading.
	Body string
	// InputTokens and OutputTokens are summed across the draft and revise
	// calls.
	InputTokens  int64
	OutputTokens int64
}

// Generate drafts, then revises, the digest for the given window.
func Generate(ctx context.Context, client anthropic.Client, items []fetch.Item, weekStart, weekEnd time.Time) (Result, error) {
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
		return Result{}, fmt.Errorf("draft call: %w", err)
	}
	draft := extractText(draftResp)
	if draft == "" {
		return Result{}, fmt.Errorf("draft call returned no text content: %s", diagnose(draftResp))
	}
	if draftResp.StopReason == "max_tokens" {
		return Result{}, fmt.Errorf("draft call was truncated by the token limit, not using the partial content: %s", diagnose(draftResp))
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
		return Result{}, fmt.Errorf("revise call: %w", err)
	}
	final := extractText(reviseResp)
	if final == "" {
		return Result{}, fmt.Errorf("revise call returned no text content: %s", diagnose(reviseResp))
	}
	if reviseResp.StopReason == "max_tokens" {
		return Result{}, fmt.Errorf("revise call was truncated by the token limit, not using the partial content: %s", diagnose(reviseResp))
	}

	title, description, body := splitHeaderLines(final)
	return Result{
		Title:        title,
		Description:  description,
		Body:         body,
		InputTokens:  draftResp.Usage.InputTokens + reviseResp.Usage.InputTokens,
		OutputTokens: draftResp.Usage.OutputTokens + reviseResp.Usage.OutputTokens,
	}, nil
}

// splitHeaderLines pulls the "TITLE: " and "DESCRIPTION: " lines off the
// front of the model's output. Either comes back empty if the model didn't
// follow the format, which tells the caller to fall back to a deterministic
// value rather than failing the run.
func splitHeaderLines(text string) (title, description, body string) {
	firstLine, rest, found := strings.Cut(text, "\n")
	if !found || !strings.HasPrefix(firstLine, titleLinePrefix) {
		return "", "", text
	}
	title = cleanHeaderValue(firstLine, titleLinePrefix)
	rest = strings.TrimLeft(rest, "\n")

	secondLine, bodyRest, found := strings.Cut(rest, "\n")
	if !found || !strings.HasPrefix(secondLine, descriptionLinePrefix) {
		return title, "", rest
	}
	description = cleanHeaderValue(secondLine, descriptionLinePrefix)
	return title, description, strings.TrimSpace(bodyRest)
}

func cleanHeaderValue(line, prefix string) string {
	value := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	return strings.Trim(value, `"`)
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
