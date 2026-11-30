package primitive

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Shape type tags used in snapshots. They are intentionally stable strings,
// independent of the Go type names, so snapshots survive refactoring.
const (
	snapshotShapeTriangle         = "triangle"
	snapshotShapeRectangle        = "rectangle"
	snapshotShapeEllipse          = "ellipse"
	snapshotShapeCircle           = "circle"
	snapshotShapeRotatedRectangle = "rotated_rectangle"
	snapshotShapeQuadratic        = "quadratic"
	snapshotShapeRotatedEllipse   = "rotated_ellipse"
	snapshotShapePolygon          = "polygon"
)

// snapshotShapeHeader is used to peek at the shape type before decoding the
// rest of the fields.
type snapshotShapeHeader struct {
	Type string `json:"type"`
}

type snapshotTriangle struct {
	Type string `json:"type"`
	X1   int    `json:"x1"`
	Y1   int    `json:"y1"`
	X2   int    `json:"x2"`
	Y2   int    `json:"y2"`
	X3   int    `json:"x3"`
	Y3   int    `json:"y3"`
}

type snapshotRectangle struct {
	Type string `json:"type"`
	X1   int    `json:"x1"`
	Y1   int    `json:"y1"`
	X2   int    `json:"x2"`
	Y2   int    `json:"y2"`
}

type snapshotEllipse struct {
	Type   string `json:"type"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Rx     int    `json:"rx"`
	Ry     int    `json:"ry"`
	Circle bool   `json:"circle"`
}

type snapshotRotatedRectangle struct {
	Type  string `json:"type"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	Sx    int    `json:"sx"`
	Sy    int    `json:"sy"`
	Angle int    `json:"angle"`
}

type snapshotQuadratic struct {
	Type  string  `json:"type"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	X2    float64 `json:"x2"`
	Y2    float64 `json:"y2"`
	X3    float64 `json:"x3"`
	Y3    float64 `json:"y3"`
	Width float64 `json:"width"`
}

type snapshotRotatedEllipse struct {
	Type  string  `json:"type"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Rx    float64 `json:"rx"`
	Ry    float64 `json:"ry"`
	Angle float64 `json:"angle"`
}

type snapshotPolygon struct {
	Type   string    `json:"type"`
	Order  int       `json:"order"`
	Convex bool      `json:"convex"`
	X      []float64 `json:"x"`
	Y      []float64 `json:"y"`
}

func encodeSnapshotShape(shape Shape) (json.RawMessage, error) {
	switch s := shape.(type) {
	case *Triangle:
		return json.Marshal(snapshotTriangle{
			Type: snapshotShapeTriangle,
			X1:   s.X1, Y1: s.Y1,
			X2: s.X2, Y2: s.Y2,
			X3: s.X3, Y3: s.Y3,
		})
	case *Rectangle:
		return json.Marshal(snapshotRectangle{
			Type: snapshotShapeRectangle,
			X1:   s.X1, Y1: s.Y1,
			X2: s.X2, Y2: s.Y2,
		})
	case *Ellipse:
		typ := snapshotShapeEllipse
		if s.Circle {
			typ = snapshotShapeCircle
		}
		return json.Marshal(snapshotEllipse{
			Type: typ, X: s.X, Y: s.Y, Rx: s.Rx, Ry: s.Ry, Circle: s.Circle,
		})
	case *RotatedRectangle:
		return json.Marshal(snapshotRotatedRectangle{
			Type: snapshotShapeRotatedRectangle,
			X:    s.X, Y: s.Y, Sx: s.Sx, Sy: s.Sy, Angle: s.Angle,
		})
	case *Quadratic:
		return json.Marshal(snapshotQuadratic{
			Type: snapshotShapeQuadratic,
			X1:   s.X1, Y1: s.Y1,
			X2: s.X2, Y2: s.Y2,
			X3: s.X3, Y3: s.Y3,
			Width: s.Width,
		})
	case *RotatedEllipse:
		return json.Marshal(snapshotRotatedEllipse{
			Type: snapshotShapeRotatedEllipse,
			X:    s.X, Y: s.Y, Rx: s.Rx, Ry: s.Ry, Angle: s.Angle,
		})
	case *Polygon:
		if s.Order < 3 || len(s.X) != s.Order || len(s.Y) != s.Order {
			return nil, fmt.Errorf("polygon order %d does not match %d x and %d y coordinates",
				s.Order, len(s.X), len(s.Y))
		}
		x := make([]float64, s.Order)
		y := make([]float64, s.Order)
		copy(x, s.X)
		copy(y, s.Y)
		return json.Marshal(snapshotPolygon{
			Type:  snapshotShapePolygon,
			Order: s.Order, Convex: s.Convex,
			X: x, Y: y,
		})
	case nil:
		return nil, fmt.Errorf("shape is nil")
	default:
		return nil, fmt.Errorf("unsupported shape type %T", shape)
	}
}

