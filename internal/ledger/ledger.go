// Package ledger tracks which stories have already appeared in a published
// digest, so the same CVE or article never ends up in two different posts.
// The pipeline is otherwise stateless (each run just looks at "the last 7
// days"), which on its own cannot prevent cross-week duplication: a feed
// can still list the same article next week, a delayed run can overlap the
// previous window, or someone can trigger the workflow manually between
// scheduled runs. This small file is the guard against all of those.
package ledger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/MALTOisHERE/huginn/internal/fetch"
)

// Entry is one previously published story.
type Entry struct {
	ID     string    `json:"id"`
	SeenAt time.Time `json:"seen_at"`
}

// Load reads the ledger file. A missing file is not an error: it just means
// nothing has been published yet.
func Load(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// Save writes the ledger file, creating its directory if needed.
func Save(path string, entries []Entry) error {
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Set returns the set of IDs currently in the ledger.
func Set(entries []Entry) map[string]bool {
	set := make(map[string]bool, len(entries))
	for _, e := range entries {
		set[e.ID] = true
	}
	return set
}

// FilterUnseen returns only the items whose ID is not already in seen.
func FilterUnseen(items []fetch.Item, seen map[string]bool) []fetch.Item {
	var fresh []fetch.Item
	for _, item := range items {
		if !seen[item.ID()] {
			fresh = append(fresh, item)
		}
	}
	return fresh
}

// Record marks items as published now, and drops entries older than maxAge
// so the file doesn't grow forever (the fetch window is always 7 days, so
// anything older than a few weeks can never cause an overlap again).
func Record(existing []Entry, items []fetch.Item, now time.Time, maxAge time.Duration) []Entry {
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		ids[item.ID()] = true
	}

	kept := make([]Entry, 0, len(existing)+len(items))
	for _, e := range existing {
		if now.Sub(e.SeenAt) <= maxAge && !ids[e.ID] {
			kept = append(kept, e)
		}
	}
	for id := range ids {
		kept = append(kept, Entry{ID: id, SeenAt: now})
	}
	return kept
}
