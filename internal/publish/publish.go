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
// [weekStart, weekEnd], publishing at publishTime.
func BuildPost(weekStart, weekEnd, publishTime time.Time, body string) Post {
	slug := fmt.Sprintf("security-digest-%s", weekStart.Format("2006-01-02"))
	title := fmt.Sprintf("Security Digest: Week of %s", formatWeekRange(weekStart, weekEnd))

	var fm strings.Builder
	fm.WriteString("---\n\n")
	fmt.Fprintf(&fm, "title: %q\n", title)
	fmt.Fprintf(&fm, "date: %s\n", publishTime.Format(time.RFC3339))
	fm.WriteString("draft: false\n")
	fmt.Fprintf(&fm, "author: %q\n", Author)
	fmt.Fprintf(&fm, "categories: %s\n", quoteList([]string{Category}))
	fmt.Fprintf(&fm, "tags: %s\n", quoteList(Tags))
	fmt.Fprintf(&fm, "description: %q\n", Description)
	fm.WriteString("\n---\n\n")
	fmt.Fprintf(&fm, "# %s\n\n", title)
	fm.WriteString(strings.TrimSpace(body))
	fm.WriteString("\n")

	return Post{
		Slug:    slug,
		RelPath: fmt.Sprintf("content/post/%s/index.md", slug),
		Content: fm.String(),
	}
}
