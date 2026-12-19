// Package dedupe collapses near-identical items: same URL, or near-identical
// title, keeps only the one with the most substance.
package dedupe

import (
	"regexp"
	"sort"
	"strings"

	"github.com/MALTOisHERE/huginn/internal/fetch"
)

const titleSimilarityThreshold = 0.85

var (
	urlTrailingRe = regexp.MustCompile(`[?#].*$`)
	titleStripRe  = regexp.MustCompile(`[^a-z0-9 ]`)
)

func normalizeURL(u string) string {
	return strings.TrimRight(urlTrailingRe.ReplaceAllString(u, ""), "/")
}

func normalizeTitle(title string) string {
	return strings.TrimSpace(titleStripRe.ReplaceAllString(strings.ToLower(title), ""))
}

// levenshtein computes edit distance between two strings.
func levenshtein(a, b []rune) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// titleSimilarity returns a 0..1 ratio, 1 meaning identical.
func titleSimilarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 1
	}
	dist := levenshtein(ra, rb)
	return 1 - float64(dist)/float64(maxLen)
}

// Dedupe removes same-URL and near-identical-title duplicates, keeping the
// item with the most full text for each kept story.
func Dedupe(items []fetch.Item) []fetch.Item {
	sorted := make([]fetch.Item, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool {
		return len([]rune(sorted[i].FullText)) > len([]rune(sorted[j].FullText))
	})

	seenURLs := map[string]bool{}
	var keptTitles []string
	var kept []fetch.Item

	for _, item := range sorted {
		normURL := normalizeURL(item.URL)
		if seenURLs[normURL] {
			continue
		}

		normTitle := normalizeTitle(item.Title)
		duplicate := false
		for _, keptTitle := range keptTitles {
			if titleSimilarity(normTitle, keptTitle) >= titleSimilarityThreshold {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}

		seenURLs[normURL] = true
		keptTitles = append(keptTitles, normTitle)
		kept = append(kept, item)
	}

	return kept
}

// Select caps how many items go to the model, ranking each kind on its own
// terms rather than mixing them by raw text length: CVEs by CVSS score
// (most severe first), articles by extracted text length (a proxy for how
// substantive the source actually is). A weekly CVE feed can easily return
// well over a hundred HIGH/CRITICAL entries; most aren't noteworthy, so this
// is what keeps the digest to the stories actually worth covering instead of
// an arbitrary first-N slice.
func Select(items []fetch.Item, maxCVEs, maxArticles int) []fetch.Item {
	var cves, articles []fetch.Item
	for _, item := range items {
		if item.Kind == "cve" {
			cves = append(cves, item)
		} else {
			articles = append(articles, item)
		}
	}

	sort.Slice(cves, func(i, j int) bool {
		return cvssOf(cves[i]) > cvssOf(cves[j])
	})
	sort.Slice(articles, func(i, j int) bool {
		return len([]rune(articles[i].FullText)) > len([]rune(articles[j].FullText))
	})

	if len(cves) > maxCVEs {
		cves = cves[:maxCVEs]
	}
	if len(articles) > maxArticles {
		articles = articles[:maxArticles]
	}

	return append(articles, cves...)
}

func cvssOf(item fetch.Item) float64 {
	if score, ok := item.Extra["cvss"].(float64); ok {
		return score
	}
	return 0
}
