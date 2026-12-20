package digest

import "testing"

func TestSplitTitleLine(t *testing.T) {
	text := "TITLE: NemesIIS Worm Exploits Critical IIS Flaw\n\n## New CVEs & Patches\n\nBody text."
	title, body := splitTitleLine(text)
	if title != "NemesIIS Worm Exploits Critical IIS Flaw" {
		t.Fatalf("unexpected title: %q", title)
	}
	if body != "## New CVEs & Patches\n\nBody text." {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestSplitTitleLineStripsQuotes(t *testing.T) {
	text := `TITLE: "A Quoted Headline"` + "\n\nBody."
	title, _ := splitTitleLine(text)
	if title != "A Quoted Headline" {
		t.Fatalf("expected quotes stripped, got: %q", title)
	}
}

// Regression guard: if the model ignores the format, callers must get an
// empty title (triggering the deterministic fallback in publish.BuildPost),
// not a broken one.
func TestSplitTitleLineFallsBackWhenMissing(t *testing.T) {
	text := "## New CVEs & Patches\n\nNo title line here."
	title, body := splitTitleLine(text)
	if title != "" {
		t.Fatalf("expected empty title when format is missing, got: %q", title)
	}
	if body != text {
		t.Fatalf("expected body unchanged when no title line, got: %q", body)
	}
}
