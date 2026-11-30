package primitive

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
)

// Snapshot format version. Bump this whenever the JSON layout or the meaning of
// a field changes. LoadSnapshot refuses to load snapshots with a different
// version instead of guessing what the data means.
const (
	snapshotFormat  = "primitive-model"
	snapshotVersion = 1

	// Refuse absurd dimensions early so a malformed snapshot cannot make us
	// allocate unbounded amounts of memory.
	maxSnapshotPixels = 1 << 28
)

// snapshotColor is the JSON representation of a Color.
type snapshotColor struct {
	R int `json:"r"`
	G int `json:"g"`
	B int `json:"b"`
	A int `json:"a"`
}

// snapshotFile is the on-disk JSON layout.
//
// The target and current images are stored as base64-encoded raw RGBA bytes
// (row-major, 4 bytes per pixel, no padding). Raw pixels are used instead of
// PNG so that decoding is lossless even for images with an alpha channel:
// re-encoding a premultiplied *image.RGBA through PNG can round pixel values.
type snapshotFile struct {
	Format       string            `json:"format"`
	Version      int               `json:"version"`
	TargetWidth  int               `json:"target_width"`
	TargetHeight int               `json:"target_height"`
	OutputWidth  int               `json:"output_width"`
	OutputHeight int               `json:"output_height"`
	Scale        float64           `json:"scale"`
	Background   snapshotColor     `json:"background"`
	Score        float64           `json:"score"`
	Target       string            `json:"target"`
	Current      string            `json:"current"`
	Shapes       []json.RawMessage `json:"shapes"`
	Colors       []snapshotColor   `json:"colors"`
	Scores       []float64         `json:"scores"`
}

// Snapshot serializes the model into a self-contained, versioned JSON
// document. The result contains everything needed to restore the model:
// background, output geometry, score, target image, current image, and the
// ordered list of shapes with their colors and historical scores.
func (model *Model) Snapshot() ([]byte, error) {
	if model == nil {
		return nil, fmt.Errorf("cannot snapshot a nil model")
	}
	if model.Target == nil || model.Current == nil {
		return nil, fmt.Errorf("cannot snapshot model: target or current image is missing")
	}
	if len(model.Shapes) != len(model.Colors) || len(model.Shapes) != len(model.Scores) {
		return nil, fmt.Errorf(
			"cannot snapshot model: inconsistent shape history (%d shapes, %d colors, %d scores)",
			len(model.Shapes), len(model.Colors), len(model.Scores))
	}
	if model.Target.Bounds() != model.Current.Bounds() {
		return nil, fmt.Errorf(
			"cannot snapshot model: target size %v does not match current size %v",
			model.Target.Bounds(), model.Current.Bounds())
	}
	if model.Target.Bounds().Min != (image.Point{}) {
		return nil, fmt.Errorf("cannot snapshot model: image bounds must start at (0, 0), got %v",
			model.Target.Bounds())
	}
	w := model.Target.Bounds().Dx()
	h := model.Target.Bounds().Dy()
	if err := validateSnapshotSize("target image", w, h); err != nil {
		return nil, err
	}
	if err := validateColor(model.Background); err != nil {
		return nil, fmt.Errorf("cannot snapshot model: invalid background: %w", err)
	}
	if !isValidScore(model.Score) {
		return nil, fmt.Errorf("cannot snapshot model: invalid score %v", model.Score)
	}

	shapes := make([]json.RawMessage, len(model.Shapes))
	for i, shape := range model.Shapes {
		raw, err := encodeSnapshotShape(shape)
		if err != nil {
			return nil, fmt.Errorf("cannot snapshot shape %d: %w", i, err)
		}
		shapes[i] = raw
	}
	colors := make([]snapshotColor, len(model.Colors))
	for i, c := range model.Colors {
		if err := validateColor(c); err != nil {
			return nil, fmt.Errorf("cannot snapshot color %d: %w", i, err)
		}
		colors[i] = toSnapshotColor(c)
	}
	for i, score := range model.Scores {
		if !isValidScore(score) {
			return nil, fmt.Errorf("cannot snapshot score %d: invalid value %v", i, score)
		}
	}

	sf := snapshotFile{
		Format:       snapshotFormat,
		Version:      snapshotVersion,
		TargetWidth:  w,
		TargetHeight: h,
		OutputWidth:  model.Sw,
		OutputHeight: model.Sh,
		Scale:        model.Scale,
		Background:   toSnapshotColor(model.Background),
		Score:        model.Score,
		Target:       base64.StdEncoding.EncodeToString(model.Target.Pix),
		Current:      base64.StdEncoding.EncodeToString(model.Current.Pix),
		Shapes:       shapes,
		Colors:       colors,
		Scores:       model.Scores,
	}
	return json.Marshal(sf)
}

// SaveSnapshot writes the model snapshot to path.
//
// The file is written atomically (temporary file + rename) so an interrupted
// save cannot leave behind a truncated snapshot that fails to load.
func (model *Model) SaveSnapshot(path string) error {
	data, err := model.Snapshot()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0644); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// LoadSnapshotFile reads and restores a model snapshot from path.
