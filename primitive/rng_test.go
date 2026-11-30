package primitive

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// makeTestImage builds a small, fully deterministic input image so tests do
// not depend on external files.
func makeTestImage(w, h int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 37) % 256),
				G: uint8((y * 53) % 256),
				B: uint8((x*17 + y*29) % 256),
				A: 255,
			})
		}
	}
	return im
}

func TestWorkerSeedStableAcrossCalls(t *testing.T) {
	// The same master seed and worker index must always produce the same
	// derived seed.
	first := workerSeed(42, 3)
	for i := 0; i < 10; i++ {
		if got := workerSeed(42, 3); got != first {
			t.Fatalf("workerSeed(42, 3) = %d, want %d", got, first)
		}
	}
}

func TestWorkerSeedDistinctPerWorker(t *testing.T) {
	// Workers must get independent streams: distinct indices derive
	// distinct seeds for the same master seed.
	seen := map[int64]bool{}
	for i := 0; i < 16; i++ {
		s := workerSeed(123456789, i)
		if seen[s] {
			t.Fatalf("duplicate seed %d for worker %d", s, i)
		}
		seen[s] = true
	}
}

func TestNewWorkerWithSeedReproducible(t *testing.T) {
	target := makeTestImage(24, 24)
	w1 := NewWorkerWithSeed(target, 99, 2)
	w2 := NewWorkerWithSeed(target, 99, 2)
	for i := 0; i < 100; i++ {
		a, b := w1.Rnd.Int63(), w2.Rnd.Int63()
		if a != b {
			t.Fatalf("seeded workers diverged at draw %d: %d != %d", i, a, b)
		}
	}
}

func TestNewWorkerWithSeedIndependentStreams(t *testing.T) {
	target := makeTestImage(24, 24)
	w1 := NewWorkerWithSeed(target, 99, 0)
	w2 := NewWorkerWithSeed(target, 99, 1)
	for i := 0; i < 100; i++ {
		if w1.Rnd.Int63() == w2.Rnd.Int63() {
			t.Fatalf("workers 0 and 1 drew identical value at draw %d", i)
		}
	}
}

func TestDefaultWorkersGetIndependentStreams(t *testing.T) {
	// In default mode every worker must get its own random stream, even
	// though all workers are created back-to-back (possibly within the same
	// clock tick).
	target := makeTestImage(24, 24)
	const n = 8
	first := make([]int64, n)
	for i := 0; i < n; i++ {
		first[i] = NewWorker(target).Rnd.Int63()
	}
	seen := map[int64]bool{}
	for _, v := range first {
		if seen[v] {
			t.Fatalf("two default workers started from the same RNG state")
		}
		seen[v] = true
	}
}

// snapshot captures everything that must match between two runs with the
// same seed: the full rendered image plus per-shape colors and scores.
type snapshot struct {
	pix    []uint8
	colors []Color
	scores []float64
	svg    string
}

func takeSnapshot(m *Model) snapshot {
	return snapshot{
		pix:    append([]uint8(nil), m.Context.Image().(*image.RGBA).Pix...),
		colors: append([]Color(nil), m.Colors...),
		scores: append([]float64(nil), m.Scores...),
		svg:    m.SVG(),
	}
}

func runSeededModel(t *testing.T, target *image.RGBA, workers, shapeType, alpha, repeat, count int, seed int64) *Model {
	t.Helper()
	bg := MakeColor(AverageImageColor(target))
	m := NewModelWithSeed(target, bg, 64, workers, seed)
	for i := 0; i < count; i++ {
		m.Step(ShapeType(shapeType), alpha, repeat)
	}
	return m
}

func TestFixedSeedReproducibleAcrossRuns(t *testing.T) {
	target := makeTestImage(32, 24)
	cases := []struct {
		name             string
		workers          int
		shapeType        ShapeType
		repeat           int
		count            int
		expectSameShapes bool
	}{
		{"single worker triangles", 1, ShapeTypeTriangle, 0, 4, true},
		{"two workers rects", 2, ShapeTypeRectangle, 0, 4, true},
		{"three workers ellipses", 3, ShapeTypeEllipse, 0, 4, true},
		// m=16 does not divide evenly by 3 workers, exercising the
		// candidate-count split that previously depended on scheduling.
		{"three workers combo mode", 3, ShapeTypeAny, 0, 4, true},
		{"five workers with repeat", 5, ShapeTypeTriangle, 2, 3, true},
		{"eight workers polygons", 8, ShapeTypePolygon, 0, 3, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m1 := runSeededModel(t, target, tc.workers, int(tc.shapeType), 128, tc.repeat, tc.count, 4242)
			m2 := runSeededModel(t, target, tc.workers, int(tc.shapeType), 128, tc.repeat, tc.count, 4242)
			s1, s2 := takeSnapshot(m1), takeSnapshot(m2)

			if len(s1.scores) != tc.count+tc.count*tc.repeat || len(s2.scores) != len(s1.scores) {
				t.Fatalf("shape count mismatch: %d vs %d (want %d)", len(s1.scores), len(s2.scores), tc.count+tc.count*tc.repeat)
			}
			if !bytes.Equal(s1.pix, s2.pix) {
				t.Fatal("final rendered image differs between identical seeded runs")
			}
			if s1.svg != s2.svg {
				t.Fatal("SVG output differs between identical seeded runs")
			}
			for i := range s1.scores {
				if s1.scores[i] != s2.scores[i] {
					t.Fatalf("score %d differs: %.12f vs %.12f", i, s1.scores[i], s2.scores[i])
				}
				if s1.colors[i] != s2.colors[i] {
					t.Fatalf("color %d differs: %+v vs %+v", i, s1.colors[i], s2.colors[i])
				}
			}
			if m1.Score != m2.Score {
				t.Fatalf("final model score differs: %.12f vs %.12f", m1.Score, m2.Score)
			}
		})
	}
}

func TestFixedSeedSameWorkersDifferentSeedDiffers(t *testing.T) {
	target := makeTestImage(32, 24)
	m1 := runSeededModel(t, target, 4, int(ShapeTypeTriangle), 128, 0, 4, 1)
	m2 := runSeededModel(t, target, 4, int(ShapeTypeTriangle), 128, 0, 4, 2)
	if bytes.Equal(takeSnapshot(m1).pix, takeSnapshot(m2).pix) {
		t.Fatal("runs with different seeds produced identical images")
	}
}

func TestFixedSeedNotTiedToArrivalOrder(t *testing.T) {
	// Run the same seeded configuration many times: if candidate selection
	// depended on goroutine completion order, scheduling jitter would make
	// these snapshots diverge eventually.
	target := makeTestImage(32, 24)
	var reference snapshot
	for run := 0; run < 6; run++ {
		m := runSeededModel(t, target, 7, int(ShapeTypeAny), 128, 0, 5, 777)
		s := takeSnapshot(m)
		if run == 0 {
			reference = s
			continue
		}
		if !bytes.Equal(reference.pix, s.pix) || reference.svg != s.svg {
			t.Fatalf("run %d diverged from the reference run", run)
		}
	}
}
