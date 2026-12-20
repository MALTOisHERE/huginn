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
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/MALTOisHERE/huginn/internal/dedupe"
	"github.com/MALTOisHERE/huginn/internal/digest"
	"github.com/MALTOisHERE/huginn/internal/fetch"
	"github.com/MALTOisHERE/huginn/internal/ledger"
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
	dryRun := flag.Bool("dry-run", false, "skip fetching and the LLM calls entirely; write a fixed placeholder post so the git/PR plumbing can be tested for free")
	flag.Parse()

	if err := run(*feedsPath, *blogPath, *ledgerPath, *summaryPath, *dryRun); err != nil {
		slog.Error("run failed", "err", err)
		os.Exit(1)
	}
}

func run(feedsPath, blogPath, ledgerPath, summaryPath string, dryRun bool) error {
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

	client := anthropic.NewClient()
	ctx := context.Background()
	result, err := digest.Generate(ctx, client, selected, weekStart, now)
	if err != nil {
		return err
	}
	sum.inputTokens, sum.outputTokens = result.InputTokens, result.OutputTokens

	post := publish.BuildPost(weekStart, now, now, result.Title, result.Description, result.Body)
	if err := writePost(blogPath, post); err != nil {
		return err
	}
	sum.postPath = post.RelPath
	slog.Info("wrote post", "path", filepath.Join(blogPath, post.RelPath), "slug", post.Slug)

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

func countSubstantive(items []fetch.Item) int {
	count := 0
	for _, item := range items {
		if item.IsSubstantive() {
			count++
		}
	}
	return count
}

// Sonnet 5.5 pricing, used only for a rough per-run cost estimate in the
// summary so spend against the $5/month ceiling can be eyeballed from the
// Actions run page instead of calculated by hand.
// https://platform.claude.com/docs/en/models/sonnet-5-5/overview
const (
	dollarsPerMTokInput  = 2.0
	dollarsPerMTokOutput = 10.0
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
		fmt.Fprintf(f, "- LLM usage this run: %d input tokens, %d output tokens, about $%.4f (budget ceiling: $5/month)\n",
			s.inputTokens, s.outputTokens, cost)
	} else {
		fmt.Fprintf(f, "- Nothing new and substantive this week, no post written, no PR opened\n")
	}
}