func LoadSnapshotFile(path string, numWorkers int) (*Model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadSnapshot(data, numWorkers)
}

// LoadSnapshot parses and validates a snapshot, returning a model that can be
// used to keep adding shapes.
//
// Restoration is not a blind deserialization: the shapes and colors are
// replayed from the stored background and checked against the stored current
// image and score history. A snapshot whose target/current dimensions, output
// geometry, shape types, shape fields, colors or scores are inconsistent is
// rejected. It never produces a model that merely looks valid while carrying a
// wrong score.
func LoadSnapshot(data []byte, numWorkers int) (*Model, error) {
	sf, err := parseSnapshot(data)
	if err != nil {
		return nil, err
	}

	target, err := decodeSnapshotPixels("target", sf.Target, sf.TargetWidth, sf.TargetHeight)
	if err != nil {
		return nil, err
	}
	// The current image must have exactly the same dimensions as the target:
	// both the score and the rasterization coordinates depend on it.
	current, err := decodeSnapshotPixels("current", sf.Current, sf.TargetWidth, sf.TargetHeight)
	if err != nil {
		return nil, err
	}
	if target.Bounds() != current.Bounds() {
		return nil, fmt.Errorf(
			"invalid snapshot: target image size %v does not match current image size %v",
			target.Bounds(), current.Bounds())
	}

	// Reconstruct the output geometry and require it to match the stored one.
	// Otherwise the restored raster/SVG would silently use a different scale.
	size := sf.OutputWidth
	if sf.OutputHeight > size {
		size = sf.OutputHeight
	}
	if sf.OutputWidth <= 0 || sf.OutputHeight <= 0 || size <= 0 {
		return nil, fmt.Errorf("invalid snapshot: invalid output size %dx%d",
			sf.OutputWidth, sf.OutputHeight)
	}
	sw, sh, scale := modelGeometry(sf.TargetWidth, sf.TargetHeight, size)
	if sw != sf.OutputWidth || sh != sf.OutputHeight || !sameFloat(scale, sf.Scale) {
		return nil, fmt.Errorf(
			"invalid snapshot: output geometry %dx%d scale %v does not match target size %dx%d (expected %dx%d scale %v)",
			sf.OutputWidth, sf.OutputHeight, sf.Scale,
			sf.TargetWidth, sf.TargetHeight, sw, sh, scale)
	}
	if !isFinite(sf.Scale) || sf.Scale <= 0 {
		return nil, fmt.Errorf("invalid snapshot: invalid scale %v", sf.Scale)
	}

	background, err := fromSnapshotColor(sf.Background)
	if err != nil {
		return nil, fmt.Errorf("invalid snapshot: invalid background: %w", err)
	}
	if !isValidScore(sf.Score) {
		return nil, fmt.Errorf("invalid snapshot: invalid score %v", sf.Score)
	}
	if len(sf.Shapes) != len(sf.Colors) || len(sf.Shapes) != len(sf.Scores) {
		return nil, fmt.Errorf(
			"invalid snapshot: inconsistent shape history (%d shapes, %d colors, %d scores)",
			len(sf.Shapes), len(sf.Colors), len(sf.Scores))
	}

	if numWorkers < 1 {
		numWorkers = runtime.NumCPU()
	}

	model := &Model{
		Sw:         sf.OutputWidth,
		Sh:         sf.OutputHeight,
		Scale:      sf.Scale,
		Background: background,
		Target:     target,
		Current:    current,
		Score:      sf.Score,
	}
	for i := 0; i < numWorkers; i++ {
		model.Workers = append(model.Workers, NewWorker(model.Target))
	}

	// Shapes need a worker for rasterization. Use a dedicated one so the
	// restored shapes never share scratch buffers with the search workers.
	shapeWorker := NewWorker(model.Target)
	shapes := make([]Shape, len(sf.Shapes))
	for i, raw := range sf.Shapes {
		shape, err := decodeSnapshotShape(raw, shapeWorker, sf.TargetWidth, sf.TargetHeight)
		if err != nil {
			return nil, fmt.Errorf("invalid snapshot: shape %d: %w", i, err)
		}
		shapes[i] = shape
	}
	colors := make([]Color, len(sf.Colors))
	for i, sc := range sf.Colors {
		c, err := fromSnapshotColor(sc)
		if err != nil {
			return nil, fmt.Errorf("invalid snapshot: color %d: %w", i, err)
		}
		colors[i] = c
	}

	// Replay the whole history. This proves that the shapes, colors, current
	// image and scores belong together; any mismatch means the snapshot is
	// damaged or was produced by an incompatible version.
	if err := model.replay(shapes, colors, sf.Scores, sf.Score, current); err != nil {
		return nil, err
	}
	return model, nil
}

