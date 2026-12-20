// Command huginn runs the weekly pipeline: fetch sources, dedupe, draft and
// revise the digest, and write it as a Hugo page bundle into a checked-out
// copy of the blog repo. It never touches git or GitHub itself; the CI
// workflow handles the branch, commit, push and pull request once this
// binary has written (or not written) a file.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MALTOisHERE/huginn/internal/blogadmin"
	"github.com/MALTOisHERE/huginn/internal/dedupe"
	"github.com/MALTOisHERE/huginn/internal/digest"
	"github.com/MALTOisHERE/huginn/internal/fetch"
	"github.com/MALTOisHERE/huginn/internal/imagegen"
	"github.com/MALTOisHERE/huginn/internal/ledger"
	"github.com/MALTOisHERE/huginn/internal/llm"
	"github.com/MALTOisHERE/huginn/internal/llm/deepseek"
	"github.com/MALTOisHERE/huginn/internal/publish"
)

const (
	maxCVEsToModel     = 20
	maxArticlesToModel = 25
	ledgerMaxAge       = 45 * 24 * time.Hour
)

func main() {
	feedsPath := flag.String("feeds", "feeds.yaml", "path to feeds.yaml")
	blogPath := flag.String("blog-path", "./blog", "path to the checked-out blog repo")
	ledgerPath := flag.String("ledger", "data/seen.json", "path to the published-stories ledger")
	summaryPath := flag.String("summary", os.Getenv("GITHUB_STEP_SUMMARY"), "path to write a run summary to (Markdown); empty disables it")
	adminLogPath := flag.String("admin-actions-log", "admin-actions.txt", "path to write a log of any admin actions taken; only written if at least one action ran")
	dryRun := flag.Bool("dry-run", false, "skip fetching and the LLM calls entirely; write a fixed placeholder post so the git/PR plumbing can be tested for free")
	flag.Parse()

	if err := run(*feedsPath, *blogPath, *ledgerPath, *summaryPath, *adminLogPath, *dryRun); err != nil {
		slog.Error("run failed", "err", err)
		os.Exit(1)
	}
}

func run(feedsPath, blogPath, ledgerPath, summaryPath, adminLogPath string, dryRun bool) error {
	sum := &summary{}
	defer sum.flush(summaryPath)

	now := time.Now().UTC()

	if dryRun {
		slog.Info("dry run: skipping fetch and LLM calls, writing a placeholder post to test git/PR plumbing")
		sum.weekStart, sum.weekEnd = now, now
		post := publish.BuildDryRunPost(now)
		if err := writePost(blogPath, post); err != nil {
			return err
		}
		sum.postPath = post.RelPath
		slog.Info("wrote dry-run placeholder post", "path", filepath.Join(blogPath, post.RelPath))
		return nil // deliberately does not touch the ledger: this content never happened
	}

	cfg, err := fetch.LoadConfig(feedsPath)
	if err != nil {
		return err
	}

	weekStart := now.AddDate(0, 0, -cfg.WindowDays)
	sum.weekStart, sum.weekEnd = weekStart, now

	seenEntries, err := ledger.Load(ledgerPath)
	if err != nil {
		return err
	}
	seen := ledger.Set(seenEntries)

	items, err := fetch.FetchWindow(cfg, now)
	if err != nil {
		return err
	}
	deduped := dedupe.Dedupe(items)
	fresh := ledger.FilterUnseen(deduped, seen)
	sum.fetched, sum.afterDedupe = len(items), len(deduped)
	slog.Info("fetched, deduped and filtered against ledger", "fetched", len(items), "deduped", len(deduped), "fresh", len(fresh))

	if countSubstantive(fresh) < cfg.MinSubstantiveItems && cfg.NVD.Enabled {
		slog.Info("week looks thin, widening NVD search")
		sum.widened = true
		widened, err := fetch.WidenNVD(cfg, now)
		if err != nil {
			slog.Warn("widen NVD failed", "err", err)
		} else {
			deduped = dedupe.Dedupe(append(deduped, widened...))
			fresh = ledger.FilterUnseen(deduped, seen)
		}
	}

	substantive := countSubstantive(fresh)
	sum.substantive = substantive
	slog.Info("final item count", "substantive", substantive, "fresh_total", len(fresh))
	if substantive == 0 {
		slog.Info("nothing new and substantive this week, skipping PR")
		return nil
	}

	selected := dedupe.Select(fresh, maxCVEsToModel, maxArticlesToModel)
	sum.selected = len(selected)
	slog.Info("selected for digest", "count", len(selected))

	apiKey := os.Getenv("DEEPSEEK_API_KEY")
	if apiKey == "" {
		return fmt.Errorf("DEEPSEEK_API_KEY is not set")
	}
	provider := deepseek.New(apiKey)
	ctx := context.Background()
	result, err := digest.Generate(ctx, provider, selected, weekStart, now)
	if err != nil {
		return err
	}
	sum.inputTokens, sum.outputTokens = result.InputTokens, result.OutputTokens

	aiImage := generateCoverImage(ctx, result.Title)
	sum.usedAIImage = len(aiImage) > 0
	content := publish.Content{Title: result.Title, Description: result.Description, Body: result.Body, Image: aiImage}
	post, err := (publish.BlogRenderer{}).Render(content, weekStart, now, now)
	if err != nil {
		return err
	}
	if err := writePost(blogPath, post); err != nil {
		return err
	}
	sum.postPath = post.RelPath
	slog.Info("wrote post", "path", filepath.Join(blogPath, post.RelPath), "slug", post.Slug)

	if os.Getenv("ADMIN_ACTIONS_ENABLED") == "true" {
		runAdminActions(ctx, provider, blogPath, adminLogPath, result, sum)
	}

	updatedLedger := ledger.Record(seenEntries, selected, now, ledgerMaxAge)
	if err := ledger.Save(ledgerPath, updatedLedger); err != nil {
		return err
	}
	slog.Info("updated ledger", "path", ledgerPath, "entries", len(updatedLedger))

	return nil
}

