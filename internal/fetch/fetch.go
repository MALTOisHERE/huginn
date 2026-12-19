// Package fetch pulls candidate news items for the week: RSS articles with
// full text, plus NVD CVEs.
package fetch

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-shiori/go-readability"
	"github.com/mmcdole/gofeed"
	"gopkg.in/yaml.v3"
)

const (
	userAgent            = "huginn-digest-bot/1.0 (+https://blog.malto.icu)"
	nvdAPIURL            = "https://services.nvd.nist.gov/rest/json/cves/2.0"
	articleFetchTimeout  = 15 * time.Second
	substantiveTextRunes = 400
	nvdPageSize          = 200
	nvdDateLayout        = "2006-01-02T15:04:05.000"
)

// Item is one candidate news item: an article or a CVE record.
type Item struct {
	Source    string
	Title     string
	URL       string
	Published time.Time
	Kind      string // "article" or "cve"
	Summary   string
	FullText  string
	Extra     map[string]any
}

// IsSubstantive reports whether the item carries enough real content to be
// worth including in the digest. CVEs always count: their structured data
// (CVSS score, affected versions) is substance on its own.
func (i Item) IsSubstantive() bool {
	if i.Kind == "cve" {
		return true
	}
	return len([]rune(i.FullText)) >= substantiveTextRunes
}

// ID is the stable identity used to recognize the same story across runs:
// the CVE ID for a CVE, or the URL stripped of query/fragment and trailing
// slash for an article. Used by the ledger to stop the same story from
// appearing in two different posts.
func (i Item) ID() string {
	if i.Kind == "cve" {
		if id, ok := i.Extra["cve_id"].(string); ok && id != "" {
			return id
		}
	}
	return normalizeURL(i.URL)
}

func normalizeURL(u string) string {
	if idx := strings.IndexAny(u, "?#"); idx != -1 {
		u = u[:idx]
	}
	return strings.TrimRight(u, "/")
}

// FeedConfig is one RSS/Atom source.
type FeedConfig struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// NVDConfig controls the CVE source.
type NVDConfig struct {
	Enabled      bool    `yaml:"enabled"`
	MinCVSS      float64 `yaml:"min_cvss"`
	WidenMinCVSS float64 `yaml:"widen_min_cvss"`
}

// Config is feeds.yaml.
type Config struct {
	RSS                 []FeedConfig `yaml:"rss"`
	NVD                 NVDConfig    `yaml:"nvd"`
	WindowDays          int          `yaml:"window_days"`
	MinSubstantiveItems int          `yaml:"min_substantive_items"`
}

// LoadConfig reads feeds.yaml from path.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

func extractArticleText(articleURL string) string {
	parsed, err := url.Parse(articleURL)
	if err != nil {
		return ""
	}
	client := &http.Client{Timeout: articleFetchTimeout}
	req, err := http.NewRequest(http.MethodGet, articleURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("article fetch failed", "url", articleURL, "err", err)
		return ""
	}
	defer resp.Body.Close()

	article, err := readability.FromReader(resp.Body, parsed)
	if err != nil {
		slog.Warn("article extraction failed", "url", articleURL, "err", err)
		return ""
	}
	return strings.TrimSpace(article.TextContent)
}

// FetchRSSItems pulls entries from one feed, published on or after windowStart.
func FetchRSSItems(name, feedURL string, windowStart time.Time) ([]Item, error) {
	fp := gofeed.NewParser()
	fp.UserAgent = userAgent
	feed, err := fp.ParseURL(feedURL)
	if err != nil {
		return nil, fmt.Errorf("parse feed %s: %w", name, err)
	}

	var items []Item
	for _, entry := range feed.Items {
		published := entry.PublishedParsed
		if published == nil {
			published = entry.UpdatedParsed
		}
		if published == nil || published.Before(windowStart) {
			continue
		}
		if entry.Link == "" {
			continue
		}
		items = append(items, Item{
			Source:    name,
			Title:     strings.TrimSpace(entry.Title),
			URL:       entry.Link,
			Published: *published,
			Kind:      "article",
			Summary:   strings.TrimSpace(entry.Description),
			FullText:  extractArticleText(entry.Link),
		})
	}
	slog.Info("fetched feed", "source", name, "items", len(items))
	return items, nil
}

type cvssMetric struct {
	Source   string `json:"source"`
	Type     string `json:"type"`
	CVSSData struct {
		BaseScore float64 `json:"baseScore"`
	} `json:"cvssData"`
}

type nvdResponse struct {
	TotalResults    int `json:"totalResults"`
	Vulnerabilities []struct {
		CVE struct {
			ID           string `json:"id"`
			Published    string `json:"published"`
			Descriptions []struct {
				Lang  string `json:"lang"`
				Value string `json:"value"`
			} `json:"descriptions"`
			Metrics map[string][]cvssMetric `json:"metrics"`
		} `json:"cve"`
	} `json:"vulnerabilities"`
}

// parseNVDTimestamp parses NVD's published/lastModified timestamps, which
// carry no timezone suffix (e.g. "2025-12-12T22:15:38.517") and are UTC.
func parseNVDTimestamp(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05.000", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized NVD timestamp: %q", s)
}

