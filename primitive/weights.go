package primitive

import (
	"errors"
	"image"
	"math"
)

// Errors returned when an optional per-pixel weight map is invalid.
var (
	// ErrWeightsSize is returned when a weight map does not have the same
	// dimensions as the target image.
	ErrWeightsSize = errors.New("primitive: weight image dimensions must match input image dimensions")
	// ErrWeightsNegative is returned when a weight map contains a negative
	// or non-finite (NaN, +Inf, -Inf) value.
	ErrWeightsNegative = errors.New("primitive: weight values must be finite and non-negative")
	// ErrWeightsAllZero is returned when every weight in a weight map is zero,
	// because no pixels would then contribute to the score.
	ErrWeightsAllZero = errors.New("primitive: weight map must have at least one non-zero pixel")
)

// Weights holds an optional per-pixel, non-negative weighting of the target
// image. A weight of zero means the corresponding pixel never influences the
// score and therefore never influences shape selection.
//
// The slice stores one float64 weight per pixel in row-major order. A nil
// *Weights means "unweighted": every pixel has an implicit weight of 1.0 and
// the algorithm reproduces its original behavior exactly.
type Weights struct {
	W, H   int
	Pix    []float64
	weight float64 // sum of Pix, also the divisor of the weighted RMSE
}

// NewWeights validates and wraps a row-major slice of per-pixel weights for an
// image of the given dimensions. The slice is copied, so later mutations by
// the caller cannot affect the model. It returns ErrWeightsSize when the slice
// length does not match w*h, ErrWeightsNegative for negative or non-finite
// values, and ErrWeightsAllZero when every weight is zero.
func NewWeights(w, h int, pix []float64) (*Weights, error) {
	if w < 1 || h < 1 || len(pix) != w*h {
		return nil, ErrWeightsSize
	}
	out := &Weights{W: w, H: h, Pix: make([]float64, len(pix))}
	for i, x := range pix {
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
			return nil, ErrWeightsNegative
		}
		out.Pix[i] = x
		out.weight += x
	}
	if out.weight == 0 {
		return nil, ErrWeightsAllZero
	}
	return out, nil
}

// At returns the weight of pixel (x, y). It is only called with coordinates
// inside the image bounds.
func (weights *Weights) At(x, y int) float64 {
	return weights.Pix[y*weights.W+x]
}

// offset returns the weight at a raw RGBA Pix offset (which always points at
// the red channel of a pixel).
func (weights *Weights) offset(i int) float64 {
	return weights.Pix[i/4]
}

// WeightsFromImage converts an arbitrary image into validated per-pixel
// weights. Each pixel is converted to gray and normalized to [0, 1] by
// dividing by 255. A black weight image is therefore all-zero and is rejected
// with ErrWeightsAllZero.
func WeightsFromImage(im image.Image) (*Weights, error) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	pix := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
			// standard luminosity weights, applied to 16-bit channel values
			v := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 0xffff
			pix[y*w+x] = v
		}
	}
	return NewWeights(w, h, pix)
}

// LoadWeights reads a weight image from a file path ("-" means stdin) and
// converts it to per-pixel weights.
func LoadWeights(path string) (*Weights, error) {
	im, err := LoadImage(path)
	if err != nil {
		return nil, err
	}
	return WeightsFromImage(im)
}
