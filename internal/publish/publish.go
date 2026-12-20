// Package publish formats the digest body into a Hugo page bundle matching
// blog.malto.icu's existing post convention. It only builds file content and
// a target path; committing and opening the PR happens in the CI workflow,
// which already holds the credentials for the separate blog repo.
package publish

import (
	"fmt"
	"strings"
	"time"
)

const (
	Author      = "Mohamed AIT OUAARAB"
	Category    = "Security News"
	Description = "This week's CVEs, breaches, and security research, summarized for practitioners."
)

var Tags = []string{"cybersecurity", "weekly-digest", "news"}

// Post is a ready-to-write Hugo page bundle.
type Post struct {
	Slug    string
	RelPath string // e.g. content/post/security-digest-2025-12-15/index.md
	Content string // full file content, frontmatter plus body
}

func formatWeekRange(weekStart, weekEnd time.Time) string {
	if weekStart.Month() == weekEnd.Month() {
		return fmt.Sprintf("%s %d-%d, %d", weekStart.Format("Jan"), weekStart.Day(), weekEnd.Day(), weekEnd.Year())
	}
	return fmt.Sprintf("%s %d - %s %d, %d", weekStart.Format("Jan"), weekStart.Day(), weekEnd.Format("Jan"), weekEnd.Day(), weekEnd.Year())
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// BuildPost assembles the frontmatter and body for a weekly digest covering
// [weekStart, weekEnd], publishing at publishTime. title is the natural,
// content-driven headline the digest step generated; if it's empty (the
// model didn't follow the expected format), a deterministic fallback title
// is used so the post still has something sensible instead of failing.
func BuildPost(weekStart, weekEnd, publishTime time.Time, title, body string) Post {
	slug := fmt.Sprintf("security-digest-%s", weekStart.Format("2006-01-02"))
	if title == "" {
		title = fmt.Sprintf("Security Digest: Week of %s", formatWeekRange(weekStart, weekEnd))
	}
	return buildPage(slug, title, publishTime, false, body)
}

// BuildDryRunPost builds a throwaway page bundle for testing the git/PR
// plumbing without any fetching or LLM calls. draft: true so that even if
// it were accidentally merged, Hugo would never render it on the live site.
func BuildDryRunPost(now time.Time) Post {
	slug := fmt.Sprintf("huginn-dry-run-%s", now.Format("2006-01-02-150405"))
	title := "Huginn dry run (do not merge)"
	body := "This is a placeholder post from a huginn dry run: it tests the git " +
		"commit, push and pull request steps without calling the LLM or spending " +
		"anything. Close this PR instead of merging it."
	return buildPage(slug, title, now, true, body)
}

func buildPage(slug, title string, publishTime time.Time, draft bool, body string) Post {
	var fm strings.Builder
	fm.WriteString("---\n\n")
	fmt.Fprintf(&fm, "title: %q\n", title)
	fmt.Fprintf(&fm, "date: %s\n", publishTime.Format(time.RFC3339))
	fmt.Fprintf(&fm, "draft: %t\n", draft)
	fmt.Fprintf(&fm, "author: %q\n", Author)
	fmt.Fprintf(&fm, "categories: %s\n", quoteList([]string{Category}))
	fmt.Fprintf(&fm, "tags: %s\n", quoteList(Tags))
	fmt.Fprintf(&fm, "description: %q\n", Description)
	fm.WriteString("\n---\n\n")
	// No "# title" heading here: the theme already renders the title from
	// frontmatter. Adding one duplicated it, visibly, right at the top of
	// every post.
	fm.WriteString(strings.TrimSpace(body))
	fm.WriteString("\n")

	return Post{
		Slug:    slug,
		RelPath: fmt.Sprintf("content/post/%s/index.md", slug),
		Content: fm.String(),
	}
}
