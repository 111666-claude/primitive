package primitive

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/fogleman/gg"
)

func newCubicTestWorker(w, h int) *Worker {
	target := image.NewRGBA(image.Rect(0, 0, w, h))
	return NewWorker(target)
}

// fixed control points: endpoints on the horizontal chord y=40,
// both middle control points pulled up to y=4
func newFixedCubic(worker *Worker) *Cubic {
	return &Cubic{worker, 4, 40, 16, 4, 48, 4, 60, 40, 3}
}

func coveredBy(lines []Scanline, x, y int) bool {
	for _, line := range lines {
		if line.Y == y && line.X1 <= x && x <= line.X2 {
			return true
		}
	}
	return false
}

func checkLinesInBounds(t *testing.T, lines []Scanline, w, h int) {
	t.Helper()
	for _, line := range lines {
		if line.Y < 0 || line.Y >= h {
			t.Fatalf("scanline y=%d out of bounds [0,%d)", line.Y, h)
		}
		if line.X1 < 0 || line.X2 >= w {
			t.Fatalf("scanline x=[%d,%d] out of bounds [0,%d)", line.X1, line.X2, w)
		}
		if line.X1 > line.X2 {
			t.Fatalf("scanline x range inverted: [%d,%d]", line.X1, line.X2)
		}
	}
}

func TestCubicRasterizeEndpointsAndBend(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	c := newFixedCubic(worker)
	lines := c.Rasterize()
	if len(lines) == 0 {
		t.Fatal("expected non-empty rasterization")
	}
	checkLinesInBounds(t, lines, 64, 64)

	// endpoints of the curve are covered (round caps)
	if !coveredBy(lines, 4, 40) {
		t.Error("start point (4,40) not covered")
	}
	if !coveredBy(lines, 60, 40) {
		t.Error("end point (60,40) not covered")
	}

	// midpoint of the curve at t=0.5: (P1+3P2+3P3+P4)/8 = (32,13)
	if !coveredBy(lines, 32, 13) {
		t.Error("curve midpoint (32,13) not covered")
	}

	// chord midpoint (32,40) must be empty: the stroke bends away from it
	if coveredBy(lines, 32, 40) {
		t.Error("chord midpoint (32,40) covered; curve is not bending")
	}
}

func TestCubicDrawMatchesRaster(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	c := newFixedCubic(worker)
	dc := gg.NewContext(64, 64)
	dc.SetRGB(1, 1, 1)
	c.Draw(dc, 1)
	im := dc.Image()
	for _, p := range [][2]int{{4, 40}, {60, 40}, {32, 13}} {
		_, _, _, a := im.At(p[0], p[1]).RGBA()
		if a == 0 {
			t.Errorf("Draw left no pixel at (%d,%d)", p[0], p[1])
		}
	}
	_, _, _, a := im.At(32, 40).RGBA()
	if a != 0 {
		t.Error("Draw painted chord midpoint (32,40); curve is not bending")
	}
}

func TestCubicSVG(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	c := newFixedCubic(worker)
	svg := c.SVG(`fill="#112233" fill-opacity="0.500000"`)
	for _, want := range []string{
		`stroke="#112233"`,
		`stroke-opacity="0.500000"`,
		`fill="none"`,
		`d="M 4.000000 40.000000 C 16.000000 4.000000, 48.000000 4.000000, 60.000000 40.000000"`,
		`stroke-width="3.000000"`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing %q:\n%s", want, svg)
		}
	}
}

func TestCubicOutOfBoundsAndThinStroke(t *testing.T) {
	worker := newCubicTestWorker(64, 48)
	// control points far outside the canvas on every side, thin stroke
	c := &Cubic{worker, -30, -20, 90, -10, -40, 70, 90, 60, 1}
	lines := c.Rasterize()
	if len(lines) == 0 {
		t.Fatal("expected non-empty rasterization for cross-canvas curve")
	}
	checkLinesInBounds(t, lines, 64, 48)
}

func TestCubicValid(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	c := newFixedCubic(worker)
	if !c.Valid() {
		t.Error("fixed cubic should be valid")
	}
	// degenerate: all control points coincident
	d := &Cubic{worker, 10, 10, 10, 10, 10, 10, 10, 10, 1}
	if d.Valid() {
		t.Error("degenerate cubic (all points equal) should be invalid")
	}
}

func TestCubicMutateTerminates(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	done := make(chan *Cubic, 1)
	go func() {
		// start from a fully degenerate shape and mutate repeatedly
		c := &Cubic{worker, 10, 10, 10, 10, 10, 10, 10, 10, 1}
		for i := 0; i < 1000; i++ {
			c.Mutate()
		}
		done <- c
	}()
	select {
	case c := <-done:
		if !c.Valid() {
			t.Error("shape invalid after mutation")
		}
		const m = 16
		for i, p := range [][2]float64{
			{c.X1, c.Y1}, {c.X2, c.Y2}, {c.X3, c.Y3}, {c.X4, c.Y4},
		} {
			if p[0] < -m || p[0] > float64(worker.W-1+m) ||
				p[1] < -m || p[1] > float64(worker.H-1+m) {
				t.Errorf("control point %d (%f,%f) escaped clamped bounds", i, p[0], p[1])
			}
		}
		if c.Width < 1 || c.Width > 16 {
			t.Errorf("width %f outside [1,16]", c.Width)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Mutate did not terminate (possible infinite loop)")
	}
}

func TestCubicCopy(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	c := newFixedCubic(worker)
	a := c.Copy().(*Cubic)
	a.X1 += 10
	a.Width += 5
	if c.X1 != 4 || c.Width != 3 {
		t.Error("mutating the copy modified the original")
	}
}

func TestNewRandomCubic(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	for i := 0; i < 100; i++ {
		c := NewRandomCubic(worker)
		if !c.Valid() {
			t.Fatal("random cubic is invalid")
		}
		checkLinesInBounds(t, c.Rasterize(), 64, 64)
	}
}

func TestCubicRandomState(t *testing.T) {
	worker := newCubicTestWorker(64, 64)
	worker.Init(image.NewRGBA(image.Rect(0, 0, 64, 64)), 1)
	state := worker.RandomState(ShapeTypeCubic, 128)
	if _, ok := state.Shape.(*Cubic); !ok {
		t.Fatalf("RandomState(ShapeTypeCubic) returned %T, want *Cubic", state.Shape)
	}
}
