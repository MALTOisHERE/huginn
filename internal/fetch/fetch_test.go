package fetch

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestItemIDUsesCVEIDWhenPresent(t *testing.T) {
	item := Item{Kind: "cve", URL: "https://nvd.nist.gov/vuln/detail/CVE-2025-1", Extra: map[string]any{"cve_id": "CVE-2025-1"}}
	if got := item.ID(); got != "CVE-2025-1" {
		t.Fatalf("expected CVE ID, got %q", got)
	}
}

func TestItemIDNormalizesArticleURL(t *testing.T) {
	cases := []string{
		"https://example.com/story",
		"https://example.com/story/",
		"https://example.com/story?utm_source=rss",
		"https://example.com/story#section",
	}
	want := "https://example.com/story"
	for _, u := range cases {
		item := Item{Kind: "article", URL: u}
		if got := item.ID(); got != want {
			t.Errorf("ID(%q) = %q, want %q", u, got, want)
		}
	}
}

// Regression test for a real bug: NVD's published timestamps carry no
// timezone suffix (e.g. "2025-12-12T22:15:38.517"), which silently failed
// time.Parse(time.RFC3339, ...) for every single CVE.
func TestParseNVDTimestamp(t *testing.T) {
	got, err := parseNVDTimestamp("2025-12-12T22:15:38.517")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Year() != 2025 || got.Month() != 12 || got.Day() != 12 || got.Hour() != 22 {
		t.Fatalf("unexpected parsed time: %v", got)
	}
	if got.Location().String() != "UTC" {
		t.Fatalf("expected UTC location, got %v", got.Location())
	}
}

func TestParseNVDTimestampRejectsGarbage(t *testing.T) {
	if _, err := parseNVDTimestamp("not-a-date"); err == nil {
		t.Fatal("expected an error for an unparseable timestamp")
	}
}

// Regression test for a real bug: a CVE can have multiple entries in the
// same CVSS metric array (e.g. a low "Secondary" score alongside NVD's own
// "Primary" score). Picking array index 0 silently preferred the wrong one.
func TestBestCVSSScorePrefersPrimaryOverSecondary(t *testing.T) {
	metrics := map[string][]cvssMetric{
		"cvssMetricV31": {
			{Type: "Secondary", CVSSData: struct {
				BaseScore float64 `json:"baseScore"`
			}{BaseScore: 4.7}},
			{Type: "Primary", CVSSData: struct {
				BaseScore float64 `json:"baseScore"`
			}{BaseScore: 7.2}},
		},
	}
	score, ok := bestCVSSScore(metrics)
	if !ok {
		t.Fatal("expected a score to be found")
	}
	if score != 7.2 {
		t.Fatalf("expected the Primary score 7.2, got %v", score)
	}
}

func TestBestCVSSScoreFallsBackWhenNoPrimary(t *testing.T) {
	metrics := map[string][]cvssMetric{
		"cvssMetricV2": {
			{Type: "Secondary", CVSSData: struct {
				BaseScore float64 `json:"baseScore"`
			}{BaseScore: 5.0}},
		},
	}
	score, ok := bestCVSSScore(metrics)
	if !ok || score != 5.0 {
		t.Fatalf("expected fallback score 5.0, got %v (ok=%v)", score, ok)
	}
}

// withTestNVDServer points nvdAPIURL at a local test server and speeds up
// the retry backoff, restoring both on cleanup.
func withTestNVDServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	origURL, origBackoff := nvdAPIURL, nvdRetryBackoff
	nvdAPIURL = server.URL
	nvdRetryBackoff = time.Millisecond
	t.Cleanup(func() {
		nvdAPIURL, nvdRetryBackoff = origURL, origBackoff
	})
}

