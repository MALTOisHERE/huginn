package publish

import (
	"strings"
	"testing"
	"time"
)

// Regression test for a real bug: the theme renders the post title from
// frontmatter on its own, so an "# title" heading baked into the body
// showed up twice on the live page.
func TestBuildPostDoesNotDuplicateTitleAsHeading(t *testing.T) {
	weekStart := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	weekEnd := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	post := BuildPost(weekStart, weekEnd, weekEnd, "Some digest body text.")

	bodyAfterFrontmatter := post.Content[strings.LastIndex(post.Content, "---\n\n")+len("---\n\n"):]
	if strings.HasPrefix(strings.TrimSpace(bodyAfterFrontmatter), "#") {
		t.Fatalf("body starts with a heading, which duplicates the theme-rendered title: %q", bodyAfterFrontmatter)
	}
	if strings.Count(post.Content, "Security Digest") != 1 {
		t.Fatalf("expected the title to appear exactly once (in frontmatter only), got content: %q", post.Content)
	}
}
