package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/fogleman/primitive/primitive"
	"github.com/nfnt/resize"
)

var (
	Input       string
	Outputs     flagArray
	Background  string
	Configs     shapeConfigArray
	Alpha       int
	InputSize   int
	OutputSize  int
	Mode        int
	Workers     int
	Nth         int
	Repeat      int
	SnapshotIn  string
	SnapshotOut string
	V, VV       bool
)

type flagArray []string

func (i *flagArray) String() string {
	return strings.Join(*i, ", ")
}

func (i *flagArray) Set(value string) error {
	*i = append(*i, value)
	return nil
}

type shapeConfig struct {
	Count  int
	Mode   int
	Alpha  int
	Repeat int
}

type shapeConfigArray []shapeConfig

func (i *shapeConfigArray) String() string {
	return ""
}

func (i *shapeConfigArray) Set(value string) error {
	n, _ := strconv.ParseInt(value, 0, 0)
	*i = append(*i, shapeConfig{int(n), Mode, Alpha, Repeat})
	return nil
}

func init() {
	flag.StringVar(&Input, "i", "", "input image path")
	flag.Var(&Outputs, "o", "output image path")
	flag.Var(&Configs, "n", "number of primitives")
	flag.StringVar(&Background, "bg", "", "background color (hex)")
	flag.IntVar(&Alpha, "a", 128, "alpha value")
	flag.IntVar(&InputSize, "r", 256, "resize large input images to this size")
	flag.IntVar(&OutputSize, "s", 1024, "output image size")
	flag.IntVar(&Mode, "m", 1, "0=combo 1=triangle 2=rect 3=ellipse 4=circle 5=rotatedrect 6=beziers 7=rotatedellipse 8=polygon")
	flag.IntVar(&Workers, "j", 0, "number of parallel workers (default uses all cores)")
	flag.IntVar(&Nth, "nth", 1, "save every Nth frame (put \"%d\" in path)")
	flag.IntVar(&Repeat, "rep", 0, "add N extra shapes per iteration with reduced search")
	flag.StringVar(&SnapshotIn, "snapshot-in", "", "restore model from a snapshot file and continue from it")
	flag.StringVar(&SnapshotOut, "snapshot-out", "", "save the model to a snapshot file after generating")
	flag.BoolVar(&V, "v", false, "verbose")
	flag.BoolVar(&VV, "vv", false, "very verbose")
}

