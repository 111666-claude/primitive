package primitive

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

func uniformTarget(w, h int, c Color) *image.RGBA {
	return uniformRGBA(image.Rect(0, 0, w, h), c.NRGBA())
}

func fullScanlines(w, h int) []Scanline {
	var lines []Scanline
	for y := 0; y < h; y++ {
		lines = append(lines, Scanline{y, 0, w - 1, 0xffff})
	}
	return lines
}

func TestParsePalette(t *testing.T) {
	p, err := ParsePalette("ff0000, 00ff00, #0000ff")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p) != 3 {
		t.Fatalf("expected 3 colors, got %d", len(p))
	}
	if p[0] != (Color{255, 0, 0, 255}) || p[2] != (Color{0, 0, 255, 255}) {
		t.Fatalf("unexpected colors: %v", p)
	}

	for _, s := range []string{"", " ", " , ,", "ff", "zzzzzz", "ff0000,xyz"} {
		if _, err := ParsePalette(s); err == nil {
			t.Errorf("expected error for %q, got nil", s)
		}
	}
}

func TestComputePaletteColorTwoColors(t *testing.T) {
	// red target on white background: red must beat blue, even at half alpha
	target := uniformTarget(8, 8, Color{255, 0, 0, 255})
	current := uniformTarget(8, 8, Color{255, 255, 255, 255})
	palette := []Color{{0, 0, 255, 255}, {255, 0, 0, 255}}
	lines := fullScanlines(8, 8)

	for _, alpha := range []int{255, 128} {
		c := computePaletteColor(target, current, lines, alpha, palette)
		if c != (Color{255, 0, 0, alpha}) {
			t.Errorf("alpha=%d: expected red, got %v", alpha, c)
		}
	}
}

func TestComputePaletteColorTwoColorsBlended(t *testing.T) {
	// target is white blended 50% toward red; with alpha=128 the red
	// candidate reproduces it exactly, blue does not
	target := uniformTarget(8, 8, Color{255, 127, 127, 255})
	current := uniformTarget(8, 8, Color{255, 255, 255, 255})
	palette := []Color{{0, 0, 255, 255}, {255, 0, 0, 255}}
	c := computePaletteColor(target, current, fullScanlines(8, 8), 128, palette)
	if c != (Color{255, 0, 0, 128}) {
		t.Errorf("expected red, got %v", c)
	}
}

func TestComputePaletteColorSingleColor(t *testing.T) {
	target := uniformTarget(8, 8, Color{10, 200, 90, 255})
	current := uniformTarget(8, 8, Color{255, 255, 255, 255})
	palette := []Color{{0, 128, 0, 255}}

	// full-coverage scanlines
	c := computePaletteColor(target, current, fullScanlines(8, 8), 200, palette)
	if c != (Color{0, 128, 0, 200}) {
		t.Errorf("expected palette color with shape alpha, got %v", c)
	}

	// semi-transparent scanline coverage
	lines := []Scanline{{0, 0, 7, 0x8000}, {1, 0, 7, 0x4000}}
	c = computePaletteColor(target, current, lines, 128, palette)
	if c != (Color{0, 128, 0, 128}) {
		t.Errorf("expected palette color with shape alpha, got %v", c)
	}

	// empty coverage still yields a palette color
	c = computePaletteColor(target, current, nil, 128, palette)
	if c != (Color{0, 128, 0, 128}) {
		t.Errorf("expected palette color with shape alpha, got %v", c)
	}
}

func TestModelAddWithPalette(t *testing.T) {
	// 16x16 red target, white background, red/blue palette
	target := uniformTarget(16, 16, Color{255, 0, 0, 255})
	model := NewModel(target, Color{255, 255, 255, 255}, 16, 1)
	model.SetPalette([]Color{{0, 0, 255, 255}, {255, 0, 0, 255}})

	shape := &Rectangle{Worker: model.Workers[0], X1: 0, Y1: 0, X2: 15, Y2: 15}
	model.Add(shape, 128)

	// recorded color comes from the palette and keeps the shape alpha
	if got := model.Colors[0]; got != (Color{255, 0, 0, 128}) {
		t.Fatalf("recorded color: expected {255 0 0 128}, got %v", got)
	}

	// raster result is the palette color blended over the background
	i := model.Current.PixOffset(8, 8)
	r, g, b := model.Current.Pix[i], model.Current.Pix[i+1], model.Current.Pix[i+2]
	if r != 255 || g < 126 || g > 128 || b < 126 || b > 128 {
		t.Errorf("raster pixel: expected ~(255,127,127), got (%d,%d,%d)", r, g, b)
	}

	// SVG uses the same recorded color
	svg := model.SVG()
	if !strings.Contains(svg, `fill="#ff0000"`) {
		t.Errorf("SVG missing palette color:\n%s", svg)
	}
	opacity := fmt.Sprintf(`fill-opacity="%f"`, float64(128)/255)
	if !strings.Contains(svg, opacity) {
		t.Errorf("SVG missing shape opacity %s:\n%s", opacity, svg)
	}
}

func TestModelWorkerAndModelAgree(t *testing.T) {
	// candidate evaluation (worker) and final commit (model) must select
	// the same color for the same shape
	target := uniformTarget(16, 16, Color{255, 0, 0, 255})
	model := NewModel(target, Color{255, 255, 255, 255}, 16, 1)
	model.SetPalette([]Color{{0, 0, 255, 255}, {255, 0, 0, 255}})

	worker := model.Workers[0]
	worker.Init(model.Current, model.Score)
	shape := &Rectangle{Worker: worker, X1: 2, Y1: 2, X2: 13, Y2: 13}
	lines := shape.Rasterize()

	wc := worker.computeColor(lines, 128)
	mc := model.computeColor(lines, 128)
	if wc != mc {
		t.Errorf("worker picked %v but model picked %v", wc, mc)
	}
}

func TestModelAddWithoutPalette(t *testing.T) {
	// original free-color behavior is preserved when no palette is set
	target := uniformTarget(16, 16, Color{10, 20, 30, 255})
	model := NewModel(target, Color{255, 255, 255, 255}, 16, 1)

	shape := &Rectangle{Worker: model.Workers[0], X1: 0, Y1: 0, X2: 15, Y2: 15}
	model.Add(shape, 255)

	if got := model.Colors[0]; got != (Color{10, 20, 30, 255}) {
		t.Errorf("recorded color: expected {10 20 30 255}, got %v", got)
	}
}
