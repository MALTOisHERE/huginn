// Package cover draws a deterministic post banner: no AI image model, no
// extra API key, no extra cost, and nothing that can fail or refuse. A dark
// background, an accent bar, and the post title in a blocky bitmap font,
// matching the blog's security/terminal branding.
package cover

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const (
	width  = 1200
	height = 630

	accentBarHeight = 10
	titleScale      = 5
	eyebrowScale    = 2
	maxLineChars    = 28
	maxLines        = 3
)

var (
	bgColor     = color.RGBA{0x0b, 0x12, 0x20, 0xff}
	accentColor = color.RGBA{0x34, 0xd3, 0x99, 0xff}
	titleColor  = color.RGBA{0xe6, 0xf1, 0xff, 0xff}
)

const eyebrowText = "SECURITY DIGEST"

// Generate renders a 1200x630 PNG banner for the given post title.
func Generate(title string) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{bgColor}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, width, accentBarHeight), &image.Uniform{accentColor}, image.Point{}, draw.Src)

	lines := wrap(strings.ToUpper(title), maxLineChars)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] += "..."
	}
	lineHeight := 13*titleScale + 14

	eyebrowY := height/2 - (len(lines)*lineHeight)/2 - 50
	drawText(img, eyebrowText, eyebrowY, accentColor, eyebrowScale)

	startY := height/2 - (len(lines)*lineHeight)/2 + lineHeight/2
	for i, line := range lines {
		drawText(img, line, startY+i*lineHeight, titleColor, titleScale)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// wrap greedily breaks text into lines of at most maxChars, breaking only
// on word boundaries.
func wrap(text string, maxChars int) []string {
	words := strings.Fields(text)
	var lines []string
	var cur string
	for _, w := range words {
		candidate := w
		if cur != "" {
			candidate = cur + " " + w
		}
		if len(candidate) > maxChars && cur != "" {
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

// drawText renders text at 1x with basicfont, upscales it by nearest
// neighbor pixel replication, and composites it horizontally centered with
// its vertical center at centerY.
func drawText(dst *image.RGBA, text string, centerY int, col color.Color, scale int) {
	if text == "" {
		return
	}
	layer := renderText1x(text, col)
	if scale > 1 {
		layer = upscale(layer, scale)
	}
	b := layer.Bounds()
	x := (width - b.Dx()) / 2
	y := centerY - b.Dy()/2
	draw.Draw(dst, image.Rect(x, y, x+b.Dx(), y+b.Dy()), layer, image.Point{}, draw.Over)
}

func renderText1x(text string, col color.Color) *image.RGBA {
	w := font.MeasureString(basicfont.Face7x13, text).Ceil()
	img := image.NewRGBA(image.Rect(0, 0, w, 13))
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: basicfont.Face7x13,
		Dot:  fixed.P(0, 10),
	}
	d.DrawString(text)
	return img
}

func upscale(src *image.RGBA, factor int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*factor, b.Dy()*factor))
	for y := 0; y < dst.Bounds().Dy(); y++ {
		for x := 0; x < dst.Bounds().Dx(); x++ {
			dst.Set(x, y, src.At(b.Min.X+x/factor, b.Min.Y+y/factor))
		}
	}
	return dst
}