func errorMessage(message string) bool {
	fmt.Fprintln(os.Stderr, message)
	return false
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	// parse and validate arguments
	flag.Parse()
	ok := true
	restoring := SnapshotIn != ""
	if !restoring && Input == "" {
		ok = errorMessage("ERROR: input argument required")
	}
	if len(Outputs) == 0 {
		ok = errorMessage("ERROR: output argument required")
	}
	if len(Configs) == 0 && !restoring {
		ok = errorMessage("ERROR: number argument required")
	}
	if restoring {
		// Restored state defines the target image, background and output
		// geometry. Silently ignoring these flags would make it easy to
		// believe the output was generated with them.
		flag.Visit(func(visited *flag.Flag) {
			switch visited.Name {
			case "i", "r", "s", "bg":
				ok = errorMessage("ERROR: -" + visited.Name + " cannot be used with -snapshot-in (the snapshot provides it)")
			}
		})
	}
	if len(Configs) == 1 {
		Configs[0].Mode = Mode
		Configs[0].Alpha = Alpha
		Configs[0].Repeat = Repeat
	}
	for _, config := range Configs {
		if config.Count < 0 || (!restoring && config.Count < 1) {
			ok = errorMessage("ERROR: number argument must be >= 0 (or > 0 without -snapshot-in)")
		}
		if config.Mode < 0 || config.Mode > 8 {
			ok = errorMessage("ERROR: mode must be between 0 and 8")
		}
		if config.Alpha < 0 || config.Alpha > 255 {
			ok = errorMessage("ERROR: alpha must be between 0 and 255")
		}
	}
	if !ok {
		fmt.Println("Usage: primitive [OPTIONS] -i input -o output -n count")
		fmt.Println("       primitive [OPTIONS] -snapshot-in state.json -o output -n count")
		flag.PrintDefaults()
		os.Exit(1)
	}

	// set log level
	if V {
		primitive.LogLevel = 1
	}
	if VV {
		primitive.LogLevel = 2
	}

	// seed random number generator
	rand.Seed(time.Now().UTC().UnixNano())

	// determine worker count
	if Workers < 1 {
		Workers = runtime.NumCPU()
	}

	var model *primitive.Model
	if restoring {
		// The snapshot contains the target, background, output geometry and
		// shape history. LoadSnapshot validates all of it before returning.
		primitive.Log(1, "restoring %s\n", SnapshotIn)
		var err error
		model, err = primitive.LoadSnapshotFile(SnapshotIn, Workers)
		if err != nil {
			fmt.Fprintln(os.Stderr, "ERROR:", err)
			os.Exit(1)
		}
		primitive.Log(1, "restored %d shapes, score=%.6f\n", len(model.Shapes), model.Score)
	} else {
		// read input image
		primitive.Log(1, "reading %s\n", Input)
		input, err := primitive.LoadImage(Input)
		check(err)

		// scale down input image if needed
		size := uint(InputSize)
		if size > 0 {
			input = resize.Thumbnail(size, size, input, resize.Bilinear)
		}

		// determine background color
		var bg primitive.Color
		if Background == "" {
			bg = primitive.MakeColor(primitive.AverageImageColor(input))
		} else {
			bg = primitive.MakeHexColor(Background)
		}

		model = primitive.NewModel(input, bg, OutputSize, Workers)
	}

	// run algorithm
	primitive.Log(1, "%d: t=%.3f, score=%.6f\n", 0, 0.0, model.Score)
	start := time.Now()
	frame := 0
	for j, config := range Configs {
		primitive.Log(1, "count=%d, mode=%d, alpha=%d, repeat=%d\n",
			config.Count, config.Mode, config.Alpha, config.Repeat)

		for i := 0; i < config.Count; i++ {
			frame++

			// find optimal shape and add it to the model
			t := time.Now()
			n := model.Step(primitive.ShapeType(config.Mode), config.Alpha, config.Repeat)
			nps := primitive.NumberString(float64(n) / time.Since(t).Seconds())
			elapsed := time.Since(start).Seconds()
			primitive.Log(1, "%d: t=%.3f, score=%.6f, n=%d, n/s=%s\n", frame, elapsed, model.Score, n, nps)

			// write per-frame output image(s)
			for _, output := range Outputs {
				ext := outputExt(output)
				percent := strings.Contains(output, "%")
				saveFrames := percent && ext != ".gif"
				saveFrames = saveFrames && frame%Nth == 0
				last := j == len(Configs)-1 && i == config.Count-1
				if saveFrames || (percent && last) {
					path := fmt.Sprintf(output, frame)
					primitive.Log(1, "writing %s\n", path)
					check(writeOutput(path, ext, model))
				}
			}
		}
	}

	// write final output image(s). This also covers a restored model with no
	// new shapes requested.
	for _, output := range Outputs {
		if strings.Contains(output, "%") {
			continue
		}
		primitive.Log(1, "writing %s\n", output)
		check(writeOutput(output, outputExt(output), model))
	}

	// save the model so later runs can continue from here
	if SnapshotOut != "" {
		primitive.Log(1, "writing snapshot %s\n", SnapshotOut)
		if err := model.SaveSnapshot(SnapshotOut); err != nil {
			fmt.Fprintln(os.Stderr, "ERROR:", err)
			os.Exit(1)
		}
	}
}

func outputExt(output string) string {
	ext := strings.ToLower(filepath.Ext(output))
	if output == "-" {
		ext = ".svg"
	}
	return ext
}

func writeOutput(path, ext string, model *primitive.Model) error {
	switch ext {
	default:
		return fmt.Errorf("unrecognized file extension: %s", ext)
	case ".png":
		return primitive.SavePNG(path, model.Context.Image())
	case ".jpg", ".jpeg":
		return primitive.SaveJPG(path, model.Context.Image(), 95)
	case ".svg":
		return primitive.SaveFile(path, model.SVG())
	case ".gif":
		return primitive.SaveGIFImageMagick(path, model.Frames(0.001), 50, 250)
	}
}
