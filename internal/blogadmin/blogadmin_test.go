package blogadmin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFakePost creates a minimal page bundle matching the exact shape
// internal/publish.buildPage writes, since that's what these helpers
// assume.
func writeFakePost(t *testing.T, blogPath, slug, title, date string, draft bool, categories, tags []string) {
	t.Helper()
	dir := filepath.Join(blogPath, "content", "post", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\n\n" +
		fmt.Sprintf("title: %q\n", title) +
		"date: " + date + "\n" +
		"image: cover.png\n" +
		"draft: " + boolString(draft) + "\n" +
		"author: \"Mohamed AIT OUAARAB\"\n" +
		"categories: " + quoteList(categories) + "\n" +
		"tags: " + quoteList(tags) + "\n" +
		"description: \"A description.\"\n\n" +
		"---\n\n" +
		"## Body\n\nSome content.\n"
	if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func TestScanBlogReadsExistingPosts(t *testing.T) {
	blogPath := t.TempDir()
	writeFakePost(t, blogPath, "security-digest-2026-12-13", "A Headline", "2026-12-20T00:00:00Z", false,
		[]string{"Security News"}, []string{"cybersecurity", "news"})
	writeFakePost(t, blogPath, "introduction", "Introduction", "2025-01-01T00:00:00Z", false,
		[]string{"Meta"}, []string{"about"})

	state, err := ScanBlog(blogPath)
	if err != nil {
		t.Fatalf("ScanBlog() error = %v", err)
	}
	if len(state.Posts) != 2 {
		t.Fatalf("expected 2 posts, got %d: %+v", len(state.Posts), state.Posts)
	}
	wantCategories := []string{"Meta", "Security News"}
	if strings.Join(state.Categories, ",") != strings.Join(wantCategories, ",") {
		t.Fatalf("Categories = %v, want %v", state.Categories, wantCategories)
	}
}

func TestScanBlogEmptyWhenNoPostsDir(t *testing.T) {
	state, err := ScanBlog(t.TempDir())
	if err != nil {
		t.Fatalf("ScanBlog() error = %v", err)
	}
	if len(state.Posts) != 0 {
		t.Fatalf("expected no posts, got %+v", state.Posts)
	}
}

func TestValidateRejectsUnknownActionType(t *testing.T) {
	if err := Validate(Action{Type: "delete_everything"}, BlogState{}); err == nil {
		t.Fatal("expected an error for an unrecognized action type")
	}
}

func TestValidateSetPostCategoriesRejectsUnknownSlug(t *testing.T) {
	state := BlogState{Posts: []PostMeta{{Slug: "real-post"}}}
	err := Validate(Action{Type: "set_post_categories", Slug: "nonexistent", Categories: []string{"News"}}, state)
	if err == nil {
		t.Fatal("expected an error for a slug that doesn't exist")
	}
}

func TestValidateSetPostCategoriesRejectsBadCategoryName(t *testing.T) {
	state := BlogState{Posts: []PostMeta{{Slug: "real-post"}}}
	err := Validate(Action{Type: "set_post_categories", Slug: "real-post", Categories: []string{"'; DROP TABLE"}}, state)
	if err == nil {
		t.Fatal("expected an error for an invalid category name")
	}
}

func TestValidateRenameCategoryRequiresExistingCategory(t *testing.T) {
	state := BlogState{Categories: []string{"Security News"}}
	if err := Validate(Action{Type: "rename_category", OldCategory: "Security News", NewCategory: "News"}, state); err != nil {
		t.Fatalf("expected a rename of an existing category to validate, got: %v", err)
	}
	if err := Validate(Action{Type: "rename_category", OldCategory: "Nonexistent", NewCategory: "News"}, state); err == nil {
		t.Fatal("expected an error renaming a category that doesn't exist")
	}
}

func TestValidateUpdatePostMetadataRejectsBadDate(t *testing.T) {
	state := BlogState{Posts: []PostMeta{{Slug: "real-post"}}}
	err := Validate(Action{Type: "update_post_metadata", Slug: "real-post", Date: "not-a-date"}, state)
	if err == nil {
		t.Fatal("expected an error for an unparseable date")
	}
}

func TestValidateUpdateSiteParamRejectsOffAllowlistKey(t *testing.T) {
	err := Validate(Action{Type: "update_site_param", Key: "comments.giscus.repo", Value: "evil/repo"}, BlogState{})
	if err == nil {
		t.Fatal("expected an error for a site param key off the allowlist")
	}
}

func TestValidateUpdateSiteParamAcceptsAllowlistedKey(t *testing.T) {
	err := Validate(Action{Type: "update_site_param", Key: "sidebar.subtitle", Value: "A new tagline"}, BlogState{})
	if err != nil {
		t.Fatalf("expected an allowlisted key to validate, got: %v", err)
	}
}

func TestExecuteSetPostCategories(t *testing.T) {
	blogPath := t.TempDir()
	writeFakePost(t, blogPath, "my-post", "Title", "2026-12-20T00:00:00Z", false, []string{"Old"}, []string{"tag"})

	msg, err := Execute(blogPath, Action{Type: "set_post_categories", Slug: "my-post", Categories: []string{"New", "Second"}})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if msg == "" {
		t.Fatal("expected a non-empty description of what happened")
	}

	data, _ := os.ReadFile(filepath.Join(blogPath, "content", "post", "my-post", "index.md"))
	content := string(data)
	if !strings.Contains(content, `categories: ["New", "Second"]`) {
		t.Fatalf("expected updated categories line, got: %q", content)
	}
	if !strings.Contains(content, "## Body") {
		t.Fatalf("expected the body to survive untouched, got: %q", content)
	}
}

func TestExecuteRenameCategoryAcrossPosts(t *testing.T) {
	blogPath := t.TempDir()
	writeFakePost(t, blogPath, "post-a", "A", "2026-12-20T00:00:00Z", false, []string{"Security News"}, nil)
	writeFakePost(t, blogPath, "post-b", "B", "2026-12-13T00:00:00Z", false, []string{"Security News", "Other"}, nil)
	writeFakePost(t, blogPath, "post-c", "C", "2026-12-06T00:00:00Z", false, []string{"Unrelated"}, nil)

	msg, err := Execute(blogPath, Action{Type: "rename_category", OldCategory: "Security News", NewCategory: "Cybersecurity"})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(msg, "2") {
		t.Fatalf("expected the message to report 2 posts renamed, got: %q", msg)
	}

	for _, slug := range []string{"post-a", "post-b"} {
		data, _ := os.ReadFile(filepath.Join(blogPath, "content", "post", slug, "index.md"))
		if strings.Contains(string(data), "Security News") {
			t.Errorf("%s still has the old category name: %q", slug, data)
		}
		if !strings.Contains(string(data), "Cybersecurity") {
			t.Errorf("%s missing the renamed category: %q", slug, data)
		}
	}
	unrelated, _ := os.ReadFile(filepath.Join(blogPath, "content", "post", "post-c", "index.md"))
	if !strings.Contains(string(unrelated), "Unrelated") || strings.Contains(string(unrelated), "Cybersecurity") {
		t.Errorf("post-c should have been left alone, got: %q", unrelated)
	}
}

func TestExecuteUpdatePostMetadata(t *testing.T) {
	blogPath := t.TempDir()
	writeFakePost(t, blogPath, "my-post", "Old Title", "2026-12-20T00:00:00Z", false, []string{"News"}, nil)

	draftTrue := true
	_, err := Execute(blogPath, Action{
		Type: "update_post_metadata", Slug: "my-post",
		Title: "New Title", Date: "2026-12-21T00:00:00Z", Draft: &draftTrue,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(blogPath, "content", "post", "my-post", "index.md"))
	content := string(data)
	for _, want := range []string{`title: "New Title"`, "date: 2026-12-21T00:00:00Z", "draft: true"} {
		if !strings.Contains(content, want) {
			t.Errorf("expected %q in updated frontmatter, got: %q", want, content)
		}
	}
}

func TestExecuteUpdateSiteParam(t *testing.T) {
	blogPath := t.TempDir()
	tomlDir := filepath.Join(blogPath, "config", "_default")
	if err := os.MkdirAll(tomlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := "# a comment that must survive\n" +
		"mainSections = [\"post\"]\n\n" +
		"[sidebar]\n" +
		"emoji = \"🛡️\"\n" +
		"subtitle = \"Old Tagline\"\n\n" +
		"[sidebar.avatar]\n" +
		"enabled = true\n\n" +
		"[comments.giscus]\n" +
		"repo = \"should-not-change\"\n"
	if err := os.WriteFile(filepath.Join(tomlDir, "params.toml"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := setTOMLParam(blogPath, "sidebar.subtitle", "New Tagline"); err != nil {
		t.Fatalf("setTOMLParam() error = %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(tomlDir, "params.toml"))
	content := string(data)
	if !strings.Contains(content, `subtitle = "New Tagline"`) {
		t.Fatalf("expected updated subtitle, got: %q", content)
	}
	if !strings.Contains(content, "a comment that must survive") {
		t.Fatalf("expected unrelated comments to survive untouched, got: %q", content)
	}
	if !strings.Contains(content, `repo = "should-not-change"`) {
		t.Fatalf("expected unrelated tables to survive untouched, got: %q", content)
	}
	if !strings.Contains(content, `emoji = "🛡️"`) {
		t.Fatalf("expected sidebar.emoji to survive untouched, got: %q", content)
	}
}

func TestExecuteRejectsUnrecognizedType(t *testing.T) {
	_, err := Execute(t.TempDir(), Action{Type: "format_hard_drive"})
	if err == nil {
		t.Fatal("expected an error for an unrecognized action type")
	}
}
