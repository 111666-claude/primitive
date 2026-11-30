package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// makeCLITestImage writes a small deterministic PNG to dir.
func makeCLITestImage(t *testing.T, dir string) string {
	t.Helper()
	w, h := 32, 24
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, color.RGBA{
				R: uint8((x*37 + 11) % 256),
				G: uint8((y*53 + 7) % 256),
				B: uint8((x*17 + y*29 + 3) % 256),
				A: 255,
			})
		}
	}
	path := filepath.Join(dir, "input.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
	return path
}

// buildCLI compiles the current source tree into dir and returns the binary
// path. Module resolution stays entirely local (GOPROXY=off).
func buildCLI(t *testing.T, dir string) string {
	t.Helper()
	binary := filepath.Join(dir, "primitive")
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GO111MODULE=on")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return binary
}

func runCLI(t *testing.T, binary string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("command %v failed: %v\n%s", args, err, out)
	}
	return out
}

func TestCLIFixedSeedReproducible(t *testing.T) {
	dir := t.TempDir()
	binary := buildCLI(t, dir)
	input := makeCLITestImage(t, dir)

	workerCounts := []int{1, 2, 3, 8}
	if runtime.NumCPU() > 1 {
		// also exercise the default worker count
		workerCounts = append(workerCounts, 0)
	}
	for _, workers := range workerCounts {
		for _, seed := range []int64{0, 1, 4242} {
			name := "workers-default"
			args1 := []string{"-i", input, "-n", "6", "-m", "1", "-r", "32", "-s", "64", "-seed", strconv.FormatInt(seed, 10)}
			args2 := append([]string(nil), args1...)
			if workers > 0 {
				name = "workers-" + strconv.Itoa(workers)
				args1 = append(args1, "-j", strconv.Itoa(workers))
				args2 = append(args2, "-j", strconv.Itoa(workers))
			}
			t.Run(name+"-seed-"+strconv.FormatInt(seed, 10), func(t *testing.T) {
				out1 := filepath.Join(dir, "a1.png")
				out2 := filepath.Join(dir, "a2.png")
				runCLI(t, binary, append(args1, "-o", out1)...)
				runCLI(t, binary, append(args2, "-o", out2)...)
				b1, err := os.ReadFile(out1)
				if err != nil {
					t.Fatal(err)
				}
				b2, err := os.ReadFile(out2)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(b1, b2) {
					t.Fatal("fixed-seed runs produced different output images")
				}
			})
		}
	}
}

func TestCLIFixedSeedDifferentSeedsDiffer(t *testing.T) {
	dir := t.TempDir()
	binary := buildCLI(t, dir)
	input := makeCLITestImage(t, dir)
	out1 := filepath.Join(dir, "s1.png")
	out2 := filepath.Join(dir, "s2.png")
	base := []string{"-i", input, "-n", "6", "-m", "1", "-r", "32", "-s", "64", "-j", "3"}
	runCLI(t, binary, append(append([]string{}, base...), "-seed", "111", "-o", out1)...)
	runCLI(t, binary, append(append([]string{}, base...), "-seed", "222", "-o", out2)...)
	b1, _ := os.ReadFile(out1)
	b2, _ := os.ReadFile(out2)
	if bytes.Equal(b1, b2) {
		t.Fatal("outputs for different seeds are identical")
	}
}

func TestCLIDefaultModeNonDeterministic(t *testing.T) {
	dir := t.TempDir()
	binary := buildCLI(t, dir)
	input := makeCLITestImage(t, dir)
	out1 := filepath.Join(dir, "d1.png")
	out2 := filepath.Join(dir, "d2.png")
	base := []string{"-i", input, "-n", "6", "-m", "1", "-r", "32", "-s", "64", "-j", "4"}
	runCLI(t, binary, append(append([]string{}, base...), "-o", out1)...)
	runCLI(t, binary, append(append([]string{}, base...), "-o", out2)...)
	b1, _ := os.ReadFile(out1)
	b2, _ := os.ReadFile(out2)
	if bytes.Equal(b1, b2) {
		t.Fatal("default (unseeded) runs produced identical outputs; time seeding is not in effect")
	}
}

func TestCLISeedFlagDocumented(t *testing.T) {
	dir := t.TempDir()
	binary := buildCLI(t, dir)
	cmd := exec.Command(binary, "-h")
	out, _ := cmd.CombinedOutput() // -h exits with status 2
	if !strings.Contains(string(out), "-seed") {
		t.Fatalf("help output does not document the -seed flag:\n%s", out)
	}
}