// writePost writes a post's Markdown and, if it generated one, its cover
// image into the checked-out blog repo.
func writePost(blogPath string, post publish.Post) error {
	outPath := filepath.Join(blogPath, post.RelPath)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, []byte(post.Content), 0o644); err != nil {
		return err
	}
	if post.Image != nil {
		imgPath := filepath.Join(blogPath, post.ImageRelPath)
		if err := os.WriteFile(imgPath, post.Image, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// coverImageTimeout bounds how long the AI cover-image call is allowed to
// take: FLUX schnell is a few-second model, so this is generous, not tight.
const coverImageTimeout = 30 * time.Second

// generateCoverImage asks fal.ai for an AI cover image and returns its PNG
// bytes, or nil if FAL_KEY isn't set or the call fails for any reason. A
// failed or skipped AI image is not worth failing the run over: the caller
// falls back to the free, deterministic banner, same as a code-drawn-banner
// failure always has.
func generateCoverImage(ctx context.Context, title string) []byte {
	apiKey := os.Getenv("FAL_KEY")
	if apiKey == "" {
		slog.Info("FAL_KEY not set, skipping AI cover image, falling back to the code-drawn banner")
		return nil
	}
	genCtx, cancel := context.WithTimeout(ctx, coverImageTimeout)
	defer cancel()

	client := imagegen.NewFalClient(apiKey)
	img, err := client.Generate(genCtx, imagegen.CoverPrompt(title))
	if err != nil {
		slog.Warn("AI cover image generation failed, falling back to the code-drawn banner", "err", err)
		return nil
	}
	return img
}

// adminActionsTimeout bounds the propose-and-execute admin pass.
const adminActionsTimeout = 60 * time.Second

// maxWeekSummaryRunes caps how much of the week's digest goes into the
// admin-propose prompt: enough for the model to judge whether anything
// structural is warranted, not the whole body verbatim every week.
const maxWeekSummaryRunes = 4000

// runAdminActions is a fail-soft housekeeping pass: it proposes, validates,
// and executes blog admin actions (see internal/blogadmin), logging
// whatever it did (or rejected) to adminLogPath so the PR body can show a
// human reviewer exactly what happened before they merge. Any failure here
// is logged and otherwise ignored: the digest post itself already
// succeeded by the time this runs, and admin housekeeping is never worth
// failing the run over.
func runAdminActions(ctx context.Context, provider llm.Provider, blogPath, adminLogPath string, result digest.Result, sum *summary) {
	adminCtx, cancel := context.WithTimeout(ctx, adminActionsTimeout)
	defer cancel()

	state, err := blogadmin.ScanBlog(blogPath)
	if err != nil {
		slog.Warn("admin actions: scanning blog state failed, skipping", "err", err)
		return
	}

	weekSummary := truncateRunes(
		fmt.Sprintf("TITLE: %s\nDESCRIPTION: %s\n\n%s", result.Title, result.Description, result.Body),
		maxWeekSummaryRunes,
	)
	actions, resp, err := blogadmin.ProposeActions(adminCtx, provider, state, weekSummary)
	if err != nil {
		slog.Warn("admin actions: propose call failed, skipping", "err", err)
		return
	}
	sum.inputTokens += resp.InputTokens
	sum.outputTokens += resp.OutputTokens

	var logLines []string
	for _, action := range actions {
		if err := blogadmin.Validate(action, state); err != nil {
			slog.Warn("admin actions: rejected a proposed action", "type", action.Type, "err", err)
			logLines = append(logLines, fmt.Sprintf("- REJECTED %s: %v", action.Type, err))
			continue
		}
		msg, err := blogadmin.Execute(blogPath, action)
		if err != nil {
			slog.Warn("admin actions: execute failed", "type", action.Type, "err", err)
			logLines = append(logLines, fmt.Sprintf("- FAILED %s: %v", action.Type, err))
			continue
		}
		slog.Info("admin action applied", "type", action.Type, "result", msg)
		logLines = append(logLines, "- "+msg)
	}

	sum.adminActions = logLines
	if len(logLines) == 0 || adminLogPath == "" {
		return
	}
	content := "Admin actions this run:\n" + strings.Join(logLines, "\n") + "\n"
	if err := os.WriteFile(adminLogPath, []byte(content), 0o644); err != nil {
		slog.Warn("could not write admin actions log", "err", err)
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func coverImageSource(usedAIImage bool) string {
	if usedAIImage {
		return "AI-generated"
	}
	return "code-drawn fallback"
}

func countSubstantive(items []fetch.Item) int {
	count := 0
	for _, item := range items {
		if item.IsSubstantive() {
			count++
		}
	}
	return count
}

// deepseek-v4-pro pricing (cache-miss input, peak rate: the worst case,
// since peak/off-peak depends on when the cron happens to run), used only
// for a rough per-run cost estimate in the summary so spend against the
// $5/month ceiling can be eyeballed from the Actions run page instead of
// calculated by hand. https://api-docs.deepseek.com/quick_start/pricing
const (
	dollarsPerMTokInput  = 1.32
	dollarsPerMTokOutput = 3.96
	// dollarsPerAIImage is fal.ai's FLUX.1 [schnell] rate: $0.003 per
	// megapixel, rounded up; a 16:9 cover at this size is one megapixel.
	// https://fal.ai/pricing
	dollarsPerAIImage = 0.003
)

// summary accumulates the numbers worth showing on the Actions run page
// instead of making someone read through the full log.
type summary struct {
	weekStart, weekEnd        time.Time
	fetched, afterDedupe      int
	widened                   bool
	substantive, selected     int
	postPath                  string
	inputTokens, outputTokens int64
	usedAIImage               bool
	adminActions              []string
}

func (s *summary) flush(path string) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		slog.Warn("could not write run summary", "err", err)
		return
	}
	defer f.Close()

	fmt.Fprintf(f, "### Huginn run: %s to %s\n\n", s.weekStart.Format("2006-01-02"), s.weekEnd.Format("2006-01-02"))
	fmt.Fprintf(f, "- Fetched: %d, after dedupe: %d\n", s.fetched, s.afterDedupe)
	if s.widened {
		fmt.Fprintf(f, "- Week looked thin: widened the NVD search\n")
	}
	fmt.Fprintf(f, "- Substantive and not already published: %d\n", s.substantive)
	if s.postPath != "" {
		fmt.Fprintf(f, "- Selected for the digest: %d\n", s.selected)
		fmt.Fprintf(f, "- Wrote `%s`, see the PR step below for the link\n", s.postPath)
		cost := float64(s.inputTokens)/1e6*dollarsPerMTokInput + float64(s.outputTokens)/1e6*dollarsPerMTokOutput
		if s.usedAIImage {
			cost += dollarsPerAIImage
		}
		fmt.Fprintf(f, "- LLM usage this run: %d input tokens, %d output tokens, cover image: %s, about $%.4f (budget ceiling: $5/month)\n",
			s.inputTokens, s.outputTokens, coverImageSource(s.usedAIImage), cost)
		if len(s.adminActions) > 0 {
			fmt.Fprintf(f, "- Admin actions taken this run:\n")
			for _, line := range s.adminActions {
				fmt.Fprintf(f, "  %s\n", line)
			}
		}
	} else {
		fmt.Fprintf(f, "- Nothing new and substantive this week, no post written, no PR opened\n")
	}
}
