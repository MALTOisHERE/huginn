package publish

import (
	"fmt"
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
	post := BuildPost(weekStart, weekEnd, weekEnd, "A Specific Natural Headline", "A specific description.", "Some digest body text.")

	bodyAfterFrontmatter := post.Content[strings.LastIndex(post.Content, "---\n\n")+len("---\n\n"):]
	if strings.HasPrefix(strings.TrimSpace(bodyAfterFrontmatter), "#") {
		t.Fatalf("body starts with a heading, which duplicates the theme-rendered title: %q", bodyAfterFrontmatter)
	}
	if strings.Count(post.Content, "A Specific Natural Headline") != 1 {
		t.Fatalf("expected the title to appear exactly once (in frontmatter only), got content: %q", post.Content)
	}
}

// Regression test: if the model doesn't follow the "TITLE: "/"DESCRIPTION: "
// format, the post must still get sensible values instead of empty ones.
func TestBuildPostFallsBackToDefaultsWhenEmpty(t *testing.T) {
	weekStart := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	weekEnd := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	post := BuildPost(weekStart, weekEnd, weekEnd, "", "", "Some digest body text.")

	if !strings.Contains(post.Content, `title: "Security Digest: Week of Dec 13-20, 2026"`) {
		t.Fatalf("expected deterministic fallback title in frontmatter, got: %q", post.Content)
	}
	if !strings.Contains(post.Content, fmt.Sprintf("description: %q", DefaultDescription)) {
		t.Fatalf("expected default description in frontmatter, got: %q", post.Content)
	}
}

func TestBuildPostLinksCVEIDs(t *testing.T) {
	weekStart := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	weekEnd := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	post := BuildPost(weekStart, weekEnd, weekEnd, "Title", "Description",
		"NemesIIS (CVE-2026-142748, CVSS 9.8) was patched this week.")

	want := "[CVE-2026-142748](https://nvd.nist.gov/vuln/detail/CVE-2026-142748)"
	if !strings.Contains(post.Content, want) {
		t.Fatalf("expected CVE ID linked to NVD, got: %q", post.Content)
	}
}

func TestLinkCVEIDsSkipsAlreadyLinkedCVE(t *testing.T) {
	body := "See [CVE-2026-142748](https://nvd.nist.gov/vuln/detail/CVE-2026-142748) for details."
	got := linkCVEIDs(body)
	if got != body {
		t.Fatalf("expected an already-linked CVE left untouched, got: %q", got)
	}
}
