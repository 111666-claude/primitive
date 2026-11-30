package primitive

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fogleman/gg"
)

func testTarget(w, h int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.Set(x, y, color.RGBA{
				uint8((x*17 + y*3) % 256),
				uint8((x*5 + y*11) % 256),
				uint8((x*7 + y*13) % 256),
				255,
			})
		}
	}
	return im
}

func newTestModel(w, h int) *Model {
	bg := Color{30, 40, 50, 255}
	return NewModel(testTarget(w, h), bg, 2*maxInt(w, h), 2)
}

// newTestShapes returns one shape of every supported type, all bound to the
// same scratch worker.
func newTestShapes(target *image.RGBA) []Shape {
	worker := NewWorker(target)
	return []Shape{
		&Triangle{worker, 1, 1, 10, 2, 3, 12},
		&Rectangle{worker, 2, 3, 9, 8},
		&Ellipse{worker, 5, 5, 4, 2, false},
		&Ellipse{worker, 6, 6, 3, 3, true},
		&RotatedRectangle{worker, 7, 7, 6, 3, 30},
		&Quadratic{worker, 1, 2, 5, 6, 9, 3, 2},
		&RotatedEllipse{worker, 4, 4, 3, 2, 15},
		&Polygon{worker, 5, false,
			[]float64{1, 8, 6, 9, 3}, []float64{1, 2, 8, 5, 9}},
	}
}

func addAllShapes(t *testing.T, model *Model, shapes []Shape) {
	t.Helper()
	for i, shape := range shapes {
		model.Add(shape, 128)
		if len(model.Shapes) != i+1 {
			t.Fatalf("shape %d was not added", i)
		}
	}
}

func mustSnapshot(t *testing.T, model *Model) []byte {
	t.Helper()
	data, err := model.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() failed: %v", err)
	}
	return data
}

func mustLoad(t *testing.T, data []byte, workers int) *Model {
	t.Helper()
	model, err := LoadSnapshot(data, workers)
	if err != nil {
		t.Fatalf("LoadSnapshot() failed: %v", err)
	}
	return model
}

func imageRGBA(t *testing.T, im image.Image) *image.RGBA {
	t.Helper()
	return imageToRGBA(im)
}

func assertModelsEqual(t *testing.T, want, got *Model) {
	t.Helper()
	if !bytes.Equal(want.Current.Pix, got.Current.Pix) {
		t.Errorf("current raster differs after restore")
	}
	if !bytes.Equal(imageRGBA(t, want.Context.Image()).Pix, imageRGBA(t, got.Context.Image()).Pix) {
		t.Errorf("output context raster differs after restore")
	}
	if want.SVG() != got.SVG() {
		t.Errorf("SVG differs after restore:\nwant:\n%s\ngot:\n%s", want.SVG(), got.SVG())
	}
	if want.Score != got.Score {
		t.Errorf("score differs: want %v, got %v", want.Score, got.Score)
	}
	if want.Sw != got.Sw || want.Sh != got.Sh || want.Scale != got.Scale {
		t.Errorf("geometry differs: want %dx%d @%v, got %dx%d @%v",
			want.Sw, want.Sh, want.Scale, got.Sw, got.Sh, got.Scale)
	}
	if want.Background != got.Background {
		t.Errorf("background differs: want %v, got %v", want.Background, got.Background)
	}
	if len(want.Shapes) != len(got.Shapes) ||
		len(want.Colors) != len(got.Colors) ||
		len(want.Scores) != len(got.Scores) {
		t.Fatalf("history length differs: want %d/%d/%d, got %d/%d/%d",
			len(want.Shapes), len(want.Colors), len(want.Scores),
			len(got.Shapes), len(got.Colors), len(got.Scores))
	}
	for i := range want.Colors {
		if want.Colors[i] != got.Colors[i] {
			t.Errorf("color %d differs: want %v, got %v", i, want.Colors[i], got.Colors[i])
		}
		if want.Scores[i] != got.Scores[i] {
			t.Errorf("score %d differs: want %v, got %v", i, want.Scores[i], got.Scores[i])
		}
		if want.Shapes[i].SVG("fill=\"red\"") != got.Shapes[i].SVG("fill=\"red\"") {
			t.Errorf("shape %d SVG differs", i)
		}
	}
}

func TestSnapshotRoundTripAllShapeTypes(t *testing.T) {
	for _, size := range [][2]int{{16, 12}, {12, 16}, {16, 16}} {
		w, h := size[0], size[1]
		model := newTestModel(w, h)
		addAllShapes(t, model, newTestShapes(model.Target))

		restored := mustLoad(t, mustSnapshot(t, model), 3)
		assertModelsEqual(t, model, restored)
	}
}

func TestSnapshotRoundTripEmptyModel(t *testing.T) {
	model := newTestModel(12, 12)
	restored := mustLoad(t, mustSnapshot(t, model), 1)
	if len(restored.Shapes) != 0 {
		t.Fatalf("expected no shapes, got %d", len(restored.Shapes))
	}
	assertModelsEqual(t, model, restored)

	// A restored empty model must still be able to generate shapes.
	addAllShapes(t, restored, newTestShapes(restored.Target))
	again := mustLoad(t, mustSnapshot(t, restored), 1)
	assertModelsEqual(t, restored, again)
}

