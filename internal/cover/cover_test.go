package cover

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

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

func TestWrapBreaksOnWordBoundaries(t *testing.T) {
	lines := wrap("ONE TWO THREE FOUR FIVE SIX SEVEN", 12)
	for _, line := range lines {
		if len(line) > 12 {
			// A single word longer than maxChars is allowed to overflow;
			// none of these test words do.
			t.Fatalf("line exceeds maxChars: %q", line)
		}
	}
	rejoined := strings.Join(lines, " ")
	if rejoined != "ONE TWO THREE FOUR FIVE SIX SEVEN" {
		t.Fatalf("wrap lost or reordered words: %q", rejoined)
	}
}

func TestUpscalePreservesContent(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.Set(0, 0, image.White)
	dst := upscale(src, 3)
	if dst.Bounds().Dx() != 6 || dst.Bounds().Dy() != 6 {
		t.Fatalf("unexpected upscaled size: %v", dst.Bounds())
	}
	r, g, b, a := dst.At(1, 1).RGBA()
	if r == 0 && g == 0 && b == 0 && a == 0 {
		t.Fatal("expected the upscaled block from a white source pixel to be non-transparent")
	}
}
