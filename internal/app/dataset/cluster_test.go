package dataset

import (
	"math/rand"
	"testing"
	"time"
)

func bruteCluster(slices []slice, threshold float64) []int {
	n := len(slices)
	assign := make([]int, n)
	centroids := make([][]float64, n)
	members := make([][]int, n)
	for i := range slices {
		assign[i] = i
		centroids[i] = normalize(slices[i].vector)
		members[i] = []int{i}
	}
	for {
		bestI, bestJ := -1, -1
		bestSim := threshold
		for i := 0; i < n; i++ {
			if len(members[i]) == 0 {
				continue
			}
			for j := i + 1; j < n; j++ {
				if len(members[j]) == 0 {
					continue
				}
				sim := dot(centroids[i], centroids[j])
				if sim > bestSim {
					bestSim = sim
					bestI, bestJ = i, j
				}
			}
		}
		if bestI < 0 {
			break
		}
		for _, m := range members[bestJ] {
			assign[m] = bestI
			members[bestI] = append(members[bestI], m)
		}
		members[bestJ] = nil
		centroids[bestI] = centroidOf(slices, members[bestI])
	}
	return assign
}

func randomSlices(n, dim int, seed int64) []slice {
	rng := rand.New(rand.NewSource(seed))
	centers := make([][]float32, 4)
	for c := range centers {
		v := make([]float32, dim)
		for i := range v {
			v[i] = float32(rng.NormFloat64())
		}
		centers[c] = v
	}
	out := make([]slice, n)
	for i := range out {
		base := centers[rng.Intn(len(centers))]
		v := make([]float32, dim)
		for d := range v {
			v[d] = base[d] + float32(rng.NormFloat64()*0.25)
		}
		out[i] = slice{start: float64(i * 3), end: float64(i*3 + 2), vector: v}
	}
	return out
}

func partitionOf(assign []int) []int {
	labels := map[int]int{}
	out := make([]int, len(assign))
	for i, a := range assign {
		if _, ok := labels[a]; !ok {
			labels[a] = len(labels)
		}
		out[i] = labels[a]
	}
	return out
}

func TestClusterMatchesBruteForce(t *testing.T) {
	for _, n := range []int{4, 17, 60} {
		slices := randomSlices(n, 16, int64(n))
		got := partitionOf(cluster(slices, 0.60, nil))
		want := partitionOf(bruteCluster(slices, 0.60))
		if len(got) != len(want) {
			t.Fatalf("n=%d: got %d clusters, want %d", n, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("n=%d: slice %d in cluster %d, want %d", n, i, got[i], want[i])
			}
		}
	}
}

func TestClusterLargeInputIsFast(t *testing.T) {
	slices := randomSlices(1200, 512, 7)
	started := time.Now()
	cluster(slices, 0.55, nil)
	if elapsed := time.Since(started); elapsed > 30*time.Second {
		t.Fatalf("clustering 1200 slices took %v, want under 30s", elapsed)
	}
}

func BenchmarkClusterLarge(b *testing.B) {
	slices := randomSlices(4100, 512, 11)
	for i := 0; i < b.N; i++ {
		cluster(slices, 0.55, nil)
	}
}
