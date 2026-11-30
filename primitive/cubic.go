package primitive

import (
	"fmt"
	"strings"

	"github.com/fogleman/gg"
	"github.com/golang/freetype/raster"
)

type Cubic struct {
	Worker *Worker
	X1, Y1 float64
	X2, Y2 float64
	X3, Y3 float64
	X4, Y4 float64
	Width  float64
}

func NewRandomCubic(worker *Worker) *Cubic {
	rnd := worker.Rnd
	x1 := rnd.Float64() * float64(worker.W)
	y1 := rnd.Float64() * float64(worker.H)
	x2 := x1 + rnd.Float64()*40 - 20
	y2 := y1 + rnd.Float64()*40 - 20
	x3 := x2 + rnd.Float64()*40 - 20
	y3 := y2 + rnd.Float64()*40 - 20
	x4 := x3 + rnd.Float64()*40 - 20
	y4 := y3 + rnd.Float64()*40 - 20
	width := 1.0 / 2
	c := &Cubic{worker, x1, y1, x2, y2, x3, y3, x4, y4, width}
	c.Mutate()
	return c
}

func (c *Cubic) Draw(dc *gg.Context, scale float64) {
	dc.MoveTo(c.X1, c.Y1)
	dc.CubicTo(c.X2, c.Y2, c.X3, c.Y3, c.X4, c.Y4)
	dc.SetLineWidth(c.Width * scale)
	dc.Stroke()
}

func (c *Cubic) SVG(attrs string) string {
	// TODO: this is a little silly
	attrs = strings.Replace(attrs, "fill", "stroke", -1)
	return fmt.Sprintf(
		"<path %s fill=\"none\" d=\"M %f %f C %f %f, %f %f, %f %f\" stroke-width=\"%f\" />",
		attrs, c.X1, c.Y1, c.X2, c.Y2, c.X3, c.Y3, c.X4, c.Y4, c.Width)
}

func (c *Cubic) Copy() Shape {
	a := *c
	return &a
}

func (c *Cubic) Mutate() {
	const m = 16
	w := c.Worker.W
	h := c.Worker.H
	rnd := c.Worker.Rnd
	for {
		switch rnd.Intn(5) {
		case 0:
			c.X1 = clamp(c.X1+rnd.NormFloat64()*16, -m, float64(w-1+m))
			c.Y1 = clamp(c.Y1+rnd.NormFloat64()*16, -m, float64(h-1+m))
		case 1:
			c.X2 = clamp(c.X2+rnd.NormFloat64()*16, -m, float64(w-1+m))
			c.Y2 = clamp(c.Y2+rnd.NormFloat64()*16, -m, float64(h-1+m))
		case 2:
			c.X3 = clamp(c.X3+rnd.NormFloat64()*16, -m, float64(w-1+m))
			c.Y3 = clamp(c.Y3+rnd.NormFloat64()*16, -m, float64(h-1+m))
		case 3:
			c.X4 = clamp(c.X4+rnd.NormFloat64()*16, -m, float64(w-1+m))
			c.Y4 = clamp(c.Y4+rnd.NormFloat64()*16, -m, float64(h-1+m))
		case 4:
			c.Width = clamp(c.Width+rnd.NormFloat64(), 1, 16)
		}
		if c.Valid() {
			break
		}
	}
}

func (c *Cubic) Valid() bool {
	dx12 := int(c.X1 - c.X2)
	dy12 := int(c.Y1 - c.Y2)
	dx34 := int(c.X3 - c.X4)
	dy34 := int(c.Y3 - c.Y4)
	dx14 := int(c.X1 - c.X4)
	dy14 := int(c.Y1 - c.Y4)
	d12 := dx12*dx12 + dy12*dy12
	d34 := dx34*dx34 + dy34*dy34
	d14 := dx14*dx14 + dy14*dy14
	return d14 > d12 && d14 > d34
}

func (c *Cubic) Rasterize() []Scanline {
	var path raster.Path
	// freetype/raster cannot stroke cubic segments, so flatten the curve
	// into line segments exactly like gg.Context.CubicTo does for Draw
	points := gg.CubicBezier(c.X1, c.Y1, c.X2, c.Y2, c.X3, c.Y3, c.X4, c.Y4)
	path.Start(points[0].Fixed())
	previous := points[0].Fixed()
	for _, p := range points[1:] {
		f := p.Fixed()
		if f == previous {
			continue
		}
		previous = f
		path.Add1(f)
	}
	width := fix(c.Width)
	return strokePath(c.Worker, path, width, raster.RoundCapper, raster.RoundJoiner)
}
