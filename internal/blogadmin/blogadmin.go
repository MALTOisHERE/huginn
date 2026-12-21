// Package blogadmin gives the pipeline a bounded set of administrative
// actions against the checked-out blog repo: taxonomy, metadata on
// existing posts, and a safelisted set of site config keys. Nothing here
// touches git or GitHub (same split as internal/publish): it edits files
// in the checkout, the workflow's existing commit/PR step picks them up
// alongside the week's digest post.
//
// The action set is deliberately a safelist, not general file access. The
// model that decides which actions to take also reads untrusted content
// (public RSS feeds, NVD CVE descriptions), so "full control" here means
// full control over this specific, bounded set of operations, each
// validated before it touches a file, not unrestricted repo access. A
// prompt-injected article can, at worst, get an invalid action rejected by
// Validate; it cannot make blogadmin do something no Action type exists for.
package blogadmin

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

const postsDir = "content/post"

// allowedSiteParams is the exhaustive safelist for update_site_param, keyed
// as "table.field" against config/_default/params.toml. Deliberately only
// the purely cosmetic fields: nothing under [comments] (giscus repo/category
// IDs), [imageProcessing], [colorScheme], or [defaultImage] is reachable,
// regardless of what a run decides it wants to change.
var allowedSiteParams = map[string]bool{
	"sidebar.subtitle":  true,
	"sidebar.emoji":     true,
	"footer.customText": true,
}

// categoryNamePattern bounds what a category/tag name can contain: letters,
// digits, spaces, and hyphens, 2 to 40 characters. Rejects anything that
// looks like an attempt to break out of the YAML value or inject control
// characters.
var categoryNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 \-]{1,39}$`)

// slugPattern bounds a post slug to what BuildPost actually generates:
// lowercase letters, digits, and hyphens. Also blocks path traversal.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9\-]{1,80}$`)

// PostMeta is what ScanBlog reports about one existing post.
type PostMeta struct {
	Slug       string
	Title      string
	Date       string
	Draft      bool
	Categories []string
	Tags       []string
}

// BlogState is a snapshot of the checked-out blog repo, given to the model
// so it can decide whether any admin action is warranted this week.
type BlogState struct {
	Posts      []PostMeta
	Categories []string // distinct, across all posts
}

// ScanBlog reads every post's frontmatter under content/post/*/index.md.
func ScanBlog(blogPath string) (BlogState, error) {
	root := filepath.Join(blogPath, postsDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return BlogState{}, nil
		}
		return BlogState{}, fmt.Errorf("read %s: %w", root, err)
	}

	var state BlogState
	categorySet := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		postPath := filepath.Join(root, entry.Name(), "index.md")
		data, err := os.ReadFile(postPath)
		if err != nil {
			continue // not every subdirectory is necessarily a page bundle
		}
		content := string(data)
		meta := PostMeta{
			Slug:       entry.Name(),
			Title:      stringFieldValue(content, "title"),
			Date:       rawFieldValue(content, "date"),
			Draft:      rawFieldValue(content, "draft") == "true",
			Categories: listFieldValue(content, "categories"),
			Tags:       listFieldValue(content, "tags"),
		}
		state.Posts = append(state.Posts, meta)
		for _, c := range meta.Categories {
			categorySet[c] = true
		}
	}
	for c := range categorySet {
		state.Categories = append(state.Categories, c)
	}
	sort.Strings(state.Categories)
	sort.Slice(state.Posts, func(i, j int) bool { return state.Posts[i].Slug < state.Posts[j].Slug })
	return state, nil
}

// Action is a single proposed administrative action. Only the fields
// relevant to Type are read; which those are is documented per type below.
type Action struct {
	Type string `json:"type"`

	// set_post_categories, update_post_metadata
	Slug string `json:"slug,omitempty"`

	// set_post_categories, rename_category (as the replacement name)
	Categories []string `json:"categories,omitempty"`

	// rename_category
	OldCategory string `json:"old_category,omitempty"`
	NewCategory string `json:"new_category,omitempty"`

	// update_post_metadata
	Date  string `json:"date,omitempty"`
	Draft *bool  `json:"draft,omitempty"`
	Title string `json:"title,omitempty"`

	// update_site_param
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
}

