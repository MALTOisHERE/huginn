// Package cover draws a deterministic post banner: no AI image model, no
// extra API key, no extra cost, and nothing that can fail or refuse. A dark,
// saturated background picked per post from a small curated palette, the
// site's own logo bleeding faintly off the right edge, and the post title in
// a real anti-aliased bold font.
package cover

import (
	"bytes"
	_ "embed"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	width  = 1200
	height = 630

	leftMargin  = 100
	rightMargin = 140
	maxLines    = 2

	titleSize    = 62
	eyebrowSize  = 18
	footerSize   = 16
	titleLineGap = 1.16

	logoSize       = 780
	logoRightCrop  = 220 // how far the logo's right edge sits past the canvas edge
	logoOpacity    = 0.10
	logoBrightness = 1.8 // lightens the grayscaled logo so it reads against the dark background
)

var (
	// accentColor, titleColor and footerColor are fixed regardless of the
	// chosen background: every bgPalette entry is dark and saturated enough
	// for near-white text to stay readable on top of it.
	accentColor = color.RGBA{0xff, 0xff, 0xff, 0xff}
	titleColor  = color.NRGBA{0xff, 0xff, 0xff, 0xf2}
	footerColor = color.NRGBA{0xff, 0xff, 0xff, 0x66}
)

// bgPalette is a small set of dark, saturated colors (the Flat UI Colors
// palette, the same family hugo-theme-stack's own accent color comes from)
// used as the banner background. One is picked per post, deterministically
// from the title, so repeated runs for the same post don't change color but
// different posts stand out from each other at a glance.
var bgPalette = []color.RGBA{
	{0x2c, 0x3e, 0x50, 0xff}, // Midnight Blue
	{0x8e, 0x44, 0xad, 0xff}, // Wisteria
	{0x16, 0xa0, 0x85, 0xff}, // Green Sea
	{0xc0, 0x39, 0x2b, 0xff}, // Pomegranate
	{0xd3, 0x54, 0x00, 0xff}, // Pumpkin
	{0x29, 0x80, 0xb9, 0xff}, // Belize Hole
	{0x27, 0xae, 0x60, 0xff}, // Nephritis
	{0x2c, 0x2c, 0x54, 0xff}, // Deep Indigo
}

// paletteColorFor deterministically picks a bgPalette entry for a title, via
// a simple non-cryptographic hash: same title always gives the same color.
func paletteColorFor(title string) color.RGBA {
	h := fnv.New32a()
	h.Write([]byte(title))
	return bgPalette[h.Sum32()%uint32(len(bgPalette))]
}

//go:embed assets/malto-logo.png
var logoPNG []byte

const eyebrowText = "SECURITY DIGEST"