func TestSnapshotContinueAfterRestore(t *testing.T) {
	model := newTestModel(24, 24)
	addAllShapes(t, model, newTestShapes(model.Target))

	restored := mustLoad(t, mustSnapshot(t, model), 2)

	before := restored.Score
	beforeShapes := len(restored.Shapes)
	n := restored.Step(ShapeTypeTriangle, 128, 0)
	if n <= 0 {
		t.Fatalf("expected an evaluated state count, got %d", n)
	}
	if len(restored.Shapes) != beforeShapes+1 {
		t.Fatalf("expected one new shape, got %d shapes", len(restored.Shapes)-beforeShapes)
	}
	if restored.Score >= before {
		t.Fatalf("score did not improve after adding a shape: %v -> %v", before, restored.Score)
	}
	if restored.Score != restored.Scores[len(restored.Scores)-1] {
		t.Fatalf("model score %v does not match last history score %v",
			restored.Score, restored.Scores[len(restored.Scores)-1])
	}

	// Every restorable shape type must be usable after a restore, in turn.
	for _, shapeType := range []ShapeType{
		ShapeTypeRectangle, ShapeTypeEllipse, ShapeTypeCircle,
		ShapeTypeRotatedRectangle, ShapeTypeQuadratic,
		ShapeTypeRotatedEllipse, ShapeTypePolygon, ShapeTypeAny,
	} {
		restored.Step(shapeType, 128, 0)
	}

	// The continued model must itself round-trip.
	again := mustLoad(t, mustSnapshot(t, restored), 2)
	assertModelsEqual(t, restored, again)
}

func TestSnapshotRoundTripAfterStep(t *testing.T) {
	model := newTestModel(24, 24)
	model.Step(ShapeTypeEllipse, 128, 0)
	model.Step(ShapeTypeAny, 0, 1)

	restored := mustLoad(t, mustSnapshot(t, model), 2)
	assertModelsEqual(t, model, restored)

	// Continue with a different shape type than the one being saved.
	model.Step(ShapeTypeRotatedRectangle, 64, 0)
	restored.Step(ShapeTypeRotatedRectangle, 64, 0)
	if len(model.Shapes) != len(restored.Shapes) {
		t.Fatalf("shape count diverged: %d vs %d", len(model.Shapes), len(restored.Shapes))
	}
}

func TestSnapshotFileRoundTrip(t *testing.T) {
	model := newTestModel(16, 16)
	addAllShapes(t, model, newTestShapes(model.Target))

	path := filepath.Join(t.TempDir(), "state.json")
	if err := model.SaveSnapshot(path); err != nil {
		t.Fatalf("SaveSnapshot() failed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("could not list snapshot dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected only the snapshot file to remain, found %d entries", len(entries))
	}
	restored, err := LoadSnapshotFile(path, 1)
	if err != nil {
		t.Fatalf("LoadSnapshotFile() failed: %v", err)
	}
	assertModelsEqual(t, model, restored)
}

func TestSnapshotDeterministic(t *testing.T) {
	model := newTestModel(16, 16)
	addAllShapes(t, model, newTestShapes(model.Target))
	a := mustSnapshot(t, model)
	b := mustSnapshot(t, model)
	if !bytes.Equal(a, b) {
		t.Fatalf("two snapshots of the same model differ")
	}
}

// rewrite decodes a snapshot into a generic map, lets fn modify it, and
// re-encodes it.
func rewrite(t *testing.T, data []byte, fn func(map[string]interface{})) []byte {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("could not decode snapshot for tampering: %v", err)
	}
	fn(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("could not re-encode tampered snapshot: %v", err)
	}
	return out
}

func tamperImage(t *testing.T, m map[string]interface{}, key string, fn func([]byte)) {
	t.Helper()
	encoded, ok := m[key].(string)
	if !ok {
		t.Fatalf("snapshot field %q is not a string", key)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("snapshot field %q is not base64: %v", key, err)
	}
	fn(raw)
	m[key] = base64.StdEncoding.EncodeToString(raw)
}

func expectLoadError(t *testing.T, data []byte, want string) {
	t.Helper()
	model, err := LoadSnapshot(data, 1)
	if err == nil {
		t.Fatalf("expected LoadSnapshot to fail, got a model with %d shapes", len(model.Shapes))
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not mention %q", err, want)
	}
}

