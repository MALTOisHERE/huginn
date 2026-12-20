package digest

import (
	"context"
	"testing"
	"time"

	"github.com/MALTOisHERE/huginn/internal/fetch"
	"github.com/MALTOisHERE/huginn/internal/llm"
)

// fakeProvider is a scripted llm.Provider: the first Complete call returns
// draftResp, the second returns reviseResp. Generate makes exactly two
// calls (draft, then revise), so this is simpler than matching on the
// prompt text.
type fakeProvider struct {
	calls     int
	responses []llm.Response
}

func (f *fakeProvider) Complete(ctx context.Context, system, user string) (llm.Response, error) {
	resp := f.responses[f.calls]
	f.calls++
	return resp, nil
}

func TestSplitHeaderLines(t *testing.T) {
	text := "TITLE: NemesIIS Worm Exploits Critical IIS Flaw\n" +
		"DESCRIPTION: A worm is exploiting a critical IIS flaw across government servers.\n\n" +
		"## New CVEs & Patches\n\nBody text."
	title, description, body := splitHeaderLines(text)
	if title != "NemesIIS Worm Exploits Critical IIS Flaw" {
		t.Fatalf("unexpected title: %q", title)
	}
	if description != "A worm is exploiting a critical IIS flaw across government servers." {
		t.Fatalf("unexpected description: %q", description)
	}
	if body != "## New CVEs & Patches\n\nBody text." {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestSplitHeaderLinesStripsQuotes(t *testing.T) {
	text := `TITLE: "A Quoted Headline"` + "\n" + `DESCRIPTION: "A quoted description."` + "\n\nBody."
	title, description, _ := splitHeaderLines(text)
	if title != "A Quoted Headline" {
		t.Fatalf("expected quotes stripped from title, got: %q", title)
	}
	if description != "A quoted description." {
		t.Fatalf("expected quotes stripped from description, got: %q", description)
	}
}

// Regression guard: if the model ignores the format, callers must get back
// empty title/description (triggering the deterministic fallbacks in
// publish.BuildPost), not a broken one.
func TestSplitHeaderLinesFallsBackWhenMissing(t *testing.T) {
	text := "## New CVEs & Patches\n\nNo title line here."
	title, description, body := splitHeaderLines(text)
	if title != "" || description != "" {
		t.Fatalf("expected empty title/description when format is missing, got %q / %q", title, description)
	}
	if body != text {
		t.Fatalf("expected body unchanged when no title line, got: %q", body)
	}
}

func TestSplitHeaderLinesTitleOnlyNoDescription(t *testing.T) {
	text := "TITLE: Just A Title\n\n## Section\n\nBody."
	title, description, body := splitHeaderLines(text)
	if title != "Just A Title" {
		t.Fatalf("unexpected title: %q", title)
	}
	if description != "" {
		t.Fatalf("expected empty description when model skipped it, got: %q", description)
	}
	if body != "## Section\n\nBody." {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestGenerateSumsUsageAcrossDraftAndRevise(t *testing.T) {
	provider := &fakeProvider{responses: []llm.Response{
		{Text: "TITLE: Draft\nDESCRIPTION: Draft desc\n\nDraft body.", InputTokens: 1000, OutputTokens: 200},
		{Text: "TITLE: Final\nDESCRIPTION: Final desc\n\nFinal body.", InputTokens: 1200, OutputTokens: 150},
	}}

	items := []fetch.Item{{Source: "test", Title: "An item", URL: "https://example.com", Published: time.Now(), FullText: "content"}}
	result, err := Generate(context.Background(), provider, items, time.Now().AddDate(0, 0, -7), time.Now())
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if provider.calls != 2 {
		t.Fatalf("expected exactly 2 provider calls (draft, revise), got %d", provider.calls)
	}
	if result.Title != "Final" || result.Description != "Final desc" || result.Body != "Final body." {
		t.Fatalf("expected the revise pass's output, got %+v", result)
	}
	if result.InputTokens != 2200 || result.OutputTokens != 350 {
		t.Fatalf("expected usage summed across both calls, got input=%d output=%d", result.InputTokens, result.OutputTokens)
	}
}
