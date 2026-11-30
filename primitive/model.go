package primitive

import (
	"fmt"
	"image"
	"strings"

	"github.com/fogleman/gg"
)

type Model struct {
	Sw, Sh     int
	Scale      float64
	Background Color
	Target     *image.RGBA
	Current    *image.RGBA
	Context    *gg.Context
	Score      float64
	Shapes     []Shape
	Colors     []Color
	Scores     []float64
	Workers    []*Worker
}

func NewModel(target image.Image, background Color, size, numWorkers int) *Model {
	model := newModelBase(target, background, size)
	for i := 0; i < numWorkers; i++ {
		worker := NewWorker(model.Target)
		model.Workers = append(model.Workers, worker)
	}
	return model
}

// NewModelWithSeed behaves like NewModel but seeds the whole run
// deterministically. Each worker gets an independent random stream derived
// from the master seed, so identical inputs, parameters, seed and worker
// counts produce identical shapes, colors, scores and output images.
func NewModelWithSeed(target image.Image, background Color, size, numWorkers int, seed int64) *Model {
	model := newModelBase(target, background, size)
	for i := 0; i < numWorkers; i++ {
		worker := NewWorkerWithSeed(model.Target, seed, i)
		model.Workers = append(model.Workers, worker)
	}
	return model
}

// newModelBase contains the worker-independent setup shared by NewModel and
// NewModelWithSeed.
func newModelBase(target image.Image, background Color, size int) *Model {
	w := target.Bounds().Size().X
	h := target.Bounds().Size().Y
	aspect := float64(w) / float64(h)
	var sw, sh int
	var scale float64
	if aspect >= 1 {
		sw = size
		sh = int(float64(size) / aspect)
		scale = float64(size) / float64(w)
	} else {
		sw = int(float64(size) * aspect)
		sh = size
		scale = float64(size) / float64(h)
	}

	model := &Model{}
	model.Sw = sw
	model.Sh = sh
	model.Scale = scale
	model.Background = background
	model.Target = imageToRGBA(target)
	model.Current = uniformRGBA(target.Bounds(), background.NRGBA())
	model.Score = differenceFull(model.Target, model.Current)
	model.Context = model.newContext()
	return model
}

func (model *Model) newContext() *gg.Context {
	dc := gg.NewContext(model.Sw, model.Sh)
	dc.Scale(model.Scale, model.Scale)
	dc.Translate(0.5, 0.5)
	dc.SetColor(model.Background.NRGBA())
	dc.Clear()
	return dc
}

func (model *Model) Frames(scoreDelta float64) []image.Image {
	var result []image.Image
	dc := model.newContext()
	result = append(result, imageToRGBA(dc.Image()))
	previous := 10.0
	for i, shape := range model.Shapes {
		c := model.Colors[i]
		dc.SetRGBA255(c.R, c.G, c.B, c.A)
		shape.Draw(dc, model.Scale)
		dc.Fill()
		score := model.Scores[i]
		delta := previous - score
		if delta >= scoreDelta {
			previous = score
			result = append(result, imageToRGBA(dc.Image()))
		}
	}
	return result
}

func (model *Model) SVG() string {
	bg := model.Background
	var lines []string
	lines = append(lines, fmt.Sprintf("<svg xmlns=\"http://www.w3.org/2000/svg\" version=\"1.1\" width=\"%d\" height=\"%d\">", model.Sw, model.Sh))
	lines = append(lines, fmt.Sprintf("<rect x=\"0\" y=\"0\" width=\"%d\" height=\"%d\" fill=\"#%02x%02x%02x\" />", model.Sw, model.Sh, bg.R, bg.G, bg.B))
	lines = append(lines, fmt.Sprintf("<g transform=\"scale(%f) translate(0.5 0.5)\">", model.Scale))
	for i, shape := range model.Shapes {
		c := model.Colors[i]
		attrs := "fill=\"#%02x%02x%02x\" fill-opacity=\"%f\""
		attrs = fmt.Sprintf(attrs, c.R, c.G, c.B, float64(c.A)/255)
		lines = append(lines, shape.SVG(attrs))
	}
	lines = append(lines, "</g>")
	lines = append(lines, "</svg>")
	return strings.Join(lines, "\n")
}

func (model *Model) Add(shape Shape, alpha int) {
	before := copyRGBA(model.Current)
	lines := shape.Rasterize()
	color := computeColor(model.Target, model.Current, lines, alpha)
	drawLines(model.Current, color, lines)
	score := differencePartial(model.Target, before, model.Current, model.Score, lines)

	model.Score = score
	model.Shapes = append(model.Shapes, shape)
	model.Colors = append(model.Colors, color)
	model.Scores = append(model.Scores, score)

	model.Context.SetRGBA255(color.R, color.G, color.B, color.A)
	shape.Draw(model.Context, model.Scale)
}

func (model *Model) Step(shapeType ShapeType, alpha, repeat int) int {
	state := model.runWorkers(shapeType, alpha, 1000, 100, 16)
	// state = HillClimb(state, 1000).(*State)
	model.Add(state.Shape, state.Alpha)

	for i := 0; i < repeat; i++ {
		state.Worker.Init(model.Current, model.Score)
		a := state.Energy()
		state = HillClimb(state, 100).(*State)
		b := state.Energy()
		if a == b {
			break
		}
		model.Add(state.Shape, state.Alpha)
	}

	// for _, w := range model.Workers[1:] {
	// 	model.Workers[0].Heatmap.AddHeatmap(w.Heatmap)
	// }
	// SavePNG("heatmap.png", model.Workers[0].Heatmap.Image(0.5))

	counter := 0
	for _, worker := range model.Workers {
		counter += worker.Counter
	}
	return counter
}

func (model *Model) runWorkers(t ShapeType, a, n, age, m int) *State {
	wn := len(model.Workers)
	ch := make(chan workerResult, wn)
	wm := m / wn
	if m%wn != 0 {
		wm++
	}
	for i := 0; i < wn; i++ {
		worker := model.Workers[i]
		worker.Init(model.Current, model.Score)
		go model.runWorker(i, worker, t, a, n, age, wm, ch)
	}
	// Place every candidate into its worker's slot. Selecting by index
	// afterwards (rather than by channel arrival order) makes the result
	// independent of which goroutine finishes first and gives tied energies
	// a deterministic winner: the worker with the smallest index.
	states := make([]*State, wn)
	for i := 0; i < wn; i++ {
		result := <-ch
		states[result.index] = result.state
	}
	bestState := states[0]
	bestEnergy := bestState.Energy()
	for i := 1; i < wn; i++ {
		energy := states[i].Energy()
		if energy < bestEnergy {
			bestEnergy = energy
			bestState = states[i]
		}
	}
	return bestState
}

// workerResult pairs a worker's candidate state with its fixed index so the
// collector never depends on goroutine completion order.
type workerResult struct {
	index int
	state *State
}

func (model *Model) runWorker(index int, worker *Worker, t ShapeType, a, n, age, m int, ch chan<- workerResult) {
	ch <- workerResult{index, worker.BestHillClimbState(t, a, n, age, m)}
}