// bestCVSSScore picks the most authoritative CVSS base score available for
// a CVE: the newest CVSS version that has an NVD ("Primary", source
// nvd@nist.gov) entry, falling back to the first entry of that version if
// no NVD-sourced one exists.
func bestCVSSScore(metrics map[string][]cvssMetric) (float64, bool) {
	for _, key := range []string{"cvssMetricV31", "cvssMetricV30", "cvssMetricV2"} {
		entries, ok := metrics[key]
		if !ok || len(entries) == 0 {
			continue
		}
		for _, entry := range entries {
			if entry.Type == "Primary" {
				return entry.CVSSData.BaseScore, true
			}
		}
		return entries[0].CVSSData.BaseScore, true
	}
	return 0, false
}

// severityBandsAtOrAbove maps a minimum CVSS score to the NVD severity
// bands that cover it, so the API itself filters out the (usually huge)
// tail of low-severity CVEs instead of us paging through all of them.
func severityBandsAtOrAbove(minCVSS float64) []string {
	bands := []struct {
		name  string
		floor float64
	}{
		{"CRITICAL", 9.0},
		{"HIGH", 7.0},
		{"MEDIUM", 4.0},
		{"LOW", 0.1},
	}
	var selected []string
	for _, b := range bands {
		if b.floor >= minCVSS {
			selected = append(selected, b.name)
		}
	}
	if len(selected) == 0 {
		selected = []string{"LOW", "MEDIUM", "HIGH", "CRITICAL"}
	}
	return selected
}

func fetchNVDPage(severity string, windowStart, windowEnd time.Time, startIndex int) (*nvdResponse, error) {
	q := url.Values{}
	q.Set("pubStartDate", windowStart.UTC().Format(nvdDateLayout))
	q.Set("pubEndDate", windowEnd.UTC().Format(nvdDateLayout))
	q.Set("resultsPerPage", fmt.Sprintf("%d", nvdPageSize))
	q.Set("startIndex", fmt.Sprintf("%d", startIndex))
	q.Set("cvssV3Severity", severity)

	req, err := http.NewRequest(http.MethodGet, nvdAPIURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NVD returned status %d", resp.StatusCode)
	}

	var parsed nvdResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode NVD response: %w", err)
	}
	return &parsed, nil
}

// FetchNVDItems pulls CVEs published in [windowStart, windowEnd] with a
// CVSS v3 base score at or above minCVSS, paging through each matching
// severity band until every result is collected.
func FetchNVDItems(minCVSS float64, windowStart, windowEnd time.Time) ([]Item, error) {
	seen := map[string]bool{}
	var items []Item

	for _, severity := range severityBandsAtOrAbove(minCVSS) {
		startIndex := 0
		for {
			page, err := fetchNVDPage(severity, windowStart, windowEnd, startIndex)
			if err != nil {
				slog.Warn("NVD page request failed", "severity", severity, "startIndex", startIndex, "err", err)
				break
			}
			for _, v := range page.Vulnerabilities {
				cve := v.CVE
				if seen[cve.ID] {
					continue
				}
				score, found := bestCVSSScore(cve.Metrics)
				if !found || score < minCVSS {
					continue
				}
				description := ""
				for _, d := range cve.Descriptions {
					if d.Lang == "en" {
						description = d.Value
						break
					}
				}
				published, err := parseNVDTimestamp(cve.Published)
				if err != nil {
					continue
				}
				seen[cve.ID] = true
				items = append(items, Item{
					Source:    "NVD",
					Title:     fmt.Sprintf("%s (CVSS %.1f)", cve.ID, score),
					URL:       fmt.Sprintf("https://nvd.nist.gov/vuln/detail/%s", cve.ID),
					Published: published,
					Kind:      "cve",
					FullText:  description,
					Extra:     map[string]any{"cve_id": cve.ID, "cvss": score},
				})
			}
			startIndex += len(page.Vulnerabilities)
			if startIndex >= page.TotalResults || len(page.Vulnerabilities) == 0 {
				break
			}
			time.Sleep(1 * time.Second) // stay well under NVD's unauthenticated rate limit
		}
	}

	slog.Info("fetched NVD CVEs", "min_cvss", minCVSS, "count", len(items))
	return items, nil
}

// FetchWindow pulls every configured source for the trailing window.
func FetchWindow(cfg Config, now time.Time) ([]Item, error) {
	windowStart := now.AddDate(0, 0, -cfg.WindowDays)

	var items []Item
	for _, feed := range cfg.RSS {
		feedItems, err := FetchRSSItems(feed.Name, feed.URL, windowStart)
		if err != nil {
			slog.Warn("skipping feed after error", "feed", feed.Name, "err", err)
			continue
		}
		items = append(items, feedItems...)
	}

	if cfg.NVD.Enabled {
		nvdItems, err := FetchNVDItems(cfg.NVD.MinCVSS, windowStart, now)
		if err != nil {
			slog.Warn("skipping NVD after error", "err", err)
		} else {
			items = append(items, nvdItems...)
		}
	}

	return items, nil
}

// WidenNVD retries NVD with a lower CVSS floor when the week otherwise looks thin.
func WidenNVD(cfg Config, now time.Time) ([]Item, error) {
	windowStart := now.AddDate(0, 0, -cfg.WindowDays)
	return FetchNVDItems(cfg.NVD.WidenMinCVSS, windowStart, now)
}
