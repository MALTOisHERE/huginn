package fetch

import "testing"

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