func TestSnapshotRejectsBadData(t *testing.T) {
	model := newTestModel(16, 16)
	addAllShapes(t, model, newTestShapes(model.Target))
	valid := mustSnapshot(t, model)

	tests := []struct {
		name string
		data []byte
		want string
	}{
		{
			name: "not json",
			data: []byte("{not json"),
			want: "invalid snapshot",
		},
		{
			name: "truncated",
			data: valid[:len(valid)/2],
			want: "invalid snapshot",
		},
		{
			name: "trailing data",
			data: append(append([]byte{}, valid...), []byte("{}")...),
			want: "trailing data",
		},
		{
			name: "wrong format",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["format"] = "something-else"
			}),
			want: "unrecognized format",
		},
		{
			name: "wrong version",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["version"] = 999
			}),
			want: "unsupported version",
		},
		{
			name: "unknown top level field",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["surprise"] = true
			}),
			want: "invalid snapshot",
		},
		{
			name: "target size mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["target_width"] = 17
			}),
			want: "target image size does not match",
		},
		{
			name: "zero target size",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["target_height"] = 0
			}),
			want: "invalid size",
		},
		{
			name: "current size mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				// Shrink the current image without changing the declared size.
				raw, _ := base64.StdEncoding.DecodeString(m["current"].(string))
				m["current"] = base64.StdEncoding.EncodeToString(raw[:len(raw)-4])
			}),
			want: "current image size does not match",
		},
		{
			name: "target bad base64",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["target"] = "!!not base64!!"
			}),
			want: "not valid base64",
		},
		{
			name: "output geometry mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["output_width"] = m["output_width"].(float64) + 1
			}),
			want: "output geometry",
		},
		{
			name: "scale mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["scale"] = m["scale"].(float64) * 2
			}),
			want: "output geometry",
		},
		{
			name: "corrupted current image",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				tamperImage(t, m, "current", func(raw []byte) {
					// Flip a pixel. Its location is arbitrary; replay must
					// notice it no matter where it is.
					raw[len(raw)/2] ^= 0xff
				})
			}),
			want: "current image does not match",
		},
		{
			name: "corrupted target image",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				tamperImage(t, m, "target", func(raw []byte) {
					raw[len(raw)/2] ^= 0xff
				})
			}),
			want: "score",
		},
		{
			name: "tampered score history",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				scores := m["scores"].([]interface{})
				scores[0] = scores[0].(float64) + 0.01
			}),
			want: "score 0 does not match",
		},
		{
			name: "tampered final score",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				m["score"] = m["score"].(float64) + 0.01
			}),
			want: "final score does not match",
		},
		{
			name: "tampered color",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				colors := m["colors"].([]interface{})
				c := colors[0].(map[string]interface{})
				c["r"] = (c["r"].(float64) + 1)
			}),
			want: "color 0 does not match",
		},
		{
			name: "out of range color",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				colors := m["colors"].([]interface{})
				c := colors[0].(map[string]interface{})
				c["a"] = 300
			}),
			want: "outside 0..255",
		},
		{
			name: "unknown shape type",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[0].(map[string]interface{})["type"] = "blob"
			}),
			want: "unknown shape type",
		},
		{
			name: "missing shape type",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				delete(shapes[0].(map[string]interface{}), "type")
			}),
			want: "shape type is missing",
		},
		{
			name: "unknown shape field",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[0].(map[string]interface{})["radius"] = 3
			}),
			want: "unknown field",
		},
		{
			name: "shape field of wrong type",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[0].(map[string]interface{})["x1"] = "one"
			}),
			want: "invalid snapshot",
		},
		{
			name: "out of range shape coordinate",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[0].(map[string]interface{})["x1"] = 100000
			}),
			want: "out of range",
		},
		{
			name: "circle with unequal radii",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				// Shape index 3 is the circle in newTestShapes.
				shapes[3].(map[string]interface{})["ry"] = 1
			}),
			want: "unequal radii",
		},
		{
			name: "circle type without circle flag",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[3].(map[string]interface{})["circle"] = false
			}),
			want: "does not match shape type",
		},
		{
			name: "polygon length mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[7].(map[string]interface{})["x"] = []float64{1, 2, 3}
			}),
			want: "does not match",
		},
		{
			name: "shape count mismatch",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				scores := m["scores"].([]interface{})
				m["scores"] = scores[:len(scores)-1]
			}),
			want: "inconsistent shape history",
		},
		{
			name: "reordered shapes",
			data: rewrite(t, valid, func(m map[string]interface{}) {
				shapes := m["shapes"].([]interface{})
				shapes[0], shapes[1] = shapes[1], shapes[0]
			}),
			want: "does not match",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectLoadError(t, tt.data, tt.want)
		})
	}
}

func TestSnapshotRejectsUnknownShapeTypeInModel(t *testing.T) {
	model := newTestModel(16, 16)
	// A shape implementation added later but not taught to the snapshot
	// encoder must fail loudly rather than be dropped.
	model.Shapes = append(model.Shapes, unknownShape{})
	model.Colors = append(model.Colors, Color{1, 2, 3, 255})
	model.Scores = append(model.Scores, model.Score)

	if _, err := model.Snapshot(); err == nil || !strings.Contains(err.Error(), "unsupported shape type") {
		t.Fatalf("expected unsupported shape type error, got %v", err)
	}
}

type unknownShape struct{}

func (unknownShape) Rasterize() []Scanline              { return nil }
func (unknownShape) Copy() Shape                        { return unknownShape{} }
func (unknownShape) Mutate()                            {}
func (unknownShape) Draw(dc *gg.Context, scale float64) {}
func (unknownShape) SVG(attrs string) string            { return "" }