// Generate renders a 1200x630 PNG banner for the given post title.
func Generate(title string) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{paletteColorFor(title)}, image.Point{}, draw.Src)

	if err := drawLogoWatermark(img); err != nil {
		return nil, err
	}

	titleFace, err := loadFace(gobold.TTF, titleSize)
	if err != nil {
		return nil, err
	}
	eyebrowFace, err := loadFace(gobold.TTF, eyebrowSize)
	if err != nil {
		return nil, err
	}
	footerFace, err := loadFace(goregular.TTF, footerSize)
	if err != nil {
		return nil, err
	}

	maxWidth := fixed.I(width - leftMargin - rightMargin)
	lines := wrapToWidth(titleFace, strings.ToUpper(title), maxWidth)
	if len(lines) > maxLines {
		lines = truncateLines(titleFace, lines, maxLines, maxWidth)
	}

	titleSizeF := float64(titleSize)
	lineHeight := int(titleSizeF * titleLineGap)
	ruleGap := 24
	ruleHeight := 4
	eyebrowHeight := eyebrowSize

	blockHeight := eyebrowHeight + ruleGap + ruleHeight + ruleGap + len(lines)*lineHeight
	top := height/2 - blockHeight/2

	eyebrowBaseline := top + eyebrowHeight
	drawLeftText(img, eyebrowFace, eyebrowText, leftMargin, eyebrowBaseline, accentColor)

	ruleY := top + eyebrowHeight + ruleGap
	draw.Draw(img, image.Rect(leftMargin, ruleY, leftMargin+48, ruleY+ruleHeight), &image.Uniform{accentColor}, image.Point{}, draw.Src)

	titleTop := ruleY + ruleHeight + ruleGap
	for i, line := range lines {
		baseline := titleTop + i*lineHeight + int(titleSizeF*0.85)
		drawLeftText(img, titleFace, line, leftMargin, baseline, titleColor)
	}

	drawRightText(img, footerFace, "blog.malto.icu", width-leftMargin, height-48, footerColor)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func loadFace(ttf []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

// wrapToWidth greedily breaks text into lines that each measure at most
// maxWidth in the given face, breaking only on word boundaries.
func wrapToWidth(face font.Face, text string, maxWidth fixed.Int26_6) []string {
	words := strings.Fields(text)
	var lines []string
	var cur string
	for _, w := range words {
		candidate := w
		if cur != "" {
			candidate = cur + " " + w
		}
		if font.MeasureString(face, candidate) > maxWidth && cur != "" {
			lines = append(lines, cur)
			cur = w
		} else {
			cur = candidate
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// truncateLines cuts lines down to maxLines, trimming the last line (word by
// word, then rune by rune) until it plus "..." fits within maxWidth.
func truncateLines(face font.Face, lines []string, maxLines int, maxWidth fixed.Int26_6) []string {
	lines = lines[:maxLines]
	last := lines[maxLines-1]
	for last != "" && font.MeasureString(face, last+"...") > maxWidth {
		if idx := strings.LastIndex(last, " "); idx >= 0 {
			last = last[:idx]
			continue
		}
		r := []rune(last)
		last = string(r[:len(r)-1])
	}
	lines[maxLines-1] = last + "..."
	return lines
}

func drawLeftText(dst *image.RGBA, face font.Face, text string, x, baseline int, col color.Color) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(text)
}

func drawRightText(dst *image.RGBA, face font.Face, text string, rightX, baseline int, col color.Color) {
	w := font.MeasureString(face, text).Ceil()
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(rightX-w, baseline),
	}
	d.DrawString(text)
}

// drawLogoWatermark composites a large, grayscaled, low-opacity copy of the
// site logo bled off the right edge of the banner, matching the cover
// prototype approved for the blog redesign.
func drawLogoWatermark(dst *image.RGBA) error {
	src, err := png.Decode(bytes.NewReader(logoPNG))
	if err != nil {
		return err
	}
	scaled := nearestScale(src, logoSize, logoSize)

	left := width - (logoSize - logoRightCrop)
	top := height/2 - logoSize/2

	for y := 0; y < logoSize; y++ {
		for x := 0; x < logoSize; x++ {
			dx, dy := left+x, top+y
			if dx < 0 || dx >= width || dy < 0 || dy >= height {
				continue
			}
			r, g, b, a := scaled.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			// Un-premultiply, convert to grayscale luminance, then
			// brighten so it reads against the dark background.
			r8, g8, b8 := float64(r>>8), float64(g>>8), float64(b>>8)
			gray := 0.299*r8 + 0.587*g8 + 0.114*b8
			gray = gray * logoBrightness
			if gray > 255 {
				gray = 255
			}
			// coverage is how solid this source pixel is (the logo's own
			// alpha, e.g. anti-aliased edges); alpha is how strongly it
			// blends into the background. Blend by hand, against the
			// background pixel already there, and always write back fully
			// opaque: dst.Set would otherwise leave a partially transparent
			// pixel, and this image's premultiplied RGBA gets PNG-encoded
			// by copying its raw (premultiplied) bytes as if they were
			// straight alpha, corrupting any non-opaque pixel on export.
			coverage := float64(a>>8) / 255
			alpha := coverage * logoOpacity
			dr, dg, db, _ := dst.At(dx, dy).RGBA()
			outR := gray*alpha + float64(dr>>8)*(1-alpha)
			outG := gray*alpha + float64(dg>>8)*(1-alpha)
			outB := gray*alpha + float64(db>>8)*(1-alpha)
			dst.Set(dx, dy, color.RGBA{uint8(outR), uint8(outG), uint8(outB), 0xff})
		}
	}
	return nil
}

func nearestScale(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := b.Min.Y + y*b.Dy()/h
		for x := 0; x < w; x++ {
			sx := b.Min.X + x*b.Dx()/w
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
