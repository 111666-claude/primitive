package primitive

import (
	"image"
	"math/rand"
	"sync/atomic"
	"time"
)

// defaultSeedCounter makes sure workers created in the same nanosecond still
// get distinct seeds in the default (unseeded) mode.
var defaultSeedCounter uint64

// splitMix64 applies one round of the SplitMix64 mixing function to x.
// It turns a single master seed into arbitrarily many well-distributed,
// deterministic values, which is used to give every worker an independent
// random stream while keeping the whole run reproducible.
func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	z := x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// workerSeed derives a deterministic, independent seed for worker i from a
// master seed. Distinct worker indices always yield distinct streams.
func workerSeed(masterSeed int64, workerIndex int) int64 {
	return int64(splitMix64(uint64(masterSeed) ^ splitMix64(uint64(workerIndex)+1)))
}

// newDefaultSeed returns a fresh, non-deterministic seed for the default
// mode. Mixing in an atomic counter guarantees that no two workers in the
// same process ever start from the same seed, even if the clock reads the
// same nanosecond.
func newDefaultSeed() int64 {
	n := atomic.AddUint64(&defaultSeedCounter, 1)
	return int64(splitMix64(uint64(time.Now().UnixNano()) ^ splitMix64(n)))
}

// NewWorkerWithSeed creates a worker whose random source is seeded
// deterministically from the given master seed and worker index.
func NewWorkerWithSeed(target *image.RGBA, masterSeed int64, workerIndex int) *Worker {
	worker := NewWorker(target)
	worker.Rnd = rand.New(rand.NewSource(workerSeed(masterSeed, workerIndex)))
	return worker
}
