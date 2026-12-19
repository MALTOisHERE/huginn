package ledger

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/MALTOisHERE/huginn/internal/fetch"
)

func article(url string) fetch.Item {
	return fetch.Item{Kind: "article", URL: url, Title: "t"}
}

func cve(id string) fetch.Item {
	return fetch.Item{Kind: "cve", Extra: map[string]any{"cve_id": id}}
}

func TestFilterUnseen(t *testing.T) {
	seen := Set([]Entry{{ID: "https://example.com/a"}, {ID: "CVE-2025-1"}})

	items := []fetch.Item{
		article("https://example.com/a"),     // already seen
		article("https://example.com/a/"),    // same story, trailing slash
		article("https://example.com/a?x=1"), // same story, query string
		article("https://example.com/b"),     // new
		cve("CVE-2025-1"),                    // already seen
		cve("CVE-2025-2"),                    // new
	}

	fresh := FilterUnseen(items, seen)
	if len(fresh) != 2 {
		t.Fatalf("expected 2 fresh items, got %d: %+v", len(fresh), fresh)
	}
	ids := map[string]bool{fresh[0].ID(): true, fresh[1].ID(): true}
	if !ids["https://example.com/b"] || !ids["CVE-2025-2"] {
		t.Fatalf("unexpected fresh items: %+v", fresh)
	}
}

func TestRecordPrunesOldEntries(t *testing.T) {
	now := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	existing := []Entry{
		{ID: "old", SeenAt: now.Add(-60 * 24 * time.Hour)},    // older than maxAge, dropped
		{ID: "recent", SeenAt: now.Add(-10 * 24 * time.Hour)}, // within maxAge, kept
	}

	updated := Record(existing, []fetch.Item{article("https://example.com/new")}, now, 45*24*time.Hour)

	byID := map[string]bool{}
	for _, e := range updated {
		byID[e.ID] = true
	}
	if byID["old"] {
		t.Fatalf("expected stale entry to be pruned: %+v", updated)
	}
	if !byID["recent"] {
		t.Fatalf("expected recent entry to survive: %+v", updated)
	}
	if !byID["https://example.com/new"] {
		t.Fatalf("expected new item to be recorded: %+v", updated)
	}
}

func TestRecordDoesNotDuplicateAnEntryAlreadyPresent(t *testing.T) {
	now := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	existing := []Entry{{ID: "CVE-2025-1", SeenAt: now.Add(-1 * time.Hour)}}

	updated := Record(existing, []fetch.Item{cve("CVE-2025-1")}, now, 45*24*time.Hour)

	count := 0
	for _, e := range updated {
		if e.ID == "CVE-2025-1" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one entry for CVE-2025-1, got %d: %+v", count, updated)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	// Nested, non-existent directory: regression test for a real bug where
	// Save failed on the very first run because "data/" didn't exist yet.
	path := filepath.Join(t.TempDir(), "data", "seen.json")
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	original := []Entry{{ID: "a", SeenAt: now}, {ID: "b", SeenAt: now}}

	if err := Save(path, original); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded) != 2 || loaded[0].ID != "a" || !loaded[0].SeenAt.Equal(now) {
		t.Fatalf("round trip mismatch: %+v", loaded)
	}
}

func TestLoadMissingFileReturnsEmpty(t *testing.T) {
	loaded, err := Load(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err != nil {
		t.Fatalf("expected no error for missing file, got %v", err)
	}
	if len(loaded) != 0 {
		t.Fatalf("expected empty ledger, got %+v", loaded)
	}
}
