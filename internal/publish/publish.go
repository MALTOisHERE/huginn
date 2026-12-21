// Package publish formats the digest body into a Hugo page bundle matching
// blog.malto.icu's existing post convention. It only builds file content and
// a target path; committing and opening the PR happens in the CI workflow,
// which already holds the credentials for the separate blog repo.
package publish

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/MALTOisHERE/huginn/internal/cover"
)

const coverImageName = "cover.png"

const (
	Author   = "Mohamed AIT OUAARAB"
	Category = "Security News"
	// DefaultDescription is used only when the model didn't produce a
	// per-post description (the expected case is every post gets its own).
	DefaultDescription = "This week's CVEs, breaches, and security research, summarized for practitioners."
)

// cveIDPattern matches a bare CVE ID so it can be turned into a link to its
// NVD page.
var cveIDPattern = regexp.MustCompile(`\bCVE-\d{4}-\d{4,}\b`)

// linkCVEIDs wraps every CVE ID mention in a Markdown link to its NVD page,
// skipping one already inside a link (as the text of "[CVE-...]" or inside
// a "](...CVE-...)" URL) so a CVE the model already linked doesn't end up
// double-wrapped.
func linkCVEIDs(body string) string {
	matches := cveIDPattern.FindAllStringIndex(body, -1)
	if matches == nil {
		return body
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if start > 0 && body[start-1] == '[' {
			continue // already link text: "[CVE-...]"
		}
		// Inside an existing link target, e.g. "](https://.../CVE-...)", if
		// the nearest "](" before this match is closer than the nearest ")".
		if strings.LastIndex(body[:start], "](") > strings.LastIndex(body[:start], ")") {
			continue
		}
		id := body[start:end]
		b.WriteString(body[last:start])
		fmt.Fprintf(&b, "[%s](https://nvd.nist.gov/vuln/detail/%s)", id, id)
		last = end
	}
	b.WriteString(body[last:])
	return b.String()
}

var Tags = []string{"cybersecurity", "weekly-digest", "news"}

// Content is the provider-agnostic material a digest run produced: enough
// for any destination (the blog today, LinkedIn or anything else later) to
// render its own output from, without needing to know how it was generated
// or what an LLM provider even is.
type Content struct {
	Title       string
	Description string
	Body        string
	// Image is a pre-generated cover image (PNG), or nil if none was made.
	// A Renderer that wants a cover falls back to its own default (the blog
	// renderer falls back to the free code-drawn banner) rather than
	// treating a missing image as an error.
	Image []byte
}

// Renderer turns Content into one destination's output. BlogRenderer is the
// only implementation today; a new destination (LinkedIn, say) means a new
// Renderer, not a change to this one or to the pipeline that calls it.
type Renderer interface {
	Render(content Content, weekStart, weekEnd, publishTime time.Time) (Post, error)
}

// BlogRenderer renders Content as a Hugo page bundle matching
// blog.malto.icu's existing post convention.
type BlogRenderer struct{}

// Render implements Renderer.
func (BlogRenderer) Render(content Content, weekStart, weekEnd, publishTime time.Time) (Post, error) {
	return BuildPost(weekStart, weekEnd, publishTime, content.Title, content.Description, content.Body, content.Image), nil
}

// Post is a ready-to-write Hugo page bundle.
type Post struct {
	Slug    string
	RelPath string // e.g. content/post/security-digest-2025-12-15/index.md
	Content string // full file content, frontmatter plus body

	ImageRelPath string // e.g. content/post/security-digest-2025-12-15/cover.png
	Image        []byte // PNG bytes: an AI-generated cover if one was made, else a code-drawn banner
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
// [weekStart, weekEnd], publishing at publishTime. title and description are
// the natural, content-driven values the digest step generated; either
// falls back to a deterministic default if empty (the model didn't follow
// the expected format), so the post still has something sensible instead of
// failing the run over it. aiImage, if non-empty, is used as the cover
// instead of the code-drawn banner.
func BuildPost(weekStart, weekEnd, publishTime time.Time, title, description, body string, aiImage []byte) Post {
	// Keyed on publishTime, not weekStart: weekStart is just "publishTime
	// minus window_days" (see fetch.FetchWindow), so a window_days change,
	// a retried run, or runs that land close together on the calendar can
	// produce the exact same weekStart twice. That collided for real once,
	// a later run's slug matched an earlier post's folder name and silently
	// overwrote it. publishTime is the one value that is actually unique
	// per run.
	slug := fmt.Sprintf("security-digest-%s", publishTime.Format("2006-01-02"))
	if title == "" {
		title = fmt.Sprintf("Security Digest: Week of %s", formatWeekRange(weekStart, weekEnd))
	}
	if description == "" {
		description = DefaultDescription
	}
	return buildPage(slug, title, description, publishTime, false, linkCVEIDs(body), aiImage)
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
	return buildPage(slug, title, DefaultDescription, now, true, body, nil)
}

func buildPage(slug, title, description string, publishTime time.Time, draft bool, body string, aiImage []byte) Post {
	var fm strings.Builder
	fm.WriteString("---\n\n")
	fmt.Fprintf(&fm, "title: %q\n", title)
	fmt.Fprintf(&fm, "date: %s\n", publishTime.Format(time.RFC3339))
	fmt.Fprintf(&fm, "image: %s\n", coverImageName)
	fmt.Fprintf(&fm, "draft: %t\n", draft)
	fmt.Fprintf(&fm, "author: %q\n", Author)
	fmt.Fprintf(&fm, "categories: %s\n", quoteList([]string{Category}))
	fmt.Fprintf(&fm, "tags: %s\n", quoteList(Tags))
	fmt.Fprintf(&fm, "description: %q\n", description)
	fm.WriteString("\n---\n\n")
	// No "# title" heading here: the theme already renders the title from
	// frontmatter. Adding one duplicated it, visibly, right at the top of
	// every post.
	fm.WriteString(strings.TrimSpace(body))
	fm.WriteString("\n")

	bundleDir := fmt.Sprintf("content/post/%s", slug)
	post := Post{
		Slug:         slug,
		RelPath:      bundleDir + "/index.md",
		Content:      fm.String(),
		ImageRelPath: bundleDir + "/" + coverImageName,
	}
	// Prefer the AI-generated cover when one was made; otherwise fall back
	// to the free, deterministic banner. A banner that fails to render is
	// not worth failing the whole run over: the post still publishes, just
	// without a cover image.
	if len(aiImage) > 0 {
		post.Image = aiImage
	} else if img, err := cover.Generate(title); err == nil {
		post.Image = img
	}
	return post
}