func decodeSnapshotShape(raw json.RawMessage, worker *Worker, w, h int) (Shape, error) {
	var header snapshotShapeHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, err
	}
	switch header.Type {
	case snapshotShapeTriangle:
		var s snapshotTriangle
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoords(w, h, s.X1, s.Y1, s.X2, s.Y2, s.X3, s.Y3); err != nil {
			return nil, err
		}
		return &Triangle{worker, s.X1, s.Y1, s.X2, s.Y2, s.X3, s.Y3}, nil
	case snapshotShapeRectangle:
		var s snapshotRectangle
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoords(w, h, s.X1, s.Y1, s.X2, s.Y2); err != nil {
			return nil, err
		}
		return &Rectangle{worker, s.X1, s.Y1, s.X2, s.Y2}, nil
	case snapshotShapeEllipse, snapshotShapeCircle:
		var s snapshotEllipse
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoords(w, h, s.X, s.Y); err != nil {
			return nil, err
		}
		if s.Rx < 1 || s.Ry < 1 || s.Rx > w+shapeSlack || s.Ry > h+shapeSlack {
			return nil, fmt.Errorf("ellipse radius %dx%d is out of range", s.Rx, s.Ry)
		}
		if s.Circle != (header.Type == snapshotShapeCircle) {
			return nil, fmt.Errorf("circle flag %v does not match shape type %q", s.Circle, header.Type)
		}
		if s.Circle && s.Rx != s.Ry {
			return nil, fmt.Errorf("circle has unequal radii %d and %d", s.Rx, s.Ry)
		}
		return &Ellipse{worker, s.X, s.Y, s.Rx, s.Ry, s.Circle}, nil
	case snapshotShapeRotatedRectangle:
		var s snapshotRotatedRectangle
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoords(w, h, s.X, s.Y); err != nil {
			return nil, err
		}
		if s.Sx < 1 || s.Sy < 1 || s.Sx > w+shapeSlack || s.Sy > h+shapeSlack {
			return nil, fmt.Errorf("rotated rectangle size %dx%d is out of range", s.Sx, s.Sy)
		}
		return &RotatedRectangle{worker, s.X, s.Y, s.Sx, s.Sy, s.Angle}, nil
	case snapshotShapeQuadratic:
		var s snapshotQuadratic
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoordsF(w, h, s.X1, s.Y1, s.X2, s.Y2, s.X3, s.Y3); err != nil {
			return nil, err
		}
		if !isFinite(s.Width) || s.Width <= 0 || s.Width > float64(w+shapeSlack) {
			return nil, fmt.Errorf("quadratic width %v is out of range", s.Width)
		}
		return &Quadratic{worker, s.X1, s.Y1, s.X2, s.Y2, s.X3, s.Y3, s.Width}, nil
	case snapshotShapeRotatedEllipse:
		var s snapshotRotatedEllipse
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if err := validateShapeCoordsF(w, h, s.X, s.Y); err != nil {
			return nil, err
		}
		if !isFinite(s.Rx) || !isFinite(s.Ry) || s.Rx <= 0 || s.Ry <= 0 ||
			s.Rx > float64(w+shapeSlack) || s.Ry > float64(h+shapeSlack) {
			return nil, fmt.Errorf("rotated ellipse radii %vx%v are out of range", s.Rx, s.Ry)
		}
		if !isFinite(s.Angle) {
			return nil, fmt.Errorf("rotated ellipse angle is not finite")
		}
		return &RotatedEllipse{worker, s.X, s.Y, s.Rx, s.Ry, s.Angle}, nil
	case snapshotShapePolygon:
		var s snapshotPolygon
		if err := decodeStrict(raw, &s); err != nil {
			return nil, err
		}
		if s.Order < 3 || s.Order > 1024 {
			return nil, fmt.Errorf("polygon order %d is out of range", s.Order)
		}
		if len(s.X) != s.Order || len(s.Y) != s.Order {
			return nil, fmt.Errorf("polygon order %d does not match %d x and %d y coordinates",
				s.Order, len(s.X), len(s.Y))
		}
		coords := make([]float64, 0, len(s.X)*2)
		for i := 0; i < s.Order; i++ {
			coords = append(coords, s.X[i], s.Y[i])
		}
		if err := validateShapeCoordsF(w, h, coords...); err != nil {
			return nil, err
		}
		return &Polygon{worker, s.Order, s.Convex, s.X, s.Y}, nil
	case "":
		return nil, fmt.Errorf("shape type is missing")
	default:
		return nil, fmt.Errorf("unknown shape type %q", header.Type)
	}
}

// shapeSlack is how far a shape coordinate may legitimately lie outside the
// image. Mutations and random initialization clamp to a small margin around
// the image, so anything beyond this is treated as corrupt.
const shapeSlack = 64

func validateShapeCoords(w, h int, coords ...int) error {
	for i := 0; i < len(coords); i += 2 {
		if err := validateCoord(float64(coords[i]), float64(coords[i+1]), w, h); err != nil {
			return err
		}
	}
	return nil
}

func validateShapeCoordsF(w, h int, coords ...float64) error {
	if len(coords)%2 != 0 {
		return fmt.Errorf("odd number of coordinates")
	}
	for i := 0; i < len(coords); i += 2 {
		if err := validateCoord(coords[i], coords[i+1], w, h); err != nil {
			return err
		}
	}
	return nil
}

func validateCoord(x, y float64, w, h int) error {
	if !isFinite(x) || !isFinite(y) {
		return fmt.Errorf("shape coordinate is not finite")
	}
	if x < -shapeSlack || x > float64(w-1+shapeSlack) || y < -shapeSlack || y > float64(h-1+shapeSlack) {
		return fmt.Errorf("shape coordinate %v,%v is out of range for a %dx%d image", x, y, w, h)
	}
	return nil
}

// decodeStrict decodes exactly one JSON value, rejecting unknown fields and
// trailing data so corrupt or misspelled data fails loudly.
func decodeStrict(data []byte, v interface{}) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing data")
	}
	return nil
}
