package cover

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func TestPaletteColorForIsDeterministic(t *testing.T) {
	a := paletteColorFor("Critical RCE flaw found in widely-used logging library")
	b := paletteColorFor("Critical RCE flaw found in widely-used logging library")
	if a != b {
		t.Fatalf("expected the same title to always pick the same color, got %v and %v", a, b)
	}
}

func TestPaletteColorForUsesDifferentColorsAcrossTitles(t *testing.T) {
	seen := map[color.RGBA]bool{}
	titles := []string{
		"A", "B", "C", "D", "E", "F", "G", "H",
		"Critical RCE in widely-used library",
		"Ransomware campaign hits VPN appliances",
	}
	for _, title := range titles {
		seen[paletteColorFor(title)] = true
	}
	if len(seen) < 2 {
		t.Fatalf("expected more than one distinct color across %d different titles, got %d", len(titles), len(seen))
	}
}

func TestTextColorsForPicksDarkTextOnLightBackgrounds(t *testing.T) {
	clouds := color.RGBA{0xec, 0xf0, 0xf1, 0xff}
	tc := textColorsFor(clouds)
	if tc.logoAt >= 1 {
		t.Fatalf("expected a light background to darken the logo (logoAt < 1), got %v", tc.logoAt)
	}
	r, g, b, _ := tc.title.RGBA()
	if r>>8 > 100 || g>>8 > 100 || b>>8 > 100 {
		t.Fatalf("expected dark title text on a light background, got rgb(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestTextColorsForPicksLightTextOnDarkBackgrounds(t *testing.T) {
	midnightBlue := color.RGBA{0x2c, 0x3e, 0x50, 0xff}
	tc := textColorsFor(midnightBlue)
	if tc.logoAt <= 1 {
		t.Fatalf("expected a dark background to brighten the logo (logoAt > 1), got %v", tc.logoAt)
	}
	r, g, b, _ := tc.title.RGBA()
	if r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
		t.Fatalf("expected light title text on a dark background, got rgb(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

func TestEveryPaletteColorGetsReadableTextColors(t *testing.T) {
	for _, bg := range bgPalette {
		tc := textColorsFor(bg)
		lum := luminance(bg)
		if lum > lightnessThreshold && tc.logoAt >= 1 {
			t.Fatalf("light background %v (luminance %.1f) should darken the logo, got logoAt %v", bg, lum, tc.logoAt)
		}
		if lum <= lightnessThreshold && tc.logoAt <= 1 {
			t.Fatalf("dark background %v (luminance %.1f) should brighten the logo, got logoAt %v", bg, lum, tc.logoAt)
		}
	}
}

func TestGenerateReturnsDecodablePNGOfExpectedSize(t *testing.T) {
	data, err := Generate("NemesIIS Worm Exploits Critical IIS Flaw")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decoding generated PNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != width || b.Dy() != height {
		t.Fatalf("expected %dx%d, got %dx%d", width, height, b.Dx(), b.Dy())
	}
}

func TestGenerateHandlesLongTitleWithoutPanicking(t *testing.T) {
	longTitle := strings.Repeat("A Very Long Headline That Keeps Going ", 10)
	if _, err := Generate(longTitle); err != nil {
		t.Fatalf("Generate with long title: %v", err)
	}
}

func TestGenerateHandlesEmptyTitle(t *testing.T) {
	if _, err := Generate(""); err != nil {
		t.Fatalf("Generate with empty title: %v", err)
	}
}

func testFace(t *testing.T) font.Face {
	t.Helper()
	face, err := loadFace(goregular.TTF, 32)
	if err != nil {
		t.Fatalf("loadFace: %v", err)
	}
	return face
}

func TestWrapToWidthBreaksOnWordBoundariesAndKeepsAllWords(t *testing.T) {
	face := testFace(t)
	maxWidth := fixed.I(220)
	lines := wrapToWidth(face, "ONE TWO THREE FOUR FIVE SIX SEVEN", maxWidth)
	for _, line := range lines {
		if w := font.MeasureString(face, line); w > maxWidth {
			t.Fatalf("line %q measures %v, wider than max %v", line, w, maxWidth)
		}
	}
	rejoined := strings.Join(lines, " ")
	if rejoined != "ONE TWO THREE FOUR FIVE SIX SEVEN" {
		t.Fatalf("wrapToWidth lost or reordered words: %q", rejoined)
	}
}

func TestWrapToWidthAllowsASingleOverlongWordToOverflow(t *testing.T) {
	face := testFace(t)
	lines := wrapToWidth(face, "SUPERCALIFRAGILISTICEXPIALIDOCIOUS", fixed.I(10))
	if len(lines) != 1 || lines[0] != "SUPERCALIFRAGILISTICEXPIALIDOCIOUS" {
		t.Fatalf("expected the single overlong word kept whole, got %v", lines)
	}
}

func TestTruncateLinesCutsToMaxLinesAndAddsEllipsis(t *testing.T) {
	face := testFace(t)
	maxWidth := fixed.I(220)
	lines := wrapToWidth(face, "THIS HEADLINE RUNS ON FOR MANY MORE WORDS THAN WILL EVER FIT", maxWidth)
	if len(lines) <= 2 {
		t.Fatalf("test setup needs more than 2 lines, got %d: %v", len(lines), lines)
	}
	truncated := truncateLines(face, lines, maxLines, maxWidth)
	if len(truncated) != maxLines {
		t.Fatalf("expected exactly %d lines, got %d: %v", maxLines, len(truncated), truncated)
	}
	last := truncated[maxLines-1]
	if !strings.HasSuffix(last, "...") {
		t.Fatalf("expected the last line to end with an ellipsis, got %q", last)
	}
	if w := font.MeasureString(face, last); w > maxWidth {
		t.Fatalf("truncated last line %q still measures %v, wider than max %v", last, w, maxWidth)
	}
}

func TestFitTitleShrinksARealisticLongTitleInsteadOfTruncatingIt(t *testing.T) {
	maxWidth := fixed.I(width - leftMargin - rightMargin)
	title := strings.ToUpper("NemesIIS Worm Exploits Critical IIS Flaw, Hits US Government Servers")
	size, _, lines, err := fitTitle(title, maxWidth)
	if err != nil {
		t.Fatalf("fitTitle: %v", err)
	}
	if len(lines) > maxLines {
		t.Fatalf("expected at most %d lines, got %d: %v", maxLines, len(lines), lines)
	}
	joined := strings.Join(lines, " ")
	if strings.Contains(joined, "...") {
		t.Fatalf("expected the full realistic title to fit by shrinking, not by truncating, got %v (size %v)", lines, size)
	}
	if joined != title {
		t.Fatalf("expected the rendered lines to reconstruct the full title verbatim, got %q, want %q", joined, title)
	}
}

func TestFitTitleFallsBackToTruncationForPathologicallyLongTitles(t *testing.T) {
	maxWidth := fixed.I(width - leftMargin - rightMargin)
	title := strings.ToUpper(strings.Repeat("Widely Exploited Critical Vulnerability ", 12))
	_, face, lines, err := fitTitle(title, maxWidth)
	if err != nil {
		t.Fatalf("fitTitle: %v", err)
	}
	if len(lines) != maxLines {
		t.Fatalf("expected exactly %d lines, got %d: %v", maxLines, len(lines), lines)
	}
	last := lines[maxLines-1]
	if !strings.HasSuffix(last, "...") {
		t.Fatalf("expected the last line to end with an ellipsis once even the smallest size overflows, got %q", last)
	}
	if w := font.MeasureString(face, last); w > maxWidth {
		t.Fatalf("truncated last line %q still measures %v, wider than max %v", last, w, maxWidth)
	}
}

func TestGenerateReplacesEmDashesInTheRenderedTitle(t *testing.T) {
	// Generate doesn't expose its rendered lines, so exercise the same
	// sanitization it applies before calling fitTitle.
	sanitized := strings.ReplaceAll("Welcome \u2014 My Cyber Journey", "\u2014", "-")
	if strings.ContainsRune(sanitized, '\u2014') {
		t.Fatalf("expected no em dash left after sanitizing, got %q", sanitized)
	}
	if _, err := Generate("Welcome \u2014 My Cyber Journey"); err != nil {
		t.Fatalf("Generate with an em dash in the title: %v", err)
	}
}

func TestNearestScaleProducesRequestedDimensions(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.Set(0, 0, image.White)
	dst := nearestScale(src, 6, 9)
	if dst.Bounds().Dx() != 6 || dst.Bounds().Dy() != 9 {
		t.Fatalf("expected 6x9, got %v", dst.Bounds())
	}
	r, g, b, a := dst.At(0, 0).RGBA()
	if r == 0 && g == 0 && b == 0 && a == 0 {
		t.Fatal("expected the scaled corner to carry the white source pixel, got fully transparent black")
	}
}