// replay rebuilds the current image and output context from the shapes and
// validates them against the stored state. On success, model is fully
// populated and ready for Step/Add.
func (model *Model) replay(shapes []Shape, colors []Color, scores []float64, finalScore float64, storedCurrent *image.RGBA) error {
	current := uniformRGBA(model.Target.Bounds(), model.Background.NRGBA())
	score := differenceFull(model.Target, current)
	context := model.newContext()

	for i, shape := range shapes {
		before := copyRGBA(current)
		lines := shape.Rasterize()

		// Add stores the alpha used by computeColor in the color itself. A
		// zero alpha is only produced for a shape that covers no pixels, in
		// which case computeColor returns the zero color regardless.
		alpha := colors[i].A
		if alpha == 0 {
			alpha = 1
		}
		color := computeColor(model.Target, current, lines, alpha)
		if color != colors[i] {
			return fmt.Errorf(
				"invalid snapshot: color %d does not match the replayed model (stored %v, computed %v)",
				i, colors[i], color)
		}
		drawLines(current, color, lines)
		score = differencePartial(model.Target, before, current, score, lines)
		if !sameScore(score, scores[i]) {
			return fmt.Errorf(
				"invalid snapshot: score %d does not match the replayed model (stored %v, computed %v)",
				i, scores[i], score)
		}

		context.SetRGBA255(color.R, color.G, color.B, color.A)
		shape.Draw(context, model.Scale)
	}

	if !sameScore(score, finalScore) {
		return fmt.Errorf(
			"invalid snapshot: final score does not match the replayed model (stored %v, computed %v)",
			finalScore, score)
	}
	if !bytes.Equal(current.Pix, storedCurrent.Pix) {
		x, y := firstPixelDifference(current, storedCurrent)
		return fmt.Errorf(
			"invalid snapshot: current image does not match the replayed model (first difference at %d,%d)",
			x, y)
	}

	model.Current = current
	model.Score = score
	model.Shapes = shapes
	model.Colors = colors
	model.Scores = scores
	model.Context = context
	return nil
}

func parseSnapshot(data []byte) (*snapshotFile, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var sf snapshotFile
	if err := dec.Decode(&sf); err != nil {
		return nil, fmt.Errorf("invalid snapshot: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("invalid snapshot: unexpected trailing data")
	}
	if sf.Format != snapshotFormat {
		return nil, fmt.Errorf("invalid snapshot: unrecognized format %q", sf.Format)
	}
	if sf.Version != snapshotVersion {
		return nil, fmt.Errorf("invalid snapshot: unsupported version %d (want %d)",
			sf.Version, snapshotVersion)
	}
	if err := validateSnapshotSize("target image", sf.TargetWidth, sf.TargetHeight); err != nil {
		return nil, err
	}
	return &sf, nil
}

func validateSnapshotSize(what string, w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid snapshot: %s has invalid size %dx%d", what, w, h)
	}
	if int64(w)*int64(h) > maxSnapshotPixels {
		return fmt.Errorf("invalid snapshot: %s size %dx%d exceeds the supported limit", what, w, h)
	}
	return nil
}

func decodeSnapshotPixels(name, encoded string, w, h int) (*image.RGBA, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid snapshot: %s image is not valid base64: %w", name, err)
	}
	want := int64(w) * int64(h) * 4
	if int64(len(raw)) != want {
		return nil, fmt.Errorf(
			"invalid snapshot: %s image size does not match declared target size %dx%d (got %d bytes, want %d)",
			name, w, h, len(raw), want)
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(im.Pix, raw)
	return im, nil
}

func toSnapshotColor(c Color) snapshotColor {
	return snapshotColor{c.R, c.G, c.B, c.A}
}

func fromSnapshotColor(c snapshotColor) (Color, error) {
	color := Color{c.R, c.G, c.B, c.A}
	if err := validateColor(color); err != nil {
		return Color{}, err
	}
	return color, nil
}

func validateColor(c Color) error {
	for _, v := range []int{c.R, c.G, c.B, c.A} {
		if v < 0 || v > 255 {
			return fmt.Errorf("channel value %d is outside 0..255", v)
		}
	}
	return nil
}

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func sameFloat(a, b float64) bool {
	if !isFinite(a) || !isFinite(b) {
		return false
	}
	return math.Abs(a-b) <= 1e-12*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// sameScore compares scores with a tolerance that is far below any meaningful
// score error but still allows tiny floating point differences between
// platforms.
func sameScore(a, b float64) bool {
	if !isFinite(a) || !isFinite(b) {
		return false
	}
	return math.Abs(a-b) <= 1e-9
}

func isValidScore(score float64) bool {
	// RMSE normalized by 255 is in [0, 1]; allow a little rounding slack.
	return isFinite(score) && score >= -1e-9 && score <= 1+1e-6
}

func firstPixelDifference(a, b *image.RGBA) (int, int) {
	w := a.Bounds().Dx()
	for i := 0; i < len(a.Pix) && i < len(b.Pix); i++ {
		if a.Pix[i] != b.Pix[i] {
			pix := i / 4
			return pix % w, pix / w
		}
	}
	return 0, 0
}
