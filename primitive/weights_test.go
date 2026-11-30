package primitive

import (
	"image"
	"math"
	"math/rand"
	"testing"
)

// rgba builds an *image.RGBA from flat 8-bit channel values, 4 channels per
// pixel in row-major order.
func rgba(w, h int, pix ...uint8) *image.RGBA {
	if len(pix) != w*h*4 {
		panic("bad test fixture")
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(im.Pix, pix)
	return im
}

func approx(a, b float64) bool {
	return math.Abs(a-b) < 1e-12
}

// TestNewWeightsValidation covers the explicit failure modes required for the
// optional weight input: wrong size, negative / non-finite values and an
// all-zero map.
func TestNewWeightsValidation(t *testing.T) {
	if _, err := NewWeights(2, 2, []float64{1, 1, 1}); err != ErrWeightsSize {
		t.Fatalf("size mismatch: want ErrWeightsSize, got %v", err)
	}
	if _, err := NewWeights(2, 1, []float64{1, -1}); err != ErrWeightsNegative {
		t.Fatalf("negative weight: want ErrWeightsNegative, got %v", err)
	}
	if _, err := NewWeights(2, 1, []float64{1, math.NaN()}); err != ErrWeightsNegative {
		t.Fatalf("NaN weight: want ErrWeightsNegative, got %v", err)
	}
	if _, err := NewWeights(2, 1, []float64{1, math.Inf(1)}); err != ErrWeightsNegative {
		t.Fatalf("+Inf weight: want ErrWeightsNegative, got %v", err)
	}
	if _, err := NewWeights(2, 1, []float64{math.Inf(-1), 1}); err != ErrWeightsNegative {
		t.Fatalf("-Inf weight: want ErrWeightsNegative, got %v", err)
	}
	if _, err := NewWeights(2, 2, make([]float64, 4)); err != ErrWeightsAllZero {
		t.Fatalf("all-zero weights: want ErrWeightsAllZero, got %v", err)
	}
	// a valid map: total weight is stored for the RMSE divisor
	weights, err := NewWeights(2, 1, []float64{0, 3})
	if err != nil {
		t.Fatalf("valid weights rejected: %v", err)
	}
	if weights.weight != 3 {
		t.Fatalf("total weight = %v, want 3", weights.weight)
	}
}

// TestWeightsCopyNotAliased ensures the model owns its weight data: mutating
// the slice handed to NewWeights must not change the model's weights.
func TestWeightsCopyNotAliased(t *testing.T) {
	pix := []float64{1, 2}
	weights, err := NewWeights(2, 1, pix)
	if err != nil {
		t.Fatal(err)
	}
	pix[0] = 100
	if weights.Pix[0] != 1 {
		t.Fatalf("weights aliased caller slice: got %v, want 1", weights.Pix[0])
	}
}

// TestDifferenceFullWeightedHandComputed checks the weighted RMSE against a
// fully hand-computed 2x2 example.
//
// Target (opaque):
//
//	(0,0,0)   (0,0,0)
//	(0,0,0) (255,255,255)
//
// Current: all black. Weights:
//
//	1   0
//	0   1
//
// Only the white pixel contributes: per-channel diff is 255 on R,G,B and 0 on
// A, so the weighted squared sum is 3*255^2 and the divisor is 4*2.
// RMSE/255 = sqrt(3*255^2/8)/255 = sqrt(3/8).
func TestDifferenceFullWeightedHandComputed(t *testing.T) {
	target := rgba(2, 2,
		0, 0, 0, 255, 0, 0, 0, 255,
		0, 0, 0, 255, 255, 255, 255, 255)
	current := rgba(2, 2,
		0, 0, 0, 255, 0, 0, 0, 255,
		0, 0, 0, 255, 0, 0, 0, 255)
	weights, err := NewWeights(2, 2, []float64{1, 0, 0, 1})
	if err != nil {
		t.Fatal(err)
	}
	got := differenceFullWeighted(target, current, weights)
	want := math.Sqrt(3.0 / 8.0)
	if !approx(got, want) {
		t.Fatalf("weighted full score = %.12f, want %.12f", got, want)
	}
}

// TestZeroWeightsAreIgnored verifies the core semantic: changing only
// zero-weight pixels leaves the weighted score untouched, while the same
// change is visible without weights.
func TestZeroWeightsAreIgnored(t *testing.T) {
	target := rgba(2, 1,
		10, 20, 30, 255, 40, 50, 60, 255)
	before := rgba(2, 1,
		10, 20, 30, 255, 40, 50, 60, 255)
	after := rgba(2, 1,
		10, 20, 30, 255, 200, 200, 200, 255) // second pixel changed
	weights, err := NewWeights(2, 1, []float64{1, 0})
	if err != nil {
		t.Fatal(err)
	}
	base := differenceFullWeighted(target, before, weights)
	changed := differenceFullWeighted(target, after, weights)
	if !approx(base, changed) {
		t.Fatalf("zero-weight change altered score: %v vs %v", base, changed)
	}
	if base != 0 {
		t.Fatalf("identical weighted images must score 0, got %v", base)
	}
	// without weights the change must count: unweighted RMSE is non-zero
	unweighted := differenceFull(target, after)
	if unweighted == 0 {
		t.Fatal("unweighted score unexpectedly 0 after changing a pixel")
	}
}

// TestPartialMatchesFullWeighted is the central consistency requirement:
// for several random before/after images and scanlines, the incremental
// partial score must equal a from-scratch full weighted score.
func TestPartialMatchesFullWeighted(t *testing.T) {
	rnd := rand.New(rand.NewSource(42))
	const w, h = 5, 4
	weightPix := []float64{
		1, 0, 2, 0, 0.5,
		0, 1, 0, 3, 0,
		2, 0, 0, 1, 0,
		0.5, 0, 1, 0, 4,
	}
	weights, err := NewWeights(w, h, weightPix)
	if err != nil {
		t.Fatal(err)
	}
	target := image.NewRGBA(image.Rect(0, 0, w, h))
	before := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range target.Pix {
		target.Pix[i] = uint8(rnd.Intn(256))
		before.Pix[i] = uint8(rnd.Intn(256))
	}
	fullBefore := differenceFullWeighted(target, before, weights)
	// touch a handful of arbitrary scanlines, including lines that overlap
	// zero-weight pixels
	lines := []Scanline{
		{0, 0, 4, 0xffff},
		{1, 2, 3, 0xffff},
		{2, 0, 1, 0xffff},
		{3, 1, 3, 0xffff},
	}
	after := copyRGBA(before)
	for c := 0; c < 4; c++ {
		color := Color{rnd.Intn(256), rnd.Intn(256), rnd.Intn(256), 255}
		drawLines(after, color, lines)
		partial := differencePartialWeighted(target, before, after, weights, fullBefore, lines)
		full := differenceFullWeighted(target, after, weights)
		if !approx(partial, full) {
			t.Fatalf("step %d: partial %.12f != full %.12f", c, partial, full)
		}
		before = after
		after = copyRGBA(before)
		fullBefore = full
	}
}

// TestPartialMatchesFullUnweighted guards the original integer code path:
// the unweighted partial and full scores must also agree exactly.
func TestPartialMatchesFullUnweighted(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	const w, h = 6, 3
	target := image.NewRGBA(image.Rect(0, 0, w, h))
	before := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range target.Pix {
		target.Pix[i] = uint8(rnd.Intn(256))
		before.Pix[i] = uint8(rnd.Intn(256))
	}
	lines := []Scanline{{0, 1, 4, 0xffff}, {2, 0, 5, 0xffff}}
	after := copyRGBA(before)
	color := Color{123, 45, 200, 255}
	drawLines(after, color, lines)
	fullBefore := differenceFull(target, before)
	partial := differencePartial(target, before, after, fullBefore, lines)
	full := differenceFull(target, after)
	if partial != full {
		t.Fatalf("unweighted partial %.12f != full %.12f", partial, full)
	}
}

// newSeededWorker builds a worker with a deterministic RNG so tests are
// reproducible regardless of wall-clock time.
func newSeededWorker(target *image.RGBA, weights *Weights, seed int64) *Worker {
	worker := NewWorkerWeighted(target, weights)
	worker.Rnd = rand.New(rand.NewSource(seed))
	return worker
}

// TestWeightedEnergyHandComputed drives a whole candidate evaluation
// (color + partial score) through Worker.Energy for a 2x1 image and checks
// the result against hand arithmetic.
//
// Target: (0,0,0) then (255,255,255); current: black; weights: 0 then 1.
// A rectangle covering both pixels:
//   - the covered weight total is 1 (first pixel ignored),
//   - computeColor therefore returns the target color of the second pixel,
//     white (see channel math below),
//   - the weighted RMSE becomes 0 because the only weighted pixel matches.
func TestWeightedEnergyHandComputed(t *testing.T) {
	target := rgba(2, 1, 0, 0, 0, 255, 255, 255, 255, 255)
	current := rgba(2, 1, 0, 0, 0, 255, 0, 0, 0, 255)
	weights, err := NewWeights(2, 1, []float64{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	worker := newSeededWorker(target, weights, 1)
	worker.Init(current, differenceFullWeighted(target, current, weights))
	rect := NewRandomRectangle(worker) // mutated below to cover the whole image
	rect.X1, rect.Y1 = 0, 0
	rect.X2, rect.Y2 = 1, 0
	lines := rect.Rasterize()
	color := computeColorWeighted(target, current, weights, lines, 255)
	if color.R != 255 || color.G != 255 || color.B != 255 {
		t.Fatalf("weighted color = %+v, want white (only the weighted white pixel counts)", color)
	}
	energy := worker.Energy(rect, 255)
	if !approx(energy, 0) {
		t.Fatalf("weighted energy = %.12f, want 0", energy)
	}
}

// TestComputeColorWeightedHandComputed checks the weighted optimal color with
// arithmetic that can be done by hand. With alpha=255 the blend factor
// a = 0x101 and each pixel's red numerator is w * (target*0x101), since the
// current canvas is black. The result before >>8 is
// round(w*target*257)/w = target*257 (weight cancels), so the channel equals
// the weighted average target channel.
//
// Red targets 10 (weight 3) and 40 (weight 1): the weighted mean red is
// (3*10 + 1*40)/4 = 70/4 = 17.5 -> integer channel 17. A zero-weight third
// pixel with a wildly different target must be ignored.
func TestComputeColorWeightedHandComputed(t *testing.T) {
	target := rgba(3, 1,
		10, 10, 10, 255,
		40, 40, 40, 255,
		250, 0, 0, 255) // must be ignored: weight 0
	current := rgba(3, 1,
		0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255)
	weights, err := NewWeights(3, 1, []float64{3, 1, 0})
	if err != nil {
		t.Fatal(err)
	}
	lines := []Scanline{{0, 0, 2, 0xffff}}
	color := computeColorWeighted(target, current, weights, lines, 255)
	// (3*10 + 40) / 4 = 17 (truncation toward zero)
	if color.R != 17 || color.G != 17 || color.B != 17 {
		t.Fatalf("weighted color = %+v, want channels 17", color)
	}
	if color.A != 255 {
		t.Fatalf("alpha = %d, want 255", color.A)
	}
	// same pixels without weights: ordinary mean = (10+40+250)/3 = 100
	unweighted := computeColor(target, current, lines, 255)
	if unweighted.R != 100 {
		t.Fatalf("unweighted red = %d, want 100", unweighted.R)
	}
}

// TestShapeOnZeroWeightPixelsCannotImprove ensures candidate selection obeys
// the same semantics as scoring: a shape touching only zero-weight pixels has
// energy exactly equal to the current score, so it can never be picked as an
// improvement (selection keeps strictly lower energies).
func TestShapeOnZeroWeightPixelsCannotImprove(t *testing.T) {
	target := rgba(2, 1, 10, 20, 30, 255, 200, 100, 50, 255)
	current := rgba(2, 1, 10, 20, 30, 255, 200, 100, 50, 255)
	weights, err := NewWeights(2, 1, []float64{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	worker := newSeededWorker(target, weights, 2)
	score := differenceFullWeighted(target, current, weights)
	worker.Init(current, score)
	rect := NewRandomRectangle(worker)
	rect.X1, rect.Y1 = 0, 0
	rect.X2, rect.Y2 = 0, 0 // covers only the first, zero-weight pixel
	energy := worker.Energy(rect, 255)
	if !approx(energy, score) {
		t.Fatalf("zero-weight-only shape energy %.12f != current score %.12f", energy, score)
	}
}

// TestSubjectBackgroundReversal is the headline behavior: with one weight map
// the algorithm should prefer a shape placed on the weighted subject, and with
// the inverted weight map the preference flips. We compare the energy of two
// fixed candidate rectangles, one per region, so the assertion is deterministic
// and hand-checkable.
//
// 2x1 image, current = mid-gray (128) everywhere:
//
//	pixel 0 target = black (0),   pixel 1 target = white (255).
//
// A 1px rectangle over pixel 0 fixes a |128| per-channel error; over pixel 1
// the same. Unweighted, both candidates tie. Weighting one pixel 1 and the
// other 0 makes only the rectangle over the weighted pixel improve the score.
func TestSubjectBackgroundReversal(t *testing.T) {
	target := rgba(2, 1, 0, 0, 0, 255, 255, 255, 255, 255)
	current := rgba(2, 1, 128, 128, 128, 255, 128, 128, 128, 255)

	mkRect := func(worker *Worker, x int) *Rectangle {
		r := NewRandomRectangle(worker)
		r.X1, r.Y1 = x, 0
		r.X2, r.Y2 = x, 0
		return r
	}
	cases := []struct {
		name         string
		weights      []float64
		wantBetterAt int
	}{
		{"subject on left", []float64{1, 0}, 0},
		{"subject on right", []float64{0, 1}, 1},
	}
	for _, tc := range cases {
		weights, err := NewWeights(2, 1, tc.weights)
		if err != nil {
			t.Fatal(err)
		}
		worker := newSeededWorker(target, weights, 3)
		score := differenceFullWeighted(target, current, weights)
		worker.Init(current, score)
		eLeft := worker.Energy(mkRect(worker, 0), 255)
		eRight := worker.Energy(mkRect(worker, 1), 255)
		if tc.wantBetterAt == 0 && !(eLeft < eRight) {
			t.Fatalf("%s: left energy %.6f should beat right %.6f", tc.name, eLeft, eRight)
		}
		if tc.wantBetterAt == 1 && !(eRight < eLeft) {
			t.Fatalf("%s: right energy %.6f should beat left %.6f", tc.name, eRight, eLeft)
		}
		// the weighted side ends up perfectly matched => zero residual
		want := 0.0
		got := eLeft
		if tc.wantBetterAt == 1 {
			got = eRight
		}
		if !approx(got, want) {
			t.Fatalf("%s: best energy %.12f, want 0", tc.name, got)
		}
	}
}

// TestUnweightedModelUnchanged proves backward compatibility: an unweighted
// model and a model built through NewModelWeighted with nil weights produce
// identical initial scores on the same input.
func TestUnweightedModelUnchanged(t *testing.T) {
	target := rgba(2, 2,
		10, 20, 30, 255, 40, 50, 60, 255,
		70, 80, 90, 255, 100, 110, 120, 255)
	bg := Color{128, 128, 128, 255}
	m1 := NewModel(target, bg, 2, 1)
	m2 := NewModelWeighted(target, nil, bg, 2, 1)
	if m1.Score != m2.Score {
		t.Fatalf("nil weights changed initial score: %v vs %v", m1.Score, m2.Score)
	}
	if m2.Weights != nil {
		t.Fatal("nil weights should stay nil on the model")
	}
}

// TestModelAddFullEqualsPartial runs an actual model step end to end and
// verifies that the maintained incremental score equals a full recomputation
// over the resulting image, both with and without weights.
func TestModelAddFullEqualsPartial(t *testing.T) {
	rnd := rand.New(rand.NewSource(99))
	const w, h = 6, 5
	target := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(target.Pix); i += 4 {
		v := uint8(rnd.Intn(256))
		target.Pix[i], target.Pix[i+1], target.Pix[i+2] = v, uint8(rnd.Intn(256)), uint8(rnd.Intn(256))
		target.Pix[i+3] = 255
	}
	weightPix := make([]float64, w*h)
	for i := range weightPix {
		if rnd.Intn(2) == 0 {
			weightPix[i] = float64(rnd.Intn(3)) // includes plenty of zeros
		} else {
			weightPix[i] = float64(rnd.Intn(4)) + 0.5
		}
	}
	weights, err := NewWeights(w, h, weightPix)
	if err != nil {
		t.Fatal(err)
	}
	bg := Color{30, 60, 90, 255}
	for _, tc := range []struct {
		name    string
		weights *Weights
	}{
		{"unweighted", nil},
		{"weighted", weights},
	} {
		model := NewModelWeighted(target, tc.weights, bg, w, 1)
		model.Workers[0].Rnd = rand.New(rand.NewSource(1234))
		for step := 0; step < 5; step++ {
			// Step mirrors model.runWorkers: it (re)initializes every worker
			// with the current image and score before searching.
			model.Step(ShapeTypeRectangle, 255, 0)
			full := differenceFullWeighted(model.Target, model.Current, tc.weights)
			if !approx(model.Score, full) {
				t.Fatalf("%s step %d: maintained score %.12f != full recompute %.12f",
					tc.name, step, model.Score, full)
			}
		}
	}
}

// TestWeightsFromImage checks grayscale conversion and the all-zero rejection
// for a black weight image.
func TestWeightsFromImage(t *testing.T) {
	black := rgba(2, 1, 0, 0, 0, 255, 0, 0, 0, 255)
	if _, err := WeightsFromImage(black); err != ErrWeightsAllZero {
		t.Fatalf("black weight image: want ErrWeightsAllZero, got %v", err)
	}
	white := rgba(1, 1, 255, 255, 255, 255)
	weights, err := WeightsFromImage(white)
	if err != nil {
		t.Fatal(err)
	}
	if !approx(weights.Pix[0], 1) {
		t.Fatalf("white pixel weight = %v, want 1", weights.Pix[0])
	}
}