// Validate checks an action against the safelist and the current blog
// state before Execute is allowed to touch anything. Every action type has
// an explicit case; an unrecognized Type is rejected, not ignored.
func Validate(a Action, state BlogState) error {
	switch a.Type {
	case "set_post_categories":
		if !postExists(state, a.Slug) {
			return fmt.Errorf("unknown post slug %q", a.Slug)
		}
		if len(a.Categories) == 0 {
			return fmt.Errorf("set_post_categories requires at least one category")
		}
		for _, c := range a.Categories {
			if !categoryNamePattern.MatchString(c) {
				return fmt.Errorf("invalid category name %q", c)
			}
		}
		return nil

	case "rename_category":
		if !categoryNamePattern.MatchString(a.OldCategory) || !categoryNamePattern.MatchString(a.NewCategory) {
			return fmt.Errorf("invalid category name in rename (%q -> %q)", a.OldCategory, a.NewCategory)
		}
		if !state.hasCategory(a.OldCategory) {
			return fmt.Errorf("category %q does not exist, nothing to rename", a.OldCategory)
		}
		return nil

	case "update_post_metadata":
		if !postExists(state, a.Slug) {
			return fmt.Errorf("unknown post slug %q", a.Slug)
		}
		if a.Date == "" && a.Draft == nil && a.Title == "" {
			return fmt.Errorf("update_post_metadata requires at least one of date/draft/title")
		}
		if a.Date != "" {
			if _, err := time.Parse(time.RFC3339, a.Date); err != nil {
				return fmt.Errorf("invalid date %q: %w", a.Date, err)
			}
		}
		return nil

	case "update_site_param":
		if !allowedSiteParams[a.Key] {
			return fmt.Errorf("site param %q is not on the allowed list", a.Key)
		}
		if a.Value == "" {
			return fmt.Errorf("update_site_param requires a non-empty value")
		}
		return nil

	default:
		return fmt.Errorf("unrecognized action type %q", a.Type)
	}
}

func postExists(state BlogState, slug string) bool {
	if !slugPattern.MatchString(slug) {
		return false
	}
	for _, p := range state.Posts {
		if p.Slug == slug {
			return true
		}
	}
	return false
}

func (s BlogState) hasCategory(name string) bool {
	for _, c := range s.Categories {
		if c == name {
			return true
		}
	}
	return false
}

// Execute applies a validated action to the blog checkout and returns a
// human-readable description of what it did, for the run summary and the
// PR body. Callers must call Validate first; Execute does not re-validate.
func Execute(blogPath string, a Action) (string, error) {
	switch a.Type {
	case "set_post_categories":
		path := postIndexPath(blogPath, a.Slug)
		if err := setListField(path, "categories", a.Categories); err != nil {
			return "", err
		}
		return fmt.Sprintf("set categories on %q to %v", a.Slug, a.Categories), nil

	case "rename_category":
		renamed, err := renameCategoryEverywhere(blogPath, a.OldCategory, a.NewCategory)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("renamed category %q to %q on %d post(s)", a.OldCategory, a.NewCategory, renamed), nil

	case "update_post_metadata":
		path := postIndexPath(blogPath, a.Slug)
		var changed []string
		if a.Date != "" {
			if err := setRawField(path, "date", a.Date); err != nil {
				return "", err
			}
			changed = append(changed, "date")
		}
		if a.Draft != nil {
			if err := setRawField(path, "draft", fmt.Sprintf("%t", *a.Draft)); err != nil {
				return "", err
			}
			changed = append(changed, "draft")
		}
		if a.Title != "" {
			if err := setStringField(path, "title", a.Title); err != nil {
				return "", err
			}
			changed = append(changed, "title")
		}
		return fmt.Sprintf("updated %v on post %q", changed, a.Slug), nil

	case "update_site_param":
		if err := setTOMLParam(blogPath, a.Key, a.Value); err != nil {
			return "", err
		}
		return fmt.Sprintf("set site config %q to %q", a.Key, a.Value), nil

	default:
		return "", fmt.Errorf("unrecognized action type %q", a.Type)
	}
}

func postIndexPath(blogPath, slug string) string {
	return filepath.Join(blogPath, postsDir, slug, "index.md")
}

func renameCategoryEverywhere(blogPath, oldName, newName string) (int, error) {
	root := filepath.Join(blogPath, postsDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", root, err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), "index.md")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		categories := listFieldValue(string(data), "categories")
		if !containsString(categories, oldName) {
			continue
		}
		replaced := make([]string, len(categories))
		for i, c := range categories {
			if c == oldName {
				replaced[i] = newName
			} else {
				replaced[i] = c
			}
		}
		if err := setListField(path, "categories", replaced); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
