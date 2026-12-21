package cover

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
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

func TestGenerateProducesExactlyMaxLinesForALongTitle(t *testing.T) {
	face, err := loadFace(gobold.TTF, titleSize)
	if err != nil {
		t.Fatalf("loadFace: %v", err)
	}
	maxWidth := fixed.I(width - leftMargin - rightMargin)
	lines := wrapToWidth(face, strings.ToUpper(strings.Repeat("Widely Exploited Critical Vulnerability ", 6)), maxWidth)
	if len(lines) <= maxLines {
		t.Fatalf("test title should wrap past %d lines, got %d", maxLines, len(lines))
	}
	lines = truncateLines(face, lines, maxLines, maxWidth)
	if len(lines) != maxLines {
		t.Fatalf("expected Generate's own wrap+truncate pipeline to settle on %d lines, got %d", maxLines, len(lines))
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