// Regression guard: NVD's unauthenticated rate limit makes a transient 503
// or 429 routine, not exceptional. Without a retry, one bad page silently
// truncated that whole severity band's results.
func TestFetchNVDPageRetriesOnTransientErrorThenSucceeds(t *testing.T) {
	var attempts int32
	withTestNVDServer(t, func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vulnerabilities":[],"totalResults":0}`))
	})

	page, err := fetchNVDPage("CRITICAL", time.Now().AddDate(0, 0, -7), time.Now(), 0)
	if err != nil {
		t.Fatalf("expected eventual success, got: %v", err)
	}
	if page == nil {
		t.Fatal("expected a non-nil page")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("expected 3 attempts (2 failures then success), got %d", got)
	}
}

func TestFetchNVDPageDoesNotRetryOnClientError(t *testing.T) {
	var attempts int32
	withTestNVDServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusBadRequest)
	})

	if _, err := fetchNVDPage("CRITICAL", time.Now().AddDate(0, 0, -7), time.Now(), 0); err == nil {
		t.Fatal("expected an error for a 400 response")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected exactly 1 attempt for a non-retryable error, got %d", got)
	}
}

func TestFetchNVDPageGivesUpAfterMaxAttempts(t *testing.T) {
	var attempts int32
	withTestNVDServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusTooManyRequests)
	})

	if _, err := fetchNVDPage("CRITICAL", time.Now().AddDate(0, 0, -7), time.Now(), 0); err == nil {
		t.Fatal("expected an error when every attempt is rate limited")
	}
	if got := atomic.LoadInt32(&attempts); got != nvdMaxAttempts {
		t.Fatalf("expected exactly %d attempts, got %d", nvdMaxAttempts, got)
	}
}

func TestCleanArticleTextRemovesBoilerplateLines(t *testing.T) {
	input := "Real headline sentence about the vulnerability.\n" +
		"Subscribe to our newsletter for more.\n" +
		"The actual second paragraph with real content.\n" +
		"Follow us on Twitter and Facebook\n" +
		"This site uses cookies to improve your experience.\n" +
		"A closing paragraph of real substance."
	got := cleanArticleText(input)

	for _, phrase := range []string{"Subscribe to our newsletter", "Follow us on", "This site uses cookies"} {
		if strings.Contains(got, phrase) {
			t.Errorf("expected boilerplate line %q to be removed, got: %q", phrase, got)
		}
	}
	for _, phrase := range []string{"Real headline sentence", "actual second paragraph", "closing paragraph of real substance"} {
		if !strings.Contains(got, phrase) {
			t.Errorf("expected real content %q to survive cleaning, got: %q", phrase, got)
		}
	}
}

func TestCleanArticleTextCollapsesBlankLines(t *testing.T) {
	input := "First line.\n\n\n\n\nSecond line."
	got := cleanArticleText(input)
	if strings.Contains(got, "\n\n\n") {
		t.Fatalf("expected runs of blank lines collapsed, got: %q", got)
	}
	if !strings.Contains(got, "First line.") || !strings.Contains(got, "Second line.") {
		t.Fatalf("expected real content preserved, got: %q", got)
	}
}

func TestCleanArticleTextIsCaseInsensitive(t *testing.T) {
	input := "Real content line.\nFOLLOW US ON INSTAGRAM\nMore real content."
	got := cleanArticleText(input)
	if strings.Contains(strings.ToLower(got), "follow us on") {
		t.Fatalf("expected case-insensitive boilerplate match, got: %q", got)
	}
}

func TestCleanArticleTextStripsCloudflareEmailProtectionPlaceholder(t *testing.T) {
	input := "Report URI says [email protected] on the vendor's own CDN was modified on December 15."
	got := cleanArticleText(input)
	if strings.Contains(got, cfEmailProtectionPlaceholder) {
		t.Fatalf("expected the Cloudflare email-protection placeholder to be stripped, got: %q", got)
	}
	if !strings.Contains(got, "Report URI says") || !strings.Contains(got, "was modified on December 15.") {
		t.Fatalf("expected the surrounding real content preserved, got: %q", got)
	}
}
