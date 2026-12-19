// Command huginn runs the weekly pipeline: fetch sources, dedupe, draft and
// revise the digest, and write it as a Hugo page bundle into a checked-out
// copy of the blog repo. It never touches git or GitHub itself; the CI
// workflow handles the branch, commit, push and pull request once this
// binary has written (or not written) a file.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/MALTOisHERE/huginn/internal/dedupe"
	"github.com/MALTOisHERE/huginn/internal/digest"
	"github.com/MALTOisHERE/huginn/internal/fetch"
	"github.com/MALTOisHERE/huginn/internal/publish"
)

const (
	maxCVEsToModel     = 20
	maxArticlesToModel = 25
)

func main() {
	feedsPath := flag.String("feeds", "feeds.yaml", "path to feeds.yaml")
	blogPath := flag.String("blog-path", "./blog", "path to the checked-out blog repo")
	flag.Parse()

	if err := run(*feedsPath, *blogPath); err != nil {
		slog.Error("run failed", "err", err)
		os.Exit(1)
	}
}

func run(feedsPath, blogPath string) error {
	cfg, err := fetch.LoadConfig(feedsPath)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	weekStart := now.AddDate(0, 0, -cfg.WindowDays)

	items, err := fetch.FetchWindow(cfg, now)
	if err != nil {
		return err
	}
	deduped := dedupe.Dedupe(items)
	slog.Info("fetched and deduped", "total", len(deduped))

	if countSubstantive(deduped) < cfg.MinSubstantiveItems && cfg.NVD.Enabled {
		slog.Info("week looks thin, widening NVD search")
		widened, err := fetch.WidenNVD(cfg, now)
		if err != nil {
			slog.Warn("widen NVD failed", "err", err)
		} else {
			deduped = dedupe.Dedupe(append(deduped, widened...))
		}
	}

	substantive := countSubstantive(deduped)
	slog.Info("final item count", "substantive", substantive, "total", len(deduped))
	if substantive == 0 {
		slog.Info("nothing substantive this week, skipping PR")
		return nil
	}

	selected := dedupe.Select(deduped, maxCVEsToModel, maxArticlesToModel)
	slog.Info("selected for digest", "count", len(selected))

	client := anthropic.NewClient()
	ctx := context.Background()
	body, err := digest.Generate(ctx, client, selected, weekStart, now)
	if err != nil {
		return err
	}

	post := publish.BuildPost(weekStart, now, now, body)
	outPath := filepath.Join(blogPath, post.RelPath)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, []byte(post.Content), 0o644); err != nil {
		return err
	}
	slog.Info("wrote post", "path", outPath, "slug", post.Slug)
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
