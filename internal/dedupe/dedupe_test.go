package dedupe

import (
	"testing"

	"github.com/MALTOisHERE/huginn/internal/fetch"
)

func TestDedupeCollapsesSameURLIgnoringQueryAndTrailingSlash(t *testing.T) {
	items := []fetch.Item{
		{Kind: "article", Title: "Big Breach Hits Vendor", URL: "https://news.example/story", FullText: "short"},
		{Kind: "article", Title: "Big Breach Hits Vendor", URL: "https://news.example/story?utm=1", FullText: "a much longer version of the same story with more detail"},
	}

	kept := Dedupe(items)
	if len(kept) != 1 {
		t.Fatalf("expected 1 item after dedupe, got %d: %+v", len(kept), kept)
	}
	if kept[0].FullText != "a much longer version of the same story with more detail" {
		t.Fatalf("expected the longer duplicate to survive, got %q", kept[0].FullText)
	}
}

func TestDedupeCollapsesNearIdenticalTitles(t *testing.T) {
	items := []fetch.Item{
		{Kind: "article", Title: "Critical Flaw Found in Widget Software", URL: "https://a.example/1", FullText: "aaaa"},
		{Kind: "article", Title: "Critical flaw found in widget software!", URL: "https://b.example/2", FullText: "bbbbbbbbbb"},
	}

	kept := Dedupe(items)
	if len(kept) != 1 {
		t.Fatalf("expected near-identical titles from different URLs to collapse to 1, got %d: %+v", len(kept), kept)
	}
}

func TestDedupeKeepsDistinctStories(t *testing.T) {
	items := []fetch.Item{
		{Kind: "article", Title: "Vendor A patches remote code execution bug", URL: "https://a.example/1", FullText: "aaaa"},
		{Kind: "article", Title: "Vendor B discloses unrelated data leak", URL: "https://b.example/2", FullText: "bbbb"},
	}

	kept := Dedupe(items)
	if len(kept) != 2 {
		t.Fatalf("expected 2 distinct stories to survive, got %d: %+v", len(kept), kept)
	}
}

func TestDedupeCollapsesSameCVEIDRegardlessOfURL(t *testing.T) {
	items := []fetch.Item{
		{Kind: "cve", Title: "CVE-2025-1 (CVSS 9.0)", URL: "https://nvd.nist.gov/vuln/detail/CVE-2025-1", FullText: "a", Extra: map[string]any{"cve_id": "CVE-2025-1"}},
		{Kind: "cve", Title: "CVE-2025-1 (CVSS 9.0)", URL: "https://mirror.example/CVE-2025-1", FullText: "ab", Extra: map[string]any{"cve_id": "CVE-2025-1"}},
	}

	kept := Dedupe(items)
	if len(kept) != 1 {
		t.Fatalf("expected the same CVE ID from two URLs to collapse to 1, got %d: %+v", len(kept), kept)
	}
}

func TestSelectRanksCVEsBySeverityAndArticlesByLength(t *testing.T) {
	items := []fetch.Item{
		{Kind: "cve", Title: "low", Extra: map[string]any{"cve_id": "CVE-1", "cvss": 4.0}},
		{Kind: "cve", Title: "high", Extra: map[string]any{"cve_id": "CVE-2", "cvss": 9.8}},
		{Kind: "article", Title: "short", FullText: "short"},
		{Kind: "article", Title: "long", FullText: "this article has a lot more substantive text in it than the other one"},
	}

	selected := Select(items, 1, 1)
	if len(selected) != 2 {
		t.Fatalf("expected 1 CVE + 1 article, got %d: %+v", len(selected), selected)
	}

	var gotCVE, gotArticle bool
	for _, item := range selected {
		if item.Kind == "cve" {
			gotCVE = true
			if item.Title != "high" {
				t.Fatalf("expected the higher-CVSS CVE to be selected, got %q", item.Title)
			}
		} else {
			gotArticle = true
			if item.Title != "long" {
				t.Fatalf("expected the longer article to be selected, got %q", item.Title)
			}
		}
	}
	if !gotCVE || !gotArticle {
		t.Fatalf("expected one of each kind, got %+v", selected)
	}
}

func TestSelectDoesNotLetCVEsAndArticlesCompeteOnTextLength(t *testing.T) {
	// A CVE description is always short; it must not be squeezed out just
	// because an article happens to have more extracted text.
	items := []fetch.Item{
		{Kind: "cve", Title: "the only cve", FullText: "short description", Extra: map[string]any{"cve_id": "CVE-1", "cvss": 9.8}},
		{Kind: "article", Title: "a", FullText: "a very very very very very very very very very long article body"},
	}

	selected := Select(items, 1, 1)
	if len(selected) != 2 {
		t.Fatalf("expected both items selected, got %d: %+v", len(selected), selected)
	}
}
